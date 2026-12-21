package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const protocolVersion = "2024-11-05"

type Config struct {
	BaseURL      string
	APIKey       string
	APIKeys      []string
	GuidePath    string
	MCPGuidePath string
	SchemaPath   string
}

// Server implements MCP JSON-RPC 2.0 over Streamable HTTP (/mcp) and stdio (cmd/mcp).
type Server struct {
	cfg        Config
	httpClient *http.Client
}

func NewServer(cfg Config, httpClient *http.Client) *Server {
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://127.0.0.1:8082"
	}
	if cfg.GuidePath == "" {
		cfg.GuidePath = "AI_GUIDE.md"
	}
	if cfg.MCPGuidePath == "" {
		cfg.MCPGuidePath = "MCP_GUIDE.md"
	}
	if cfg.SchemaPath == "" {
		cfg.SchemaPath = "migrations/001_init_files_schema.sql"
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Server{cfg: cfg, httpClient: httpClient}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func NewInProcessClient(handler http.Handler) *http.Client {
	return &http.Client{Transport: inProcessRoundTripper{handler: handler}}
}

type inProcessRoundTripper struct{ handler http.Handler }

func (rt inProcessRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := &inMemResponseWriter{header: make(http.Header), code: http.StatusOK}
	r2 := req.Clone(req.Context())
	r2.RequestURI = req.URL.RequestURI()
	rt.handler.ServeHTTP(rec, r2)
	return &http.Response{
		StatusCode: rec.code,
		Status:     fmt.Sprintf("%d %s", rec.code, http.StatusText(rec.code)),
		Header:     rec.header,
		Body:       io.NopCloser(bytes.NewReader(rec.body.Bytes())),
		Request:    req,
	}, nil
}

type inMemResponseWriter struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (w *inMemResponseWriter) Header() http.Header         { return w.header }
func (w *inMemResponseWriter) WriteHeader(statusCode int)  { w.code = statusCode }
func (w *inMemResponseWriter) Write(b []byte) (int, error) { return w.body.Write(b) }

func (s *Server) validToken(provided string) bool {
	if provided == "" {
		return false
	}
	candidates := s.cfg.APIKeys
	if len(candidates) == 0 && s.cfg.APIKey != "" {
		candidates = []string{s.cfg.APIKey}
	}
	if len(candidates) == 0 {
		return true
	}
	pb := []byte(provided)
	for _, k := range candidates {
		if subtle.ConstantTimeCompare(pb, []byte(k)) == 1 {
			return true
		}
	}
	return false
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if token == "" {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	if !s.validToken(token) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
		return
	}
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":            "file-service-mcp",
			"protocolVersion": protocolVersion,
			"transport":       "streamable-http",
			"endpoint":        s.cfg.BaseURL + "/mcp",
		})
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()}})
		return
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	resp := s.HandleRequest(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(out)
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()}})
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		if err := enc.Encode(s.HandleRequest(ctx, req)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) HandleRequest(ctx context.Context, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}, "resources": map[string]any{}},
				"serverInfo":      map[string]any{"name": "file-service-mcp", "version": "1.0.0"},
			},
		}
	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": toolDefinitions()}}
	case "tools/call":
		return s.handleToolCall(ctx, req)
	case "resources/list":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"resources": resourceDefinitions()}}
	case "resources/read":
		return s.handleResourceRead(req)
	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name":        "check_health",
			"description": "Check File & Media Service health, DB status, default storage provider, and enabled backends (r2, supabase).",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "presign_upload",
			"description": "Create a PENDING file record and return a short-lived direct-to-storage presigned upload URL (Cloudflare R2 or Supabase Storage).",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"filename":   map[string]any{"type": "string"},
					"mime_type":  map[string]any{"type": "string"},
					"size_bytes": map[string]any{"type": "integer"},
					"visibility": map[string]any{"type": "string", "description": "PUBLIC | PRIVATE"},
					"tenant_id":  map[string]any{"type": "string"},
					"provider":   map[string]any{"type": "string", "description": "Optional override: r2 | supabase"},
				},
				"required": []string{"filename", "mime_type", "size_bytes", "visibility"},
			},
		},
		{
			"name":        "confirm_upload",
			"description": "Verify uploaded object via HeadObject and transition file status PENDING -> READY.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"file_id": map[string]any{"type": "string"}},
				"required":   []string{"file_id"},
			},
		},
		{
			"name":        "get_file_url",
			"description": "Return public CDN URL (PUBLIC) or short-lived signed download URL (PRIVATE) for a READY file.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"file_id": map[string]any{"type": "string"}},
				"required":   []string{"file_id"},
			},
		},
		{
			"name":        "delete_file",
			"description": "Delete object from its storage provider and soft-delete the database record.",
			"inputSchema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"file_id": map[string]any{"type": "string"}},
				"required":   []string{"file_id"},
			},
		},
		{
			"name":        "cleanup_pending_files",
			"description": "Run orphan cleanup for PENDING uploads older than 24 hours.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			"name":        "get_integration_guide",
			"description": "Return the complete AI_GUIDE.md integration specification.",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func resourceDefinitions() []map[string]any {
	return []map[string]any{
		{"uri": "file://guide/ai", "name": "File Service AI Guide", "mimeType": "text/markdown"},
		{"uri": "file://guide/mcp", "name": "File Service MCP Guide", "mimeType": "text/markdown"},
		{"uri": "file://schema/sql", "name": "Supabase PostgreSQL Schema (files)", "mimeType": "text/sql"},
	}
}

func (s *Server) handleResourceRead(req rpcRequest) rpcResponse {
	var params struct{ URI string `json:"uri"` }
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}}
	}
	var path, mime string
	switch params.URI {
	case "file://guide/ai":
		path, mime = s.cfg.GuidePath, "text/markdown"
	case "file://guide/mcp":
		path, mime = s.cfg.MCPGuidePath, "text/markdown"
	case "file://schema/sql":
		path, mime = s.cfg.SchemaPath, "text/sql"
	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown resource URI"}}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: err.Error()}}
	}
	return rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]any{"contents": []map[string]any{{"uri": params.URI, "mimeType": mime, "text": string(data)}}},
	}
}

