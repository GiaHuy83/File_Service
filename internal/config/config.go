package config

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var validSchemaRe = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Config holds all 12-factor environment configuration for the File & Media Service.
type Config struct {
	Port      string
	AppURL    string
	LogLevel  string
	LogFormat string

	APIKeys []string

	DefaultProvider   string
	UploadURLExpiry   time.Duration
	DownloadURLExpiry time.Duration
	MaxFileSizeBytes  int64
	AllowedMIMETypes  []string

	DatabaseURL   string
	DBSchema      string
	DBMaxOpen     int
	DBMaxIdle     int
	DBAutoMigrate bool

	R2       R2Config
	Supabase SupabaseStorageConfig
}

type R2Config struct {
	Enabled         bool
	AccountID       string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
	Bucket          string
	PublicBaseURL   string
}

type SupabaseStorageConfig struct {
	Enabled        bool
	ProjectURL     string
	ServiceRoleKey string
	Bucket         string
}

// Load reads configuration strictly from environment variables.
func Load() (*Config, error) {
	defaultMIMEs := []string{
		"image/jpeg", "image/png", "image/webp", "image/gif",
		"application/pdf", "text/plain", "video/mp4",
	}
	allowed := splitCSV(os.Getenv("ALLOWED_MIME_TYPES"))
	if len(allowed) == 0 {
		allowed = defaultMIMEs
	}

	cfg := &Config{
		Port:              getEnv("PORT", "8082"),
		AppURL:            strings.TrimRight(getEnv("APP_URL", "http://localhost:8082"), "/"),
		LogLevel:          getEnv("LOG_LEVEL", "info"),
		LogFormat:         getEnv("LOG_FORMAT", "json"),
		APIKeys:           splitCSV(os.Getenv("API_KEYS")),
		DefaultProvider:   strings.ToLower(getEnv("DEFAULT_STORAGE_PROVIDER", "supabase")),
		UploadURLExpiry:   time.Duration(getEnvInt("UPLOAD_URL_EXPIRES_SECONDS", 900)) * time.Second,
		DownloadURLExpiry: time.Duration(getEnvInt("DOWNLOAD_URL_EXPIRES_SECONDS", 3600)) * time.Second,
		MaxFileSizeBytes:  getEnvInt64("MAX_FILE_SIZE_BYTES", 25*1024*1024),
		AllowedMIMETypes:  allowed,

		DatabaseURL:   os.Getenv("DATABASE_URL"),
		DBSchema:      getEnv("DB_SCHEMA", "files"),
		DBMaxOpen:     getEnvInt("DB_MAX_OPEN_CONNS", 15),
		DBMaxIdle:     getEnvInt("DB_MAX_IDLE_CONNS", 5),
		DBAutoMigrate: getEnvBool("DB_AUTO_MIGRATE", true),

		R2: R2Config{
			Enabled:         getEnvBool("R2_ENABLED", false),
			AccountID:       os.Getenv("R2_ACCOUNT_ID"),
			Endpoint:        strings.TrimRight(os.Getenv("R2_ENDPOINT"), "/"),
			AccessKeyID:     os.Getenv("R2_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("R2_SECRET_ACCESS_KEY"),
			Bucket:          os.Getenv("R2_BUCKET"),
			PublicBaseURL:   strings.TrimRight(os.Getenv("R2_PUBLIC_BASE_URL"), "/"),
		},
		Supabase: SupabaseStorageConfig{
			Enabled:        getEnvBool("SUPABASE_STORAGE_ENABLED", false),
			ProjectURL:     strings.TrimRight(os.Getenv("SUPABASE_URL"), "/"),
			ServiceRoleKey: os.Getenv("SUPABASE_SERVICE_ROLE_KEY"),
			Bucket:         getEnv("SUPABASE_STORAGE_BUCKET", "media"),
		},
	}

	if !validSchemaRe.MatchString(cfg.DBSchema) {
		return nil, fmt.Errorf("invalid DB_SCHEMA %q: must match ^[a-z_][a-z0-9_]*$", cfg.DBSchema)
	}
	if len(cfg.APIKeys) == 0 {
		return nil, fmt.Errorf("API_KEYS must be set")
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	if v == "" {
		return fallback
	}
	return v == "true" || v == "1" || v == "yes"
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
