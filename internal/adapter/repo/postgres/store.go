package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"file-service/internal/domain"
)

var validSchemaRe = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Store implements domain.FileRepository backed by Supabase PostgreSQL
// in an isolated schema (default: `files`).
type Store struct {
	db     *sql.DB
	schema string
}

func New(db *sql.DB, schema string) (*Store, error) {
	if schema == "" {
		schema = "files"
	}
	if !validSchemaRe.MatchString(schema) {
		return nil, fmt.Errorf("invalid postgres schema name %q", schema)
	}
	return &Store{db: db, schema: schema}, nil
}

func (s *Store) tbl(name string) string { return s.schema + "." + name }

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) Migrate(ctx context.Context) error {
	stmts := []string{
		fmt.Sprintf(`CREATE SCHEMA IF NOT EXISTS %s`, s.schema),
		fmt.Sprintf(`REVOKE ALL ON SCHEMA %s FROM PUBLIC`, s.schema),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id                 TEXT PRIMARY KEY,
			tenant_id          TEXT NOT NULL DEFAULT 'default',
			owner_id           TEXT NOT NULL DEFAULT '',
			provider           TEXT NOT NULL CHECK (provider IN ('r2','supabase')),
			bucket             TEXT NOT NULL,
			object_key         TEXT NOT NULL,
			original_filename  TEXT NOT NULL,
			mime_type          TEXT NOT NULL,
			size_bytes         BIGINT NOT NULL CHECK (size_bytes > 0),
			actual_size_bytes  BIGINT NOT NULL DEFAULT 0,
			visibility         TEXT NOT NULL CHECK (visibility IN ('PUBLIC','PRIVATE')),
			status             TEXT NOT NULL CHECK (status IN ('PENDING','READY','EXPIRED','DELETED')),
			metadata           JSONB NOT NULL DEFAULT '{}'::jsonb,
			created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			confirmed_at       TIMESTAMPTZ,
			deleted_at         TIMESTAMPTZ,
			UNIQUE (provider, bucket, object_key)
		)`, s.tbl("files")),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS idx_%s_active_created ON %s (status, created_at DESC) WHERE deleted_at IS NULL`, s.schema, s.tbl("files")),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS idx_%s_pending_cleanup ON %s (created_at ASC) WHERE status = 'PENDING' AND deleted_at IS NULL`, s.schema, s.tbl("files")),
		fmt.Sprintf(`CREATE INDEX IF NOT EXISTS idx_%s_tenant_owner ON %s (tenant_id, owner_id) WHERE deleted_at IS NULL`, s.schema, s.tbl("files")),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			provider           TEXT PRIMARY KEY CHECK (provider IN ('r2','supabase')),
			enabled            BOOLEAN NOT NULL DEFAULT FALSE,
			is_default         BOOLEAN NOT NULL DEFAULT FALSE,
			config             JSONB NOT NULL DEFAULT '{}'::jsonb,
			updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`, s.tbl("provider_configs")),
		fmt.Sprintf(`ALTER TABLE %s ENABLE ROW LEVEL SECURITY`, s.tbl("files")),
		fmt.Sprintf(`ALTER TABLE %s ENABLE ROW LEVEL SECURITY`, s.tbl("provider_configs")),
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate failed: %w", err)
		}
	}
	return nil
}

const fileCols = `id, tenant_id, owner_id, provider, bucket, object_key,
	original_filename, mime_type, size_bytes, actual_size_bytes, visibility,
	status, metadata, created_at, updated_at, confirmed_at, deleted_at`

func scanFile(row interface{ Scan(dest ...any) error }) (*domain.FileRecord, error) {
	var f domain.FileRecord
	var vis, st string
	var metaBytes []byte
	var confirmedAt, deletedAt sql.NullTime

	err := row.Scan(
		&f.ID, &f.TenantID, &f.OwnerID, &f.Provider, &f.Bucket, &f.ObjectKey,
		&f.OriginalFilename, &f.MIMEType, &f.SizeBytes, &f.ActualSizeBytes, &vis,
		&st, &metaBytes, &f.CreatedAt, &f.UpdatedAt, &confirmedAt, &deletedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrFileNotFound
		}
		return nil, err
	}
	f.Visibility = domain.Visibility(vis)
	f.Status = domain.FileStatus(st)
	if confirmedAt.Valid {
		t := confirmedAt.Time.UTC()
		f.ConfirmedAt = &t
	}
	if deletedAt.Valid {
		t := deletedAt.Time.UTC()
		f.DeletedAt = &t
	}
	if len(metaBytes) > 0 {
		_ = json.Unmarshal(metaBytes, &f.Metadata)
	}
	return &f, nil
}

