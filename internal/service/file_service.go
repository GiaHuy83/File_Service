package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"file-service/internal/adapter/storage"
	"file-service/internal/adapter/storage/r2"
	supastorage "file-service/internal/adapter/storage/supabase"
	"file-service/internal/domain"
)

// FileService orchestrates the Presigned Direct-to-Storage upload lifecycle,
// HeadObject verification, provider routing (R2 / Supabase coexistence),
// soft-deletes, orphan cleanup, and dynamic provider hot-reload.
type FileService struct {
	repo              domain.FileRepository
	registry          *storage.Registry
	validator         *domain.Validator
	uploadURLExpiry   time.Duration
	downloadURLExpiry time.Duration
	logger            *slog.Logger
}

func NewFileService(
	repo domain.FileRepository,
	registry *storage.Registry,
	validator *domain.Validator,
	uploadExpiry time.Duration,
	downloadExpiry time.Duration,
	logger *slog.Logger,
) *FileService {
	if uploadExpiry <= 0 {
		uploadExpiry = 15 * time.Minute
	}
	if downloadExpiry <= 0 {
		downloadExpiry = time.Hour
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &FileService{
		repo:              repo,
		registry:          registry,
		validator:         validator,
		uploadURLExpiry:   uploadExpiry,
		downloadURLExpiry: downloadExpiry,
		logger:            logger,
	}
}

func (s *FileService) HealthCheck(ctx context.Context) error { return s.repo.Ping(ctx) }
func (s *FileService) ActiveProviders() []string             { return s.registry.List() }
func (s *FileService) DefaultProvider() string               { return s.registry.DefaultName() }

// PresignUpload validates MIME/size/visibility, generates a path-traversal-proof UUID key,
// creates a PENDING DB record, and returns a short-lived direct upload URL.
func (s *FileService) PresignUpload(ctx context.Context, req domain.PresignUploadRequest) (*domain.PresignUploadResponse, error) {
	req.Filename = strings.TrimSpace(req.Filename)
	req.MIMEType = strings.TrimSpace(req.MIMEType)
	req.Visibility = domain.Visibility(strings.ToUpper(strings.TrimSpace(string(req.Visibility))))
	if req.Visibility == "" {
		req.Visibility = domain.VisibilityPrivate
	}
	if req.Filename == "" {
		return nil, fmt.Errorf("%w: filename is required", domain.ErrInvalidInput)
	}
	if !req.Visibility.IsValid() {
		return nil, fmt.Errorf("%w: visibility must be PUBLIC or PRIVATE", domain.ErrInvalidInput)
	}
	if err := s.validator.ValidateUpload(req.MIMEType, req.SizeBytes); err != nil {
		return nil, err
	}

	prov, err := s.registry.ResolveForUpload(req.Provider)
	if err != nil {
		return nil, err
	}

	bucket := strings.TrimSpace(req.Bucket)
	if bucket == "" {
		bucket = prov.DefaultBucket()
	}
	if bucket == "" {
		return nil, fmt.Errorf("%w: bucket is required", domain.ErrInvalidInput)
	}

	tenant := strings.TrimSpace(req.TenantID)
	if tenant == "" {
		tenant = "default"
	}

	now := time.Now().UTC()
	objectKey := domain.GenerateSafeObjectKey(tenant, req.Filename, req.MIMEType, now)

	signed, err := prov.GenerateUploadURL(ctx, bucket, objectKey, req.MIMEType, req.SizeBytes, s.uploadURLExpiry)
	if err != nil {
		return nil, err
	}

	fileID := "fil_" + randomHex(12)
	rec := &domain.FileRecord{
		ID:               fileID,
		TenantID:         tenant,
		OwnerID:          strings.TrimSpace(req.OwnerID),
		Provider:         prov.Name(),
		Bucket:           bucket,
		ObjectKey:        objectKey,
		OriginalFilename: req.Filename,
		MIMEType:         req.MIMEType,
		SizeBytes:        req.SizeBytes,
		Visibility:       req.Visibility,
		Status:           domain.StatusPending,
		Metadata:         req.Metadata,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.repo.CreateFile(ctx, rec); err != nil {
		return nil, err
	}

	return &domain.PresignUploadResponse{
		FileID:    fileID,
		Provider:  prov.Name(),
		Bucket:    bucket,
		ObjectKey: objectKey,
		UploadURL: signed.UploadURL,
		Method:    signed.Method,
		Headers:   signed.Headers,
		ExpiresAt: signed.ExpiresAt,
	}, nil
}

// ConfirmUpload verifies the uploaded object actually exists on the file's storage provider
// via HeadObject, checks size/MIME bounds, and transitions PENDING -> READY.
func (s *FileService) ConfirmUpload(ctx context.Context, fileID string) (*domain.FileRecord, error) {
	rec, err := s.repo.GetFileByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if rec.Status == domain.StatusReady {
		return rec, nil // Idempotent confirm
	}
	if rec.Status != domain.StatusPending || rec.DeletedAt != nil {
		return nil, fmt.Errorf("%w: cannot confirm file in status %s", domain.ErrInvalidFileState, rec.Status)
	}

	prov, err := s.registry.Get(rec.Provider)
	if err != nil {
		return nil, err
	}

	meta, err := prov.HeadObject(ctx, rec.Bucket, rec.ObjectKey)
	if err != nil {
		return nil, err
	}
	if !meta.Exists {
		return nil, domain.ErrObjectNotFound
	}

	actualSize := meta.SizeBytes
	if actualSize <= 0 {
		actualSize = rec.SizeBytes
	}
	actualMIME := strings.TrimSpace(meta.ContentType)
	if actualMIME != "" {
		// Validate actual uploaded MIME against allowlist
		if err := s.validator.ValidateUpload(actualMIME, actualSize); err != nil {
			// Delete mismatched/disallowed object immediately to prevent abuse
			_ = prov.DeleteObject(ctx, rec.Bucket, rec.ObjectKey)
			return nil, fmt.Errorf("%w: %v", domain.ErrMetadataMismatch, err)
		}
	}

	return s.repo.MarkReady(ctx, rec.ID, actualSize, actualMIME)
}

// GetFileURL returns the public CDN URL (if PUBLIC) or a short-lived presigned GET URL (if PRIVATE),
// routed dynamically to the provider stored in the file's DB row.
func (s *FileService) GetFileURL(ctx context.Context, fileID string) (*domain.FileURLResponse, error) {
	rec, err := s.repo.GetFileByID(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if rec.DeletedAt != nil || rec.Status != domain.StatusReady {
		return nil, fmt.Errorf("%w: file is %s", domain.ErrInvalidFileState, rec.Status)
	}

	prov, err := s.registry.Get(rec.Provider)
	if err != nil {
		return nil, err
	}

	if rec.Visibility == domain.VisibilityPublic {
		return &domain.FileURLResponse{
			FileID:     rec.ID,
			Provider:   rec.Provider,
			Visibility: rec.Visibility,
			URL:        prov.GetPublicURL(rec.Bucket, rec.ObjectKey),
		}, nil
	}

	signedURL, err := prov.GenerateDownloadURL(ctx, rec.Bucket, rec.ObjectKey, s.downloadURLExpiry)
	if err != nil {
		return nil, err
	}
	exp := time.Now().UTC().Add(s.downloadURLExpiry)
	return &domain.FileURLResponse{
		FileID:     rec.ID,
		Provider:   rec.Provider,
		Visibility: rec.Visibility,
		URL:        signedURL,
		ExpiresAt:  &exp,
	}, nil
}

// DeleteFile deletes the object from its storage provider and soft-deletes the DB record.
func (s *FileService) DeleteFile(ctx context.Context, fileID string) error {
	rec, err := s.repo.GetFileByID(ctx, fileID)
	if err != nil {
		return err
	}
	if rec.DeletedAt != nil || rec.Status == domain.StatusDeleted {
		return nil
	}

	prov, err := s.registry.Get(rec.Provider)
	if err != nil {
		return err
	}
	if err := prov.DeleteObject(ctx, rec.Bucket, rec.ObjectKey); err != nil {
		return err
	}
	return s.repo.MarkSoftDeleted(ctx, rec.ID)
}

// CleanupPending finds PENDING records older than `olderThan`, deletes any stray objects
// on storage, and marks them EXPIRED.
func (s *FileService) CleanupPending(ctx context.Context, olderThan time.Duration) (*domain.CleanupResult, error) {
	if olderThan <= 0 {
		olderThan = 24 * time.Hour
	}
	cutoff := time.Now().UTC().Add(-olderThan)
	stale, err := s.repo.ListPendingOlderThan(ctx, cutoff, 200)
	if err != nil {
		return nil, err
	}

	res := &domain.CleanupResult{Scanned: len(stale)}
	for _, f := range stale {
		if prov, err := s.registry.Get(f.Provider); err == nil {
			if delErr := prov.DeleteObject(ctx, f.Bucket, f.ObjectKey); delErr != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: delete stray object: %v", f.ID, delErr))
				continue
			}
		}
		if err := s.repo.MarkExpired(ctx, f.ID); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: mark expired: %v", f.ID, err))
			continue
		}
		res.Expired++
	}
	return res, nil
}

// --- Console & Dynamic Provider Config Management ---

func (s *FileService) ListFiles(ctx context.Context, filter domain.ListFilesFilter) ([]*domain.FileRecord, int64, error) {
	return s.repo.ListFiles(ctx, filter)
}

func (s *FileService) GetStats(ctx context.Context) (*domain.FileStats, error) {
	return s.repo.GetStats(ctx)
}

var secretKeys = map[string]bool{
	"secret_access_key": true,
	"service_role_key":  true,
}

func (s *FileService) ListProviderConfigs(ctx context.Context) ([]domain.ProviderConfigRecord, error) {
	saved, err := s.repo.ListProviderConfigs(ctx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]domain.ProviderConfigRecord, len(saved))
	for _, r := range saved {
		byName[r.Provider] = r
	}

	activeSet := make(map[string]bool)
	for _, p := range s.registry.List() {
		activeSet[p] = true
	}

	supported := []string{"r2", "supabase"}
	out := make([]domain.ProviderConfigRecord, 0, len(supported))
	for _, name := range supported {
		rec, ok := byName[name]
		if !ok {
			rec = domain.ProviderConfigRecord{
				Provider:  name,
				Enabled:   activeSet[name],
				IsDefault: s.registry.DefaultName() == name,
				Config:    defaultProviderFields(name),
			}
		}
		masked := make(map[string]string, len(rec.Config))
		for k, v := range rec.Config {
			if secretKeys[k] && v != "" {
				masked[k] = maskSecret(v)
			} else {
				masked[k] = v
			}
		}
		rec.Config = masked
		out = append(out, rec)
	}
	return out, nil
}

