package domain

import (
	"context"
	"time"
)

// StorageProvider is the Hexagonal Port every cloud object storage backend implements
// (Cloudflare R2, Supabase Storage, etc.).
type StorageProvider interface {
	Name() string
	DefaultBucket() string
	GenerateUploadURL(ctx context.Context, bucket, key, contentType string, maxSize int64, expiresIn time.Duration) (*SignedUploadResult, error)
	GenerateDownloadURL(ctx context.Context, bucket, key string, expiresIn time.Duration) (string, error)
	GetPublicURL(bucket, key string) string
	HeadObject(ctx context.Context, bucket, key string) (*ObjectMetadata, error)
	DeleteObject(ctx context.Context, bucket, key string) error
}

// FileRepository is the persistence Port backed by Supabase PostgreSQL (`files` schema)
// or an in-memory store for unit tests.
type FileRepository interface {
	Ping(ctx context.Context) error

	CreateFile(ctx context.Context, rec *FileRecord) error
	GetFileByID(ctx context.Context, id string) (*FileRecord, error)
	MarkReady(ctx context.Context, id string, actualSize int64, actualMIME string) (*FileRecord, error)
	MarkSoftDeleted(ctx context.Context, id string) error
	MarkExpired(ctx context.Context, id string) (bool, error)
	ListPendingOlderThan(ctx context.Context, cutoff time.Time, limit int) ([]*FileRecord, error)
	ListFiles(ctx context.Context, filter ListFilesFilter) ([]*FileRecord, int64, error)
	GetStats(ctx context.Context) (*FileStats, error)

	// Dynamic Provider Configs
	UpsertProviderConfig(ctx context.Context, rec ProviderConfigRecord) error
	GetProviderConfig(ctx context.Context, provider string) (*ProviderConfigRecord, error)
	ListProviderConfigs(ctx context.Context) ([]ProviderConfigRecord, error)
}
