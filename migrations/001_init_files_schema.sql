-- ============================================================================
-- File & Media Service — Supabase PostgreSQL Schema Migration
-- ============================================================================
-- Shares the same Supabase PostgreSQL instance as Auth App (`public`),
-- Payment Gateway (`payments`), and Notification Service (`notifications`),
-- isolated inside its own `files` schema.
-- ============================================================================

CREATE SCHEMA IF NOT EXISTS files;
REVOKE ALL ON SCHEMA files FROM PUBLIC;

-- ----------------------------------------------------------------------------
-- 1. Files Metadata, Ownership, Status Tracking & Soft Deletes
-- ----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS files.files (
    id                 TEXT PRIMARY KEY,
    tenant_id          TEXT NOT NULL DEFAULT 'default',
    owner_id           TEXT NOT NULL DEFAULT '',
    provider           TEXT NOT NULL CHECK (provider IN ('r2', 'supabase')),
    bucket             TEXT NOT NULL,
    object_key         TEXT NOT NULL,
    original_filename  TEXT NOT NULL,
    mime_type          TEXT NOT NULL,
    size_bytes         BIGINT NOT NULL CHECK (size_bytes > 0),
    actual_size_bytes  BIGINT NOT NULL DEFAULT 0,
    visibility         TEXT NOT NULL CHECK (visibility IN ('PUBLIC', 'PRIVATE')),
    status             TEXT NOT NULL CHECK (status IN ('PENDING', 'READY', 'EXPIRED', 'DELETED')),
    metadata           JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    confirmed_at       TIMESTAMPTZ,
    deleted_at         TIMESTAMPTZ,
    UNIQUE (provider, bucket, object_key)
);

-- Fast listing of active files by tenant/status
CREATE INDEX IF NOT EXISTS idx_files_active_created
    ON files.files (status, created_at DESC)
    WHERE deleted_at IS NULL;

-- Partial index for orphan cleanup sweep (PENDING older than 24h)
CREATE INDEX IF NOT EXISTS idx_files_pending_cleanup
    ON files.files (created_at ASC)
    WHERE status = 'PENDING' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_files_tenant_owner
    ON files.files (tenant_id, owner_id)
    WHERE deleted_at IS NULL;

-- ----------------------------------------------------------------------------
-- 2. Dynamic Storage Provider Credentials (Hot-reloaded via Admin Console)
-- ----------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS files.provider_configs (
    provider           TEXT PRIMARY KEY CHECK (provider IN ('r2', 'supabase')),
    enabled            BOOLEAN NOT NULL DEFAULT FALSE,
    is_default         BOOLEAN NOT NULL DEFAULT FALSE,
    config             JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ----------------------------------------------------------------------------
-- 3. Security: Enable Row Level Security on all tables
-- ----------------------------------------------------------------------------
ALTER TABLE files.files            ENABLE ROW LEVEL SECURITY;
ALTER TABLE files.provider_configs ENABLE ROW LEVEL SECURITY;