func (s *Server) handleToolCall(ctx context.Context, req rpcRequest) rpcResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid tool call params"}}
	}

	var text string
	var isErr bool
	switch params.Name {
	case "check_health":
		text, isErr = s.callAPI(ctx, http.MethodGet, "/health", nil)
	case "presign_upload":
		var args map[string]any
		if err := json.Unmarshal(params.Arguments, &args); err != nil {
			text, isErr = err.Error(), true
		} else {
			text, isErr = s.callAPI(ctx, http.MethodPost, "/api/v1/files/presign-upload", args)
		}
	case "confirm_upload":
		var args struct{ FileID string `json:"file_id"` }
		if err := json.Unmarshal(params.Arguments, &args); err != nil || args.FileID == "" {
			text, isErr = "file_id is required", true
		} else {
			text, isErr = s.callAPI(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(args.FileID)+"/confirm", nil)
		}
	case "get_file_url":
		var args struct{ FileID string `json:"file_id"` }
		if err := json.Unmarshal(params.Arguments, &args); err != nil || args.FileID == "" {
			text, isErr = "file_id is required", true
		} else {
			text, isErr = s.callAPI(ctx, http.MethodGet, "/api/v1/files/"+url.PathEscape(args.FileID)+"/url", nil)
		}
	case "delete_file":
		var args struct{ FileID string `json:"file_id"` }
		if err := json.Unmarshal(params.Arguments, &args); err != nil || args.FileID == "" {
			text, isErr = "file_id is required", true
		} else {
			text, isErr = s.callAPI(ctx, http.MethodDelete, "/api/v1/files/"+url.PathEscape(args.FileID), nil)
		}
	case "cleanup_pending_files":
		text, isErr = s.callAPI(ctx, http.MethodPost, "/api/v1/internal/cleanup-pending", nil)
	case "get_integration_guide":
		data, err := os.ReadFile(s.cfg.GuidePath)
		if err != nil {
			text, isErr = err.Error(), true
		} else {
			text = string(data)
		}
	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown tool: " + params.Name}}
	}

	return rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr},
	}
}

func (s *Server) callAPI(ctx context.Context, method, path string, body any) (string, bool) {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err.Error(), true
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.BaseURL+path, bodyReader)
	if err != nil {
		return err.Error(), true
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	apiKey := s.cfg.APIKey
	if apiKey == "" && len(s.cfg.APIKeys) > 0 {
		apiKey = s.cfg.APIKeys[0]
	}
	if apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err.Error(), true
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	return string(respBytes), resp.StatusCode >= 400
}
