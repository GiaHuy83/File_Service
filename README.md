# File & Media Service

Standalone, stateless **File & Media Service** in **Go 1.22**, prioritizing **Presigned URL (Direct-to-Storage)** uploads (< 512MB RAM). Shares Supabase PostgreSQL in an isolated **`files`** schema.

## Storage Backends
- **Cloudflare R2** (`r2`): Pure Go AWS SigV4 S3-compatible signer (`region=auto`, custom endpoint, CDN public URLs).
- **Supabase Storage** (`supabase`): Native Supabase Storage REST API with Service Role Key.

## Features
- Unified REST API: `presign-upload`, `confirm` (`HeadObject` verification), `url` (Public CDN / Private Signed URL), `DELETE` (storage + soft delete), `cleanup-pending` (orphan cleanup > 24h), `GET /health`.
- Embedded Admin Console (`/console`) with Direct Upload test, Storage Key hot-reload (`r2` & `supabase`), and Default Provider switching without restarting Render.
- Built-in MCP Server (`/mcp` Streamable HTTP + `cmd/mcp` Stdio).

## Run Locally & Test
```bash
cp .env.example .env
go test -v ./...
go run ./cmd/server
```
