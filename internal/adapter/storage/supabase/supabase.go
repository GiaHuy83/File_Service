package supabase

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"file-service/internal/domain"
)

// Config holds Supabase Storage REST API credentials.
type Config struct {
	ProjectURL     string // e.g. https://<project-ref>.supabase.co
	ServiceRoleKey string
	Bucket         string
}

// Adapter implements domain.StorageProvider using Supabase Storage's native REST API
// (Service Role Key) so Supabase signed upload URLs and bucket policies work cleanly.
type Adapter struct {
	cfg        Config
	httpClient *http.Client
}

func New(cfg Config, httpClient *http.Client) *Adapter {
	cfg.ProjectURL = strings.TrimRight(strings.TrimSpace(cfg.ProjectURL), "/")
	if cfg.Bucket == "" {
		cfg.Bucket = "media"
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Adapter{cfg: cfg, httpClient: httpClient}
}

func (a *Adapter) Name() string          { return "supabase" }
func (a *Adapter) DefaultBucket() string { return a.cfg.Bucket }

func (a *Adapter) resolveBucket(bucket string) string {
	if strings.TrimSpace(bucket) != "" {
		return strings.TrimSpace(bucket)
	}
	return a.cfg.Bucket
}

// GenerateUploadURL calls POST /storage/v1/object/upload/sign/{bucket}/{key}.
func (a *Adapter) GenerateUploadURL(ctx context.Context, bucket, key, contentType string, _ int64, expiresIn time.Duration) (*domain.SignedUploadResult, error) {
	if a.cfg.ProjectURL == "" || a.cfg.ServiceRoleKey == "" {
		return nil, fmt.Errorf("%w: Supabase Storage URL or Service Role Key is not configured", domain.ErrStorageFailure)
	}
	b := url.PathEscape(a.resolveBucket(bucket))
	cleanKey := strings.TrimLeft(key, "/")
	endpoint := fmt.Sprintf("%s/storage/v1/object/upload/sign/%s/%s", a.cfg.ProjectURL, b, cleanKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte(`{}`)))
	if err != nil {
		return nil, err
	}
	a.setAuthHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: supabase sign upload failed: %v", domain.ErrStorageFailure, err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%w: supabase sign upload HTTP %d: %s", domain.ErrStorageFailure, resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("%w: invalid supabase sign upload JSON: %v", domain.ErrStorageFailure, err)
	}

	fullURL := parsed.URL
	if strings.HasPrefix(fullURL, "/") {
		fullURL = a.cfg.ProjectURL + "/storage/v1" + fullURL
	}
	if expiresIn <= 0 {
		expiresIn = 2 * time.Hour // Supabase signed upload URLs default to 2h
	}

	headers := map[string]string{}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	return &domain.SignedUploadResult{
		UploadURL: fullURL,
		Method:    http.MethodPut,
		Headers:   headers,
		ExpiresAt: time.Now().UTC().Add(expiresIn),
	}, nil
}

// GenerateDownloadURL calls POST /storage/v1/object/sign/{bucket}/{key} for private files.
func (a *Adapter) GenerateDownloadURL(ctx context.Context, bucket, key string, expiresIn time.Duration) (string, error) {
	if a.cfg.ProjectURL == "" || a.cfg.ServiceRoleKey == "" {
		return "", fmt.Errorf("%w: Supabase Storage credentials are not configured", domain.ErrStorageFailure)
	}
	b := url.PathEscape(a.resolveBucket(bucket))
	cleanKey := strings.TrimLeft(key, "/")
	expSec := int(expiresIn.Seconds())
	if expSec <= 0 {
		expSec = 3600
	}

	endpoint := fmt.Sprintf("%s/storage/v1/object/sign/%s/%s", a.cfg.ProjectURL, b, cleanKey)
	body, _ := json.Marshal(map[string]int{"expiresIn": expSec})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	a.setAuthHeaders(req)
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: supabase sign download failed: %v", domain.ErrStorageFailure, err)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("%w: supabase sign download HTTP %d: %s", domain.ErrStorageFailure, resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		SignedURL string `json:"signedURL"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("%w: invalid supabase sign download JSON: %v", domain.ErrStorageFailure, err)
	}
	if strings.HasPrefix(parsed.SignedURL, "/") {
		return a.cfg.ProjectURL + "/storage/v1" + parsed.SignedURL, nil
	}
	return parsed.SignedURL, nil
}

// GetPublicURL returns the public Supabase Storage bucket URL.
func (a *Adapter) GetPublicURL(bucket, key string) string {
	return fmt.Sprintf("%s/storage/v1/object/public/%s/%s",
		a.cfg.ProjectURL, url.PathEscape(a.resolveBucket(bucket)), strings.TrimLeft(key, "/"))
}

// HeadObject calls HEAD /storage/v1/object/authenticated/{bucket}/{key} with Service Role Key.
func (a *Adapter) HeadObject(ctx context.Context, bucket, key string) (*domain.ObjectMetadata, error) {
	b := url.PathEscape(a.resolveBucket(bucket))
	cleanKey := strings.TrimLeft(key, "/")
	endpoint := fmt.Sprintf("%s/storage/v1/object/authenticated/%s/%s", a.cfg.ProjectURL, b, cleanKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodHead, endpoint, nil)
	if err != nil {
		return nil, err
	}
	a.setAuthHeaders(req)

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: supabase HEAD failed: %v", domain.ErrStorageFailure, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
		return &domain.ObjectMetadata{Exists: false}, nil
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%w: supabase HEAD HTTP %d", domain.ErrStorageFailure, resp.StatusCode)
	}

	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	return &domain.ObjectMetadata{
		Exists:      true,
		SizeBytes:   size,
		ContentType: resp.Header.Get("Content-Type"),
		ETag:        strings.Trim(resp.Header.Get("ETag"), `"`),
	}, nil
}

// DeleteObject calls DELETE /storage/v1/object/{bucket}/{key}.
func (a *Adapter) DeleteObject(ctx context.Context, bucket, key string) error {
	b := url.PathEscape(a.resolveBucket(bucket))
	cleanKey := strings.TrimLeft(key, "/")
	endpoint := fmt.Sprintf("%s/storage/v1/object/%s/%s", a.cfg.ProjectURL, b, cleanKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	a.setAuthHeaders(req)

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: supabase DELETE failed: %v", domain.ErrStorageFailure, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return fmt.Errorf("%w: supabase DELETE HTTP %d", domain.ErrStorageFailure, resp.StatusCode)
}

func (a *Adapter) setAuthHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+a.cfg.ServiceRoleKey)
	req.Header.Set("apikey", a.cfg.ServiceRoleKey)
}
