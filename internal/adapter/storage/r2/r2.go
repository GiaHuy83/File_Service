package r2

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"file-service/internal/domain"
)

const (
	region  = "auto"
	service = "s3"
)

// Config holds Cloudflare R2 S3-compatible credentials.
type Config struct {
	AccountID       string
	Endpoint        string // Optional override; defaults to https://<account_id>.r2.cloudflarestorage.com
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	PublicBaseURL   string // Optional custom CDN domain (e.g. https://cdn.example.com)
}

// Adapter implements domain.StorageProvider for Cloudflare R2 using pure Go
// AWS Signature Version 4 (AWS4-HMAC-SHA256) with zero external SDK overhead.
type Adapter struct {
	cfg        Config
	endpoint   *url.URL
	httpClient *http.Client
}

func New(cfg Config, httpClient *http.Client) (*Adapter, error) {
	ep := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if ep == "" && cfg.AccountID != "" {
		ep = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", strings.TrimSpace(cfg.AccountID))
	}
	if ep == "" {
		ep = "https://r2.cloudflarestorage.com"
	}
	parsed, err := url.Parse(ep)
	if err != nil {
		return nil, fmt.Errorf("invalid R2 endpoint %q: %w", ep, err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid R2 endpoint %q: must use http or https with a valid host", ep)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	return &Adapter{
		cfg:        cfg,
		endpoint:   parsed,
		httpClient: httpClient,
	}, nil
}

func (a *Adapter) Name() string          { return "r2" }
func (a *Adapter) DefaultBucket() string { return a.cfg.Bucket }

func (a *Adapter) resolveBucket(bucket string) string {
	if strings.TrimSpace(bucket) != "" {
		return strings.TrimSpace(bucket)
	}
	return a.cfg.Bucket
}

// GenerateUploadURL produces an AWS SigV4 presigned PUT URL directly to Cloudflare R2.
func (a *Adapter) GenerateUploadURL(_ context.Context, bucket, key, contentType string, _ int64, expiresIn time.Duration) (*domain.SignedUploadResult, error) {
	if a.cfg.AccessKeyID == "" || a.cfg.SecretAccessKey == "" {
		return nil, fmt.Errorf("%w: R2 access credentials are not configured", domain.ErrStorageFailure)
	}
	b := a.resolveBucket(bucket)
	if b == "" {
		return nil, fmt.Errorf("%w: R2 bucket is not configured", domain.ErrStorageFailure)
	}
	if expiresIn <= 0 {
		expiresIn = 15 * time.Minute
	}

	now := time.Now().UTC()
	signedURL := a.presignURL(http.MethodPut, b, key, expiresIn, now)

	headers := map[string]string{}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	return &domain.SignedUploadResult{
		UploadURL: signedURL,
		Method:    http.MethodPut,
		Headers:   headers,
		ExpiresAt: now.Add(expiresIn),
	}, nil
}

// GenerateDownloadURL produces an AWS SigV4 presigned GET URL for private files.
func (a *Adapter) GenerateDownloadURL(_ context.Context, bucket, key string, expiresIn time.Duration) (string, error) {
	if a.cfg.AccessKeyID == "" || a.cfg.SecretAccessKey == "" {
		return "", fmt.Errorf("%w: R2 access credentials are not configured", domain.ErrStorageFailure)
	}
	b := a.resolveBucket(bucket)
	if expiresIn <= 0 {
		expiresIn = time.Hour
	}
	return a.presignURL(http.MethodGet, b, key, expiresIn, time.Now().UTC()), nil
}

// GetPublicURL returns the public CDN URL if configured, otherwise the path-style R2 URL.
func (a *Adapter) GetPublicURL(bucket, key string) string {
	cleanKey := strings.TrimLeft(key, "/")
	if a.cfg.PublicBaseURL != "" {
		return a.cfg.PublicBaseURL + "/" + cleanKey
	}
	return fmt.Sprintf("%s/%s/%s", strings.TrimRight(a.endpoint.String(), "/"), s3Escape(a.resolveBucket(bucket)), cleanKey)
}

// HeadObject executes a SigV4-signed HEAD request against Cloudflare R2 to verify existence,
// actual Content-Length, and Content-Type.
func (a *Adapter) HeadObject(ctx context.Context, bucket, key string) (*domain.ObjectMetadata, error) {
	req, err := a.newSignedRequest(ctx, http.MethodHead, a.resolveBucket(bucket), key)
	if err != nil {
		return nil, err
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: r2 HEAD failed: %v", domain.ErrStorageFailure, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusNotFound {
		return &domain.ObjectMetadata{Exists: false}, nil
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%w: r2 HEAD HTTP %d", domain.ErrStorageFailure, resp.StatusCode)
	}

	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	return &domain.ObjectMetadata{
		Exists:      true,
		SizeBytes:   size,
		ContentType: resp.Header.Get("Content-Type"),
		ETag:        strings.Trim(resp.Header.Get("ETag"), `"`),
	}, nil
}

// DeleteObject executes a SigV4-signed DELETE request against Cloudflare R2.
func (a *Adapter) DeleteObject(ctx context.Context, bucket, key string) error {
	req, err := a.newSignedRequest(ctx, http.MethodDelete, a.resolveBucket(bucket), key)
	if err != nil {
		return err
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: r2 DELETE failed: %v", domain.ErrStorageFailure, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK {
		return nil
	}
	return fmt.Errorf("%w: r2 DELETE HTTP %d", domain.ErrStorageFailure, resp.StatusCode)
}

func (a *Adapter) canonicalPath(bucket, key string) string {
	segs := []string{s3Escape(bucket)}
	for _, s := range strings.Split(strings.TrimLeft(key, "/"), "/") {
		if s != "" {
			segs = append(segs, s3Escape(s))
		}
	}
	return "/" + strings.Join(segs, "/")
}

func (a *Adapter) presignURL(method, bucket, key string, expiresIn time.Duration, now time.Time) string {
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	canonURI := a.canonicalPath(bucket, key)

	expSec := int64(expiresIn.Seconds())
	if expSec < 1 {
		expSec = 60
	}
	if expSec > 604800 {
		expSec = 604800 // S3 SigV4 max 7 days
	}

	queryParams := map[string]string{
		"X-Amz-Algorithm":     "AWS4-HMAC-SHA256",
		"X-Amz-Credential":    a.cfg.AccessKeyID + "/" + scope,
		"X-Amz-Date":          amzDate,
		"X-Amz-Expires":       strconv.FormatInt(expSec, 10),
		"X-Amz-SignedHeaders": "host",
	}
	canonQuery := canonicalQueryString(queryParams)
	canonHeaders := fmt.Sprintf("host:%s\n", a.endpoint.Host)
	canonReq := strings.Join([]string{
		method,
		canonURI,
		canonQuery,
		canonHeaders,
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonReq)),
	}, "\n")

	signingKey := deriveSigningKey(a.cfg.SecretAccessKey, dateStamp, region, service)
	sig := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))

	return fmt.Sprintf("%s://%s%s?%s&X-Amz-Signature=%s",
		a.endpoint.Scheme, a.endpoint.Host, canonURI, canonQuery, sig)
}

func (a *Adapter) newSignedRequest(ctx context.Context, method, bucket, key string) (*http.Request, error) {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	canonURI := a.canonicalPath(bucket, key)
	payloadHash := sha256Hex(nil)

	targetURL := fmt.Sprintf("%s://%s%s", a.endpoint.Scheme, a.endpoint.Host, canonURI)
	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Host", a.endpoint.Host)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	req.Header.Set("X-Amz-Date", amzDate)

	canonHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		a.endpoint.Host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"

	canonReq := strings.Join([]string{
		method,
		canonURI,
		"",
		canonHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonReq)),
	}, "\n")

	signingKey := deriveSigningKey(a.cfg.SecretAccessKey, dateStamp, region, service)
	sig := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		a.cfg.AccessKeyID, scope, signedHeaders, sig,
	))
	return req, nil
}

func deriveSigningKey(secret, dateStamp, reg, svc string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(reg))
	kService := hmacSHA256(kRegion, []byte(svc))
	return hmacSHA256(kService, []byte("aws4_request"))
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func canonicalQueryString(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, s3Escape(k)+"="+s3Escape(params[k]))
	}
	return strings.Join(parts, "&")
}

func s3Escape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}
