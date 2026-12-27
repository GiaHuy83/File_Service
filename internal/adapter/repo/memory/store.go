package memory

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"file-service/internal/domain"
)

// Store is a thread-safe in-memory FileRepository for Go unit tests.
type Store struct {
	mu              sync.RWMutex
	files           map[string]*domain.FileRecord
	providerConfigs map[string]domain.ProviderConfigRecord
}

func New() *Store {
	return &Store{
		files:           make(map[string]*domain.FileRecord),
		providerConfigs: make(map[string]domain.ProviderConfigRecord),
	}
}

func (s *Store) Ping(_ context.Context) error { return nil }

func (s *Store) CreateFile(_ context.Context, f *domain.FileRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[f.ID] = cloneFile(f)
	return nil
}

func (s *Store) GetFileByID(_ context.Context, id string) (*domain.FileRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, ok := s.files[id]
	if !ok {
		return nil, domain.ErrFileNotFound
	}
	return cloneFile(f), nil
}

func (s *Store) MarkReady(_ context.Context, id string, actualSize int64, actualMIME string) (*domain.FileRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[id]
	if !ok {
		return nil, domain.ErrFileNotFound
	}
	if f.Status != domain.StatusPending || f.DeletedAt != nil {
		return nil, domain.ErrInvalidFileState
	}
	now := time.Now().UTC()
	f.Status = domain.StatusReady
	f.ActualSizeBytes = actualSize
	if actualMIME != "" {
		f.MIMEType = actualMIME
	}
	f.ConfirmedAt = &now
	f.UpdatedAt = now
	return cloneFile(f), nil
}

func (s *Store) MarkSoftDeleted(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[id]
	if !ok {
		return domain.ErrFileNotFound
	}
	now := time.Now().UTC()
	f.Status = domain.StatusDeleted
	f.DeletedAt = &now
	f.UpdatedAt = now
	return nil
}

func (s *Store) MarkExpired(_ context.Context, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[id]
	if !ok {
		return false, domain.ErrFileNotFound
	}
	if f.Status != domain.StatusPending || f.DeletedAt != nil {
		return false, nil
	}
	f.Status = domain.StatusExpired
	f.UpdatedAt = time.Now().UTC()
	return true, nil
}

func (s *Store) ListPendingOlderThan(_ context.Context, cutoff time.Time, limit int) ([]*domain.FileRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*domain.FileRecord
	for _, f := range s.files {
		if f.Status == domain.StatusPending && f.DeletedAt == nil && f.CreatedAt.Before(cutoff) {
			out = append(out, cloneFile(f))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) ListFiles(_ context.Context, filter domain.ListFilesFilter) ([]*domain.FileRecord, int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	search := strings.ToLower(strings.TrimSpace(filter.Search))
	prov := strings.ToLower(strings.TrimSpace(filter.Provider))
	var matched []*domain.FileRecord
	for _, f := range s.files {
		if filter.Status != "" && f.Status != filter.Status {
			continue
		}
		if prov != "" && f.Provider != prov {
			continue
		}
		if filter.Visibility != "" && f.Visibility != filter.Visibility {
			continue
		}
		if search != "" &&
			!strings.Contains(strings.ToLower(f.ID), search) &&
			!strings.Contains(strings.ToLower(f.OriginalFilename), search) &&
			!strings.Contains(strings.ToLower(f.ObjectKey), search) &&
			!strings.Contains(strings.ToLower(f.TenantID), search) {
			continue
		}
		matched = append(matched, cloneFile(f))
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	total := int64(len(matched))
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= len(matched) {
		return []*domain.FileRecord{}, total, nil
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	return matched[offset:end], total, nil
}

func (s *Store) GetStats(_ context.Context) (*domain.FileStats, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stats := &domain.FileStats{}
	for _, f := range s.files {
		stats.TotalCount++
		switch f.Status {
		case domain.StatusReady:
			stats.ReadyCount++
			if f.ActualSizeBytes > 0 {
				stats.TotalSizeBytes += f.ActualSizeBytes
			} else {
				stats.TotalSizeBytes += f.SizeBytes
			}
		case domain.StatusPending:
			stats.PendingCount++
		case domain.StatusExpired:
			stats.ExpiredCount++
		case domain.StatusDeleted:
			stats.DeletedCount++
		}
	}
	return stats, nil
}

func (s *Store) UpsertProviderConfig(_ context.Context, rec domain.ProviderConfigRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.ToLower(strings.TrimSpace(rec.Provider))
	if rec.IsDefault {
		for k, v := range s.providerConfigs {
			if k != key {
				v.IsDefault = false
				s.providerConfigs[k] = v
			}
		}
	}
	rec.Provider = key
	rec.UpdatedAt = time.Now().UTC()
	s.providerConfigs[key] = cloneProviderConfig(rec)
	return nil
}

func (s *Store) GetProviderConfig(_ context.Context, provider string) (*domain.ProviderConfigRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.providerConfigs[strings.ToLower(strings.TrimSpace(provider))]
	if !ok {
		return nil, domain.ErrProviderNotFound
	}
	cp := cloneProviderConfig(rec)
	return &cp, nil
}

func (s *Store) ListProviderConfigs(_ context.Context) ([]domain.ProviderConfigRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.ProviderConfigRecord, 0, len(s.providerConfigs))
	for _, r := range s.providerConfigs {
		out = append(out, cloneProviderConfig(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Provider < out[j].Provider })
	return out, nil
}

func cloneFile(f *domain.FileRecord) *domain.FileRecord {
	cp := *f
	if f.ConfirmedAt != nil {
		t := *f.ConfirmedAt
		cp.ConfirmedAt = &t
	}
	if f.DeletedAt != nil {
		t := *f.DeletedAt
		cp.DeletedAt = &t
	}
	if f.Metadata != nil {
		cp.Metadata = make(map[string]string, len(f.Metadata))
		for k, v := range f.Metadata {
			cp.Metadata[k] = v
		}
	}
	return &cp
}

func cloneProviderConfig(r domain.ProviderConfigRecord) domain.ProviderConfigRecord {
	cp := r
	cp.Config = make(map[string]string, len(r.Config))
	for k, v := range r.Config {
		cp.Config[k] = v
	}
	return cp
}
