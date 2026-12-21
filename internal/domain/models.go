package domain

import "time"

type Visibility string

const (
	VisibilityPublic  Visibility = "PUBLIC"
	VisibilityPrivate Visibility = "PRIVATE"
)

func (v Visibility) IsValid() bool {
	return v == VisibilityPublic || v == VisibilityPrivate
}

type FileStatus string

const (
	StatusPending FileStatus = "PENDING"
	StatusReady   FileStatus = "READY"
	StatusExpired FileStatus = "EXPIRED"
	StatusDeleted FileStatus = "DELETED"
)

// FileRecord is the persisted metadata row in `files.files`.
type FileRecord struct {
	ID               string            `json:"id"`
	TenantID         string            `json:"tenant_id"`
	OwnerID          string            `json:"owner_id,omitempty"`
	Provider         string            `json:"provider"` // r2 | supabase
	Bucket           string            `json:"bucket"`
	ObjectKey        string            `json:"object_key"`
	OriginalFilename string            `json:"original_filename"`
	MIMEType         string            `json:"mime_type"`
	SizeBytes        int64             `json:"size_bytes"`
	ActualSizeBytes  int64             `json:"actual_size_bytes,omitempty"`
	Visibility       Visibility        `json:"visibility"`
	Status           FileStatus        `json:"status"`
	Metadata         map[string]string `json:"metadata,omitempty"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
	ConfirmedAt      *time.Time        `json:"confirmed_at,omitempty"`
	DeletedAt        *time.Time        `json:"deleted_at,omitempty"`
}

// PresignUploadRequest is the inbound API payload for POST /api/v1/files/presign-upload.
type PresignUploadRequest struct {
	Filename   string            `json:"filename"`
	MIMEType   string            `json:"mime_type"`
	SizeBytes  int64             `json:"size_bytes"`
	Visibility Visibility        `json:"visibility"`
	TenantID   string            `json:"tenant_id,omitempty"`
	OwnerID    string            `json:"owner_id,omitempty"`
	Provider   string            `json:"provider,omitempty"` // Optional override: r2 | supabase
	Bucket     string            `json:"bucket,omitempty"`   // Optional bucket override
	Metadata   map[string]string `json:"metadata,omitempty"`
}

// PresignUploadResponse is returned to the client for direct-to-storage upload.
type PresignUploadResponse struct {
	FileID    string            `json:"file_id"`
	Provider  string            `json:"provider"`
	Bucket    string            `json:"bucket"`
	ObjectKey string            `json:"object_key"`
	UploadURL string            `json:"upload_url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// SignedUploadResult is returned by StorageProvider.GenerateUploadURL.
type SignedUploadResult struct {
	UploadURL string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// ObjectMetadata is returned by StorageProvider.HeadObject.
type ObjectMetadata struct {
	Exists      bool
	SizeBytes   int64
	ContentType string
	ETag        string
}

// FileURLResponse is returned by GET /api/v1/files/{id}/url.
type FileURLResponse struct {
	FileID     string     `json:"file_id"`
	Provider   string     `json:"provider"`
	Visibility Visibility `json:"visibility"`
	URL        string     `json:"url"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// CleanupResult summarizes POST /api/v1/internal/cleanup-pending.
type CleanupResult struct {
	Scanned int      `json:"scanned"`
	Expired int      `json:"expired"`
	Errors  []string `json:"errors,omitempty"`
}

// ListFilesFilter filters files in the Admin Console.
type ListFilesFilter struct {
	Status     FileStatus
	Provider   string
	Visibility Visibility
	Search     string
	Limit      int
	Offset     int
}

// FileStats aggregates storage metrics for the Admin Console overview.
type FileStats struct {
	TotalCount     int64 `json:"total_count"`
	ReadyCount     int64 `json:"ready_count"`
	PendingCount   int64 `json:"pending_count"`
	ExpiredCount   int64 `json:"expired_count"`
	DeletedCount   int64 `json:"deleted_count"`
	TotalSizeBytes int64 `json:"total_size_bytes"`
}

// ProviderConfigRecord persists dynamic storage credentials in `files.provider_configs`.
type ProviderConfigRecord struct {
	Provider  string            `json:"provider"`
	Enabled   bool              `json:"enabled"`
	IsDefault bool              `json:"is_default"`
	Config    map[string]string `json:"config"`
	UpdatedAt time.Time         `json:"updated_at"`
}
