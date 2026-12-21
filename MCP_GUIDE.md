# File & Media Service — MCP Server Guide

Connect any AI Agent via Streamable HTTP (`/mcp`) using `mcp.example.json`:

```json
{
  "mcpServers": {
    "file-service": {
      "url": "http://localhost:8082/mcp",
      "headers": {
        "X-API-Key": "file-dev-key-change-me"
      }
    }
  }
}
```

## Available MCP Tools
- `check_health` — DB status, default storage provider & enabled backends
- `presign_upload` — Generate direct-to-storage presigned upload URL
- `confirm_upload` — Verify upload via `HeadObject` and mark `READY`
- `get_file_url` — Get public CDN URL or signed private download URL
- `delete_file` — Delete from storage and soft-delete metadata
- `cleanup_pending_files` — Clean up orphan `PENDING` uploads > 24h
- `get_integration_guide` — Read `AI_GUIDE.md`
