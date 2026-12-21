package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"file-service/internal/adapter/console"
	httpserver "file-service/internal/adapter/http"
	"file-service/internal/adapter/mcp"
	"file-service/internal/adapter/repo/memory"
	"file-service/internal/adapter/repo/postgres"
	"file-service/internal/adapter/storage"
	"file-service/internal/adapter/storage/r2"
	supastorage "file-service/internal/adapter/storage/supabase"
	"file-service/internal/config"
	"file-service/internal/domain"
	"file-service/internal/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "err", err)
		os.Exit(1)
	}

	logger := newLogger(cfg.LogLevel, cfg.LogFormat)
	slog.SetDefault(logger)

	// 1. Metadata DB (Shared Supabase PostgreSQL in isolated `files` schema)
	var repo domain.FileRepository
	var db *sql.DB

	if cfg.DatabaseURL != "" {
		db, err = sql.Open("postgres", cfg.DatabaseURL)
		if err != nil {
			logger.Error("failed to open postgres connection", "err", err)
			os.Exit(1)
		}
		db.SetMaxOpenConns(cfg.DBMaxOpen)
		db.SetMaxIdleConns(cfg.DBMaxIdle)
		db.SetConnMaxLifetime(30 * time.Minute)
		defer db.Close()

		pgStore, err := postgres.New(db, cfg.DBSchema)
		if err != nil {
			logger.Error("failed to initialize postgres store", "err", err)
			os.Exit(1)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if err := pgStore.Ping(ctx); err != nil {
			cancel()
			logger.Error("failed to ping postgres database", "err", err)
			os.Exit(1)
		}
		if cfg.DBAutoMigrate {
			if err := pgStore.Migrate(ctx); err != nil {
				cancel()
				logger.Error("failed to run schema migration", "schema", cfg.DBSchema, "err", err)
				os.Exit(1)
			}
			logger.Info("database schema ready", "schema", cfg.DBSchema)
		}
		cancel()
		repo = pgStore
	} else {
		logger.Warn("DATABASE_URL not set; using ephemeral in-memory metadata store")
		repo = memory.New()
	}

	// 2. Register Env-Configured Storage Providers (Cloudflare R2 & Supabase Storage)
	registry := storage.NewRegistry(cfg.DefaultProvider)
	httpClient := &http.Client{Timeout: 15 * time.Second}

	if cfg.R2.Enabled {
		ad, err := r2.New(r2.Config{
			AccountID:       cfg.R2.AccountID,
			Endpoint:        cfg.R2.Endpoint,
			AccessKeyID:     cfg.R2.AccessKeyID,
			SecretAccessKey: cfg.R2.SecretAccessKey,
			Bucket:          cfg.R2.Bucket,
			PublicBaseURL:   cfg.R2.PublicBaseURL,
		}, httpClient)
		if err != nil {
			logger.Error("failed to initialize R2 adapter", "err", err)
		} else {
			_ = registry.Register(ad)
		}
	}
	if cfg.Supabase.Enabled {
		_ = registry.Register(supastorage.New(supastorage.Config{
			ProjectURL:     cfg.Supabase.ProjectURL,
			ServiceRoleKey: cfg.Supabase.ServiceRoleKey,
			Bucket:         cfg.Supabase.Bucket,
		}, httpClient))
	}

	// 3. Core FileService + Load Dynamic Storage Provider Configs from DB
	validator := domain.NewValidator(cfg.AllowedMIMETypes, cfg.MaxFileSizeBytes)
	fileSvc := service.NewFileService(repo, registry, validator, cfg.UploadURLExpiry, cfg.DownloadURLExpiry, logger)

	loadCtx, loadCancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := fileSvc.LoadProvidersFromDB(loadCtx); err != nil {
		logger.Warn("failed to load dynamic storage provider configs from DB", "err", err)
	}
	loadCancel()

	// 4. Mount REST API + Admin Console (/console) + Streamable HTTP MCP (/mcp)
	apiServer := httpserver.New(fileSvc, cfg.APIKeys, logger)

	consoleHandler := console.NewHandler(fileSvc, cfg.APIKeys, cfg.AppURL, cfg.DBSchema)
	apiServer.MountConsole(consoleHandler)

	mcpServer := mcp.NewServer(mcp.Config{
		BaseURL:      cfg.AppURL,
		APIKey:       cfg.APIKeys[0],
		APIKeys:      cfg.APIKeys,
		GuidePath:    "AI_GUIDE.md",
		MCPGuidePath: "MCP_GUIDE.md",
		SchemaPath:   "migrations/001_init_files_schema.sql",
	}, mcp.NewInProcessClient(apiServer))
	apiServer.MountMCP(mcpServer)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           apiServer,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		logger.Info("file & media service listening",
			"addr", srv.Addr,
			"schema", cfg.DBSchema,
			"default_provider", registry.DefaultName(),
			"providers", registry.List(),
			"console_url", cfg.AppURL+"/console",
			"mcp_endpoint", cfg.AppURL+"/mcp",
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP server error", "err", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	logger.Info("shutting down gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("HTTP shutdown error", "err", err)
	}
	logger.Info("shutdown complete")
}

func newLogger(level, format string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	if strings.EqualFold(format, "text") {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}
