package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"file-service/internal/adapter/repo/memory"
	"file-service/internal/adapter/storage"
	"file-service/internal/adapter/storage/r2"
	supastorage "file-service/internal/adapter/storage/supabase"
	"file-service/internal/domain"
	"file-service/internal/service"
)

func TestFileService_R2AndSupabaseCoexistenceAndConfirmFlow(t *testing.T) {
	// Real HTTP test server emulating Cloudflare R2 S3 HEAD/DELETE responses
	var r2HeadCalls, r2DeleteCalls atomic.Int32
	r2Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodHead:
			r2HeadCalls.Add(1)
			w.Header().Set("Content-Length", "2048")
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("ETag", `"etag-r2-1"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			r2DeleteCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer r2Srv.Close()

	// Real HTTP test server emulating Supabase Storage REST API
	var supaSignUpload, supaSignDownload, supaHeadCalls atomic.Int32
	supaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "sb_service_role_key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/object/upload/sign/"):
			supaSignUpload.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"url": "/object/upload/sign/media/test?token=tok123", "token": "tok123"})
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/object/sign/"):
			supaSignDownload.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"signedURL": "/object/sign/media/test?token=dl123"})
		case r.Method == http.MethodHead && strings.Contains(r.URL.Path, "/object/authenticated/"):
			supaHeadCalls.Add(1)
			w.Header().Set("Content-Length", "4096")
			w.Header().Set("Content-Type", "application/pdf")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer supaSrv.Close()

	repo := memory.New()
	reg := storage.NewRegistry("r2")
	r2Adapter, err := r2.New(r2.Config{
		Endpoint:        r2Srv.URL,
		AccessKeyID:     "AKIA_R2_TEST",
		SecretAccessKey: "SECRET_R2_TEST",
		Bucket:          "assets",
		PublicBaseURL:   "https://cdn.example.com",
	}, r2Srv.Client())
	if err != nil {
		t.Fatalf("r2.New: %v", err)
	}
	_ = reg.Register(r2Adapter)
	_ = reg.Register(supastorage.New(supastorage.Config{
		ProjectURL:     supaSrv.URL,
		ServiceRoleKey: "sb_service_role_key",
		Bucket:         "media",
	}, supaSrv.Client()))

	val := domain.NewValidator([]string{"image/png", "application/pdf"}, 10*1024*1024)
	svc := service.NewFileService(repo, reg, val, 15*time.Minute, time.Hour, nil)
	ctx := context.Background()

	// 1. Presign upload on default provider (R2) -> PUBLIC
	upR2, err := svc.PresignUpload(ctx, domain.PresignUploadRequest{
		Filename:   "hero.png",
		MIMEType:   "image/png",
		SizeBytes:  2048,
		Visibility: domain.VisibilityPublic,
		TenantID:   "shop1",
	})
	if err != nil {
		t.Fatalf("PresignUpload R2: %v", err)
	}
	if upR2.Provider != "r2" || !strings.Contains(upR2.UploadURL, "X-Amz-Signature=") {
		t.Fatalf("expected SigV4 presigned R2 URL, got %+v", upR2)
	}

	// Confirm R2 upload: PENDING -> READY via HeadObject
	readyR2, err := svc.ConfirmUpload(ctx, upR2.FileID)
	if err != nil {
		t.Fatalf("ConfirmUpload R2: %v", err)
	}
	if readyR2.Status != domain.StatusReady || readyR2.ActualSizeBytes != 2048 {
		t.Fatalf("unexpected confirmed R2 record: %+v", readyR2)
	}

	// Public URL should use custom CDN domain
	urlR2, err := svc.GetFileURL(ctx, upR2.FileID)
	if err != nil {
		t.Fatalf("GetFileURL R2: %v", err)
	}
	if !strings.HasPrefix(urlR2.URL, "https://cdn.example.com/") {
		t.Fatalf("expected CDN URL, got %q", urlR2.URL)
	}

	// 2. Presign upload explicitly routed to Supabase Storage -> PRIVATE
	upSupa, err := svc.PresignUpload(ctx, domain.PresignUploadRequest{
		Filename:   "invoice.pdf",
		MIMEType:   "application/pdf",
		SizeBytes:  4096,
		Visibility: domain.VisibilityPrivate,
		Provider:   "supabase",
	})
	if err != nil {
		t.Fatalf("PresignUpload Supabase: %v", err)
	}
	if upSupa.Provider != "supabase" || supaSignUpload.Load() != 1 {
		t.Fatalf("expected Supabase Storage upload URL, got %+v", upSupa)
	}

	// Confirm Supabase upload -> READY
	if _, err := svc.ConfirmUpload(ctx, upSupa.FileID); err != nil {
		t.Fatalf("ConfirmUpload Supabase: %v", err)
	}

	// Private URL calls Supabase sign download API
	urlSupa, err := svc.GetFileURL(ctx, upSupa.FileID)
	if err != nil {
		t.Fatalf("GetFileURL Supabase: %v", err)
	}
	if urlSupa.ExpiresAt == nil || supaSignDownload.Load() != 1 {
		t.Fatalf("expected private signed Supabase download URL, got %+v", urlSupa)
	}

	// 3. Delete R2 file -> deletes from R2 and soft-deletes DB record
	if err := svc.DeleteFile(ctx, upR2.FileID); err != nil {
		t.Fatalf("DeleteFile R2: %v", err)
	}
	if r2DeleteCalls.Load() != 1 {
		t.Fatalf("expected R2 DELETE called once, got %d", r2DeleteCalls.Load())
	}
	if _, err := svc.GetFileURL(ctx, upR2.FileID); !errors.Is(err, domain.ErrInvalidFileState) {
		t.Fatalf("deleted file must not return URL, got %v", err)
	}

	// 4. Orphan Cleanup: insert an old PENDING file > 24h and verify cleanup marks EXPIRED
	stale := &domain.FileRecord{
		ID:               "fil_stale_1",
		TenantID:         "default",
		Provider:         "r2",
		Bucket:           "assets",
		ObjectKey:        "default/2025/01/orphan.png",
		OriginalFilename: "orphan.png",
		MIMEType:         "image/png",
		SizeBytes:        100,
		Visibility:       domain.VisibilityPrivate,
		Status:           domain.StatusPending,
		CreatedAt:        time.Now().UTC().Add(-48 * time.Hour),
		UpdatedAt:        time.Now().UTC().Add(-48 * time.Hour),
	}
	_ = repo.CreateFile(ctx, stale)

	cleanRes, err := svc.CleanupPending(ctx, 24*time.Hour)
	if err != nil {
		t.Fatalf("CleanupPending: %v", err)
	}
	if cleanRes.Scanned != 1 || cleanRes.Expired != 1 {
		t.Fatalf("unexpected cleanup result: %+v", cleanRes)
	}
}

type orderRecordingRepo struct {
	*memory.Store
	mu     sync.Mutex
	events []string
	skip   bool
}

func (r *orderRecordingRepo) MarkExpired(ctx context.Context, id string) (bool, error) {
	r.mu.Lock()
	r.events = append(r.events, "mark_expired")
	skip := r.skip
	r.mu.Unlock()
	if skip {
		return false, nil
	}
	return r.Store.MarkExpired(ctx, id)
}

func TestFileService_ConfirmRejectsBlankMIMEOversizeAndZeroByte(t *testing.T) {
	var headSize atomic.Int64
	var headType atomic.Value
	var deleteCalls atomic.Int32
	headType.Store("")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			if ct := headType.Load().(string); ct != "" {
				w.Header().Set("Content-Type", ct)
			}
			w.Header().Set("Content-Length", itoa64(headSize.Load()))
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			deleteCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	repo := memory.New()
	reg := storage.NewRegistry("r2")
	ad, err := r2.New(r2.Config{
		Endpoint:        srv.URL,
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Bucket:          "assets",
	}, srv.Client())
	if err != nil {
		t.Fatalf("r2.New: %v", err)
	}
	_ = reg.Register(ad)
	val := domain.NewValidator([]string{"image/png"}, 1024)
	svc := service.NewFileService(repo, reg, val, 15*time.Minute, time.Hour, nil)
	ctx := context.Background()

	// 1. Blank Content-Type + oversized upload must fail and delete the blob.
	up1, err := svc.PresignUpload(ctx, domain.PresignUploadRequest{
		Filename:   "big.png",
		MIMEType:   "image/png",
		SizeBytes:  100,
		Visibility: domain.VisibilityPrivate,
	})
	if err != nil {
		t.Fatalf("PresignUpload 1: %v", err)
	}
	headSize.Store(5000)
	if _, err := svc.ConfirmUpload(ctx, up1.FileID); !errors.Is(err, domain.ErrMetadataMismatch) {
		t.Fatalf("expected ErrMetadataMismatch for oversized blank Content-Type, got %v", err)
	}
	if deleteCalls.Load() != 1 {
		t.Fatalf("expected rejected oversized blob to be deleted, got %d", deleteCalls.Load())
	}

	// 2. Zero-byte upload must fail and NOT fall back to rec.SizeBytes.
	up2, err := svc.PresignUpload(ctx, domain.PresignUploadRequest{
		Filename:   "empty.png",
		MIMEType:   "image/png",
		SizeBytes:  100,
		Visibility: domain.VisibilityPrivate,
	})
	if err != nil {
		t.Fatalf("PresignUpload 2: %v", err)
	}
	headSize.Store(0)
	if _, err := svc.ConfirmUpload(ctx, up2.FileID); !errors.Is(err, domain.ErrMetadataMismatch) {
		t.Fatalf("expected ErrMetadataMismatch for 0-byte upload, got %v", err)
	}
	if deleteCalls.Load() != 2 {
		t.Fatalf("expected rejected 0-byte blob to be deleted, got %d", deleteCalls.Load())
	}
}

func TestFileService_InvalidBucketRejected(t *testing.T) {
	repo := memory.New()
	reg := storage.NewRegistry("r2")
	ad, _ := r2.New(r2.Config{
		Endpoint:        "https://example.r2.cloudflarestorage.com",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Bucket:          "assets",
	}, nil)
	_ = reg.Register(ad)
	svc := service.NewFileService(repo, reg, domain.NewValidator([]string{"image/png"}, 1024), 15*time.Minute, time.Hour, nil)

	for _, bad := range []string{"../secret", "UPPER", "a/b", "a", "bucket with space"} {
		_, err := svc.PresignUpload(context.Background(), domain.PresignUploadRequest{
			Filename:  "a.png",
			MIMEType:  "image/png",
			SizeBytes: 100,
			Bucket:    bad,
		})
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("bucket %q: expected ErrInvalidInput, got %v", bad, err)
		}
	}
}

func TestFileService_ConcurrentConfirmIdempotent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", "128")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	repo := memory.New()
	reg := storage.NewRegistry("r2")
	ad, _ := r2.New(r2.Config{
		Endpoint:        srv.URL,
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Bucket:          "assets",
	}, srv.Client())
	_ = reg.Register(ad)
	svc := service.NewFileService(repo, reg, domain.NewValidator([]string{"image/png"}, 1024), 15*time.Minute, time.Hour, nil)

	up, err := svc.PresignUpload(context.Background(), domain.PresignUploadRequest{
		Filename:  "ok.png",
		MIMEType:  "image/png",
		SizeBytes: 128,
	})
	if err != nil {
		t.Fatalf("PresignUpload: %v", err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, err := svc.ConfirmUpload(context.Background(), up.FileID)
			if err == nil && rec.Status != domain.StatusReady {
				err = errors.New("expected READY status")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ConfirmUpload failed: %v", err)
		}
	}
}

func TestFileService_CleanupMarksExpiredBeforeDeleteAndSkipsLostRace(t *testing.T) {
	base := memory.New()
	repo := &orderRecordingRepo{Store: base}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			repo.mu.Lock()
			repo.events = append(repo.events, "delete_object")
			repo.mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	reg := storage.NewRegistry("r2")
	ad, _ := r2.New(r2.Config{
		Endpoint:        srv.URL,
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Bucket:          "assets",
	}, srv.Client())
	_ = reg.Register(ad)
	svc := service.NewFileService(repo, reg, domain.NewValidator([]string{"image/png"}, 1024), 15*time.Minute, time.Hour, nil)
	ctx := context.Background()

	_ = base.CreateFile(ctx, &domain.FileRecord{
		ID:        "fil_old_1",
		Provider:  "r2",
		Bucket:    "assets",
		ObjectKey: "default/2025/01/a.png",
		MIMEType:  "image/png",
		SizeBytes: 100,
		Status:    domain.StatusPending,
		CreatedAt: time.Now().UTC().Add(-48 * time.Hour),
		UpdatedAt: time.Now().UTC().Add(-48 * time.Hour),
	})

	if _, err := svc.CleanupPending(ctx, 24*time.Hour); err != nil {
		t.Fatalf("CleanupPending: %v", err)
	}
	if len(repo.events) != 2 || repo.events[0] != "mark_expired" || repo.events[1] != "delete_object" {
		t.Fatalf("expected [mark_expired delete_object], got %v", repo.events)
	}

	// Simulate losing the race to a concurrent ConfirmUpload: MarkExpired returns false.
	repo.mu.Lock()
	repo.events = nil
	repo.skip = true
	repo.mu.Unlock()
	_ = base.CreateFile(ctx, &domain.FileRecord{
		ID:        "fil_old_2",
		Provider:  "r2",
		Bucket:    "assets",
		ObjectKey: "default/2025/01/b.png",
		MIMEType:  "image/png",
		SizeBytes: 100,
		Status:    domain.StatusPending,
		CreatedAt: time.Now().UTC().Add(-48 * time.Hour),
		UpdatedAt: time.Now().UTC().Add(-48 * time.Hour),
	})
	res, err := svc.CleanupPending(ctx, 24*time.Hour)
	if err != nil {
		t.Fatalf("CleanupPending race: %v", err)
	}
	if res.Expired != 0 {
		t.Fatalf("expected 0 expired when race lost, got %+v", res)
	}
	if len(repo.events) != 1 || repo.events[0] != "mark_expired" {
		t.Fatalf("expected cloud delete to be skipped when race lost, got %v", repo.events)
	}
}

func TestFileService_SaveProviderConfigValidatesAndUnregisterClearsDefault(t *testing.T) {
	repo := memory.New()
	reg := storage.NewRegistry("r2")
	svc := service.NewFileService(repo, reg, domain.NewValidator([]string{"image/png"}, 1024), 15*time.Minute, time.Hour, nil)
	ctx := context.Background()

	// Invalid enabled config must fail and NOT be written to repo.
	err := svc.SaveProviderConfig(ctx, "supabase", true, true, map[string]string{
		"project_url":      "not-a-url",
		"service_role_key": "srk",
		"bucket":           "media",
	})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid supabase url, got %v", err)
	}
	if _, getErr := repo.GetProviderConfig(ctx, "supabase"); !errors.Is(getErr, domain.ErrProviderNotFound) {
		t.Fatalf("invalid config must not persist to repo, got %v", getErr)
	}

	// Valid R2 enabled as default, then disabled -> default must clear.
	if err := svc.SaveProviderConfig(ctx, "r2", true, true, map[string]string{
		"account_id":        "acc1",
		"access_key_id":     "ak1",
		"secret_access_key": "sk1",
		"bucket":            "media",
	}); err != nil {
		t.Fatalf("SaveProviderConfig enable r2: %v", err)
	}
	if svc.DefaultProvider() != "r2" {
		t.Fatalf("expected default r2, got %q", svc.DefaultProvider())
	}
	if err := svc.SaveProviderConfig(ctx, "r2", false, false, nil); err != nil {
		t.Fatalf("SaveProviderConfig disable r2: %v", err)
	}
	if svc.DefaultProvider() != "" {
		t.Fatalf("expected empty default after disabling sole provider, got %q", svc.DefaultProvider())
	}
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
