package httpserver_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"file-service/internal/adapter/console"
	httpserver "file-service/internal/adapter/http"
	"file-service/internal/adapter/mcp"
	"file-service/internal/adapter/repo/memory"
	"file-service/internal/adapter/storage"
	"file-service/internal/domain"
	"file-service/internal/service"
)

func TestHTTP_ConsoleHotReloadAndMCP(t *testing.T) {
	repo := memory.New()
	reg := storage.NewRegistry("r2")
	val := domain.NewValidator([]string{"image/png"}, 5*1024*1024)
	svc := service.NewFileService(repo, reg, val, 15*time.Minute, time.Hour, nil)

	apiSrv := httpserver.New(svc, []string{"file-key"}, nil)
	apiSrv.MountConsole(console.NewHandler(svc, []string{"file-key"}, "http://localhost:8082", "files"))
	apiSrv.MountMCP(mcp.NewServer(mcp.Config{
		BaseURL: "http://localhost:8082",
		APIKey:  "file-key",
		APIKeys: []string{"file-key"},
	}, mcp.NewInProcessClient(apiSrv)))

	// 1. GET /health -> 200 OK
	rec := httptest.NewRecorder()
	apiSrv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health = %d, want 200", rec.Code)
	}

	// 2. GET /console -> 200 OK HTML
	rec = httptest.NewRecorder()
	apiSrv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/console", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /console = %d, want 200", rec.Code)
	}

	// 3. Hot-reload Cloudflare R2 via Console API -> 200 OK
	body := `{"enabled":true,"is_default":true,"config":{"account_id":"acc123","access_key_id":"ak","secret_access_key":"sk","bucket":"media","public_base_url":"https://cdn.test"}}`
	req := httptest.NewRequest(http.MethodPut, "/console/api/providers/r2", bytes.NewBufferString(body))
	req.Header.Set("X-API-Key", "file-key")
	rec = httptest.NewRecorder()
	apiSrv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /console/api/providers/r2 = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	// 4. POST /api/v1/files/presign-upload -> 201 Created
	presignBody := `{"filename":"pic.png","mime_type":"image/png","size_bytes":1024,"visibility":"PUBLIC"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/files/presign-upload", bytes.NewBufferString(presignBody))
	req.Header.Set("X-API-Key", "file-key")
	rec = httptest.NewRecorder()
	apiSrv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/files/presign-upload = %d, want 201: %s", rec.Code, rec.Body.String())
	}

	// 5. POST /mcp tools/call check_health -> 200 OK
	mcpReq := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"check_health","arguments":{}}}`
	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(mcpReq))
	req.Header.Set("X-API-Key", "file-key")
	rec = httptest.NewRecorder()
	apiSrv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /mcp = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	// 6. Huge older_than_hours must clamp safely and never expire a fresh pending upload.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/internal/cleanup-pending?older_than_hours=999999999", nil)
	req.Header.Set("X-API-Key", "file-key")
	rec = httptest.NewRecorder()
	apiSrv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST cleanup-pending = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	items, _, err := svc.ListFiles(context.Background(), domain.ListFilesFilter{Status: domain.StatusPending})
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected fresh pending upload to remain PENDING after huge older_than_hours, got %d items", len(items))
	}
}