func (s *FileService) SaveProviderConfig(ctx context.Context, providerName string, enabled, isDefault bool, incoming map[string]string) error {
	name := strings.ToLower(strings.TrimSpace(providerName))
	if name != "r2" && name != "supabase" {
		return fmt.Errorf("%w: unsupported storage provider %q", domain.ErrInvalidInput, providerName)
	}

	merged := defaultProviderFields(name)
	if existing, err := s.repo.GetProviderConfig(ctx, name); err == nil {
		for k, v := range existing.Config {
			merged[k] = v
		}
	}
	for k, v := range incoming {
		trimmed := strings.TrimSpace(v)
		if secretKeys[k] && (trimmed == "" || strings.Contains(trimmed, "••••")) {
			continue
		}
		merged[k] = trimmed
	}

	rec := domain.ProviderConfigRecord{
		Provider:  name,
		Enabled:   enabled,
		IsDefault: isDefault,
		Config:    merged,
	}
	if err := s.repo.UpsertProviderConfig(ctx, rec); err != nil {
		return err
	}
	return s.applyProviderConfig(rec)
}

func (s *FileService) LoadProvidersFromDB(ctx context.Context) error {
	configs, err := s.repo.ListProviderConfigs(ctx)
	if err != nil {
		return err
	}
	for _, rec := range configs {
		if err := s.applyProviderConfig(rec); err != nil {
			s.logger.Warn("failed to apply storage provider config", "provider", rec.Provider, "err", err)
		}
	}
	return nil
}