func (s *Store) CreateFile(ctx context.Context, f *domain.FileRecord) error {
	metaJSON := []byte("{}")
	if len(f.Metadata) > 0 {
		b, err := json.Marshal(f.Metadata)
		if err != nil {
			return err
		}
		metaJSON = b
	}
	q := fmt.Sprintf(`INSERT INTO %s (
		id, tenant_id, owner_id, provider, bucket, object_key,
		original_filename, mime_type, size_bytes, actual_size_bytes,
		visibility, status, metadata, created_at, updated_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, s.tbl("files"))
	_, err := s.db.ExecContext(ctx, q,
		f.ID, f.TenantID, f.OwnerID, f.Provider, f.Bucket, f.ObjectKey,
		f.OriginalFilename, f.MIMEType, f.SizeBytes, f.ActualSizeBytes,
		string(f.Visibility), string(f.Status), metaJSON, f.CreatedAt, f.UpdatedAt,
	)
	return err
}

func (s *Store) GetFileByID(ctx context.Context, id string) (*domain.FileRecord, error) {
	q := fmt.Sprintf(`SELECT %s FROM %s WHERE id = $1`, fileCols, s.tbl("files"))
	return scanFile(s.db.QueryRowContext(ctx, q, id))
}

func (s *Store) MarkReady(ctx context.Context, id string, actualSize int64, actualMIME string) (*domain.FileRecord, error) {
	q := fmt.Sprintf(`UPDATE %s SET
		status = 'READY',
		actual_size_bytes = $1,
		mime_type = CASE WHEN $2 <> '' THEN $2 ELSE mime_type END,
		confirmed_at = NOW(),
		updated_at = NOW()
		WHERE id = $3 AND status = 'PENDING' AND deleted_at IS NULL
		RETURNING %s`, s.tbl("files"), fileCols)
	f, err := scanFile(s.db.QueryRowContext(ctx, q, actualSize, actualMIME, id))
	if errors.Is(err, domain.ErrFileNotFound) {
		return nil, domain.ErrInvalidFileState
	}
	return f, err
}

func (s *Store) MarkSoftDeleted(ctx context.Context, id string) error {
	q := fmt.Sprintf(`UPDATE %s SET status = 'DELETED', deleted_at = NOW(), updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL`, s.tbl("files"))
	_, err := s.db.ExecContext(ctx, q, id)
	return err
}

func (s *Store) MarkExpired(ctx context.Context, id string) (bool, error) {
	q := fmt.Sprintf(`UPDATE %s SET status = 'EXPIRED', updated_at = NOW() WHERE id = $1 AND status = 'PENDING' AND deleted_at IS NULL`, s.tbl("files"))
	res, err := s.db.ExecContext(ctx, q, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (s *Store) ListPendingOlderThan(ctx context.Context, cutoff time.Time, limit int) ([]*domain.FileRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := fmt.Sprintf(`SELECT %s FROM %s WHERE status = 'PENDING' AND deleted_at IS NULL AND created_at < $1 ORDER BY created_at ASC LIMIT $2`,
		fileCols, s.tbl("files"))
	rows, err := s.db.QueryContext(ctx, q, cutoff, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*domain.FileRecord
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) ListFiles(ctx context.Context, filter domain.ListFilesFilter) ([]*domain.FileRecord, int64, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	var conds []string
	var args []any
	idx := 1

	if filter.Status != "" {
		conds = append(conds, fmt.Sprintf("status = $%d", idx))
		args = append(args, string(filter.Status))
		idx++
	}
	if p := strings.ToLower(strings.TrimSpace(filter.Provider)); p != "" {
		conds = append(conds, fmt.Sprintf("provider = $%d", idx))
		args = append(args, p)
		idx++
	}
	if filter.Visibility != "" {
		conds = append(conds, fmt.Sprintf("visibility = $%d", idx))
		args = append(args, string(filter.Visibility))
		idx++
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		like := "%" + q + "%"
		conds = append(conds, fmt.Sprintf("(id ILIKE $%d OR original_filename ILIKE $%d OR object_key ILIKE $%d OR tenant_id ILIKE $%d)", idx, idx, idx, idx))
		args = append(args, like)
		idx++
	}

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s%s`, s.tbl("files"), where), args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	listQ := fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY created_at DESC LIMIT $%d OFFSET $%d`,
		fileCols, s.tbl("files"), where, idx, idx+1)
	rows, err := s.db.QueryContext(ctx, listQ, append(append([]any{}, args...), limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []*domain.FileRecord
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, f)
	}
	return out, total, rows.Err()
}

func (s *Store) GetStats(ctx context.Context) (*domain.FileStats, error) {
	stats := &domain.FileStats{}
	q := fmt.Sprintf(`SELECT status, COUNT(*), COALESCE(SUM(CASE WHEN actual_size_bytes > 0 THEN actual_size_bytes ELSE size_bytes END), 0) FROM %s GROUP BY status`, s.tbl("files"))
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var cnt, sz int64
		if err := rows.Scan(&st, &cnt, &sz); err != nil {
			return nil, err
		}
		stats.TotalCount += cnt
		switch domain.FileStatus(st) {
		case domain.StatusReady:
			stats.ReadyCount += cnt
			stats.TotalSizeBytes += sz
		case domain.StatusPending:
			stats.PendingCount += cnt
		case domain.StatusExpired:
			stats.ExpiredCount += cnt
		case domain.StatusDeleted:
			stats.DeletedCount += cnt
		}
	}
	return stats, rows.Err()
}

func (s *Store) UpsertProviderConfig(ctx context.Context, rec domain.ProviderConfigRecord) error {
	cfgJSON, err := encryptConfigJSON(rec.Config)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	provider := strings.ToLower(rec.Provider)
	if rec.IsDefault {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET is_default = FALSE WHERE provider <> $1`, s.tbl("provider_configs")), provider); err != nil {
			return err
		}
	}
	q := fmt.Sprintf(`INSERT INTO %s (provider, enabled, is_default, config, updated_at)
		VALUES ($1,$2,$3,$4,NOW())
		ON CONFLICT (provider) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			is_default = EXCLUDED.is_default,
			config = EXCLUDED.config,
			updated_at = NOW()`, s.tbl("provider_configs"))
	if _, err := tx.ExecContext(ctx, q, provider, rec.Enabled, rec.IsDefault, cfgJSON); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetProviderConfig(ctx context.Context, provider string) (*domain.ProviderConfigRecord, error) {
	q := fmt.Sprintf(`SELECT provider, enabled, is_default, config, updated_at FROM %s WHERE provider = $1`, s.tbl("provider_configs"))
	var rec domain.ProviderConfigRecord
	var cfgBytes []byte
	err := s.db.QueryRowContext(ctx, q, strings.ToLower(strings.TrimSpace(provider))).Scan(
		&rec.Provider, &rec.Enabled, &rec.IsDefault, &cfgBytes, &rec.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrProviderNotFound
		}
		return nil, err
	}
	cfg, err := decryptConfigJSON(cfgBytes)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", rec.Provider, err)
	}
	rec.Config = cfg
	return &rec, nil
}

func (s *Store) ListProviderConfigs(ctx context.Context) ([]domain.ProviderConfigRecord, error) {
	q := fmt.Sprintf(`SELECT provider, enabled, is_default, config, updated_at FROM %s ORDER BY provider ASC`, s.tbl("provider_configs"))
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ProviderConfigRecord
	for rows.Next() {
		var rec domain.ProviderConfigRecord
		var cfgBytes []byte
		if err := rows.Scan(&rec.Provider, &rec.Enabled, &rec.IsDefault, &cfgBytes, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		cfg, err := decryptConfigJSON(cfgBytes)
		if err != nil {
			return nil, fmt.Errorf("provider %s: %w", rec.Provider, err)
		}
		rec.Config = cfg
		out = append(out, rec)
	}
	return out, rows.Err()
}
