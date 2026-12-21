package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