func (s *FileService) applyProviderConfig(rec domain.ProviderConfigRecord) error {
	if !rec.Enabled {
		s.registry.Unregister(rec.Provider)
		s.logger.Info("storage provider disabled", "provider", rec.Provider)
		return nil
	}
	httpClient := &http.Client{Timeout: 15 * time.Second}
	switch rec.Provider {
	case "r2":
		ad, err := r2.New(r2.Config{
			AccountID:       rec.Config["account_id"],
			Endpoint:        rec.Config["endpoint"],
			AccessKeyID:     rec.Config["access_key_id"],
			SecretAccessKey: rec.Config["secret_access_key"],
			Bucket:          rec.Config["bucket"],
			PublicBaseURL:   rec.Config["public_base_url"],
		}, httpClient)
		if err != nil {
			return err
		}
		_ = s.registry.Register(ad)
	case "supabase":
		_ = s.registry.Register(supastorage.New(supastorage.Config{
			ProjectURL:     rec.Config["project_url"],
			ServiceRoleKey: rec.Config["service_role_key"],
			Bucket:         rec.Config["bucket"],
		}, httpClient))
	}
	if rec.IsDefault {
		s.registry.SetDefault(rec.Provider)
	}
	s.logger.Info("storage provider hot-reloaded", "provider", rec.Provider, "default", rec.IsDefault)
	return nil
}

func defaultProviderFields(name string) map[string]string {
	switch name {
	case "r2":
		return map[string]string{
			"account_id":        "",
			"endpoint":          "",
			"access_key_id":     "",
			"secret_access_key": "",
			"bucket":            "",
			"public_base_url":   "",
		}
	case "supabase":
		return map[string]string{
			"project_url":      "",
			"service_role_key": "",
			"bucket":           "media",
		}
	default:
		return map[string]string{}
	}
}

func maskSecret(s string) string {
	if len(s) <= 8 {
		return "••••••••"
	}
	return s[:4] + "••••" + s[len(s)-4:]
}

func randomHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
