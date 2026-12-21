# File & Media Service — AI Agent Integration Guide

Standalone, stateless **File & Media Service** in Go 1.22 using the **Presigned URL (Direct-to-Storage)** upload pattern (< 512MB RAM). Shares Supabase PostgreSQL with `Auth App` (`public`), `Payment Gateway` (`payments`), and `Notification Service` (`notifications`), isolated in its own `files` schema.

## 1. Storage Backends (Coexisting & Switchable)
- `r2` — **Cloudflare R2** (AWS SigV4 S3-compatible, region `auto`, custom CDN domain support)
- `supabase` — **Supabase Storage** (Native REST API with Service Role Key)

Every file persists its `provider` column in `files.files`, so old files on Supabase and new files on R2 coexist seamlessly during migration.

## 2. Direct Upload Flow (Auth: `X-API-Key`)
1. `POST /api/v1/files/presign-upload`
   ```json
   {
     "filename": "avatar.png",
     "mime_type": "image/png",
     "size_bytes": 102400,
     "visibility": "PUBLIC",
     "tenant_id": "app1"
   }
   ```
   Returns `{ file_id, provider, bucket, object_key, upload_url, method, headers, expires_at }`.
2. Client uploads bytes directly to `upload_url` via `PUT` (never passes through Go server RAM).
3. `POST /api/v1/files/{id}/confirm` — Server calls `HeadObject` on storage to verify existence + size/MIME, then marks `READY`.
4. `GET /api/v1/files/{id}/url` — Returns public CDN URL (`PUBLIC`) or short-lived signed download URL (`PRIVATE`).
5. `DELETE /api/v1/files/{id}` — Deletes object on storage and soft-deletes DB row.
6. `POST /api/v1/internal/cleanup-pending` — Cron endpoint to expire `PENDING` uploads older than 24h and delete stray objects.
