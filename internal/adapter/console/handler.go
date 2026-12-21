package console

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"file-service/internal/domain"
	"file-service/internal/service"
)

// Handler serves the embedded File & Media Admin Console (/console) and its protected API.
type Handler struct {
	svc      *service.FileService
	apiKeys  []string
	appURL   string
	dbSchema string
	mux      *http.ServeMux
}

func NewHandler(svc *service.FileService, apiKeys []string, appURL, dbSchema string) *Handler {
	h := &Handler{
		svc:      svc,
		apiKeys:  apiKeys,
		appURL:   strings.TrimRight(appURL, "/"),
		dbSchema: dbSchema,
		mux:      http.NewServeMux(),
	}

	h.mux.HandleFunc("GET /console", h.handleUI)
	h.mux.HandleFunc("GET /console/", h.handleUI)
	h.mux.Handle("GET /console/api/overview", h.requireAuth(http.HandlerFunc(h.handleOverview)))
	h.mux.Handle("GET /console/api/files", h.requireAuth(http.HandlerFunc(h.handleListFiles)))
	h.mux.Handle("GET /console/api/providers", h.requireAuth(http.HandlerFunc(h.handleListProviders)))
	h.mux.Handle("PUT /console/api/providers/{provider}", h.requireAuth(http.HandlerFunc(h.handleSaveProvider)))

	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if token == "" {
			auth := r.Header.Get("Authorization")
			if strings.HasPrefix(auth, "Bearer ") {
				token = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
			}
		}
		if token == "" || !h.validKey(token) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized: invalid API key"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) validKey(provided string) bool {
	pb := []byte(provided)
	for _, k := range h.apiKeys {
		if subtle.ConstantTimeCompare(pb, []byte(k)) == 1 {
			return true
		}
	}
	return false
}

func (h *Handler) handleUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(consoleHTML))
}

func (h *Handler) handleOverview(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.GetStats(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"app_url":          h.appURL,
		"db_schema":        h.dbSchema,
		"default_provider": h.svc.DefaultProvider(),
		"active_providers": h.svc.ActiveProviders(),
		"stats":            stats,
	})
}

func (h *Handler) handleListFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	items, total, err := h.svc.ListFiles(r.Context(), domain.ListFilesFilter{
		Status:     domain.FileStatus(strings.ToUpper(strings.TrimSpace(q.Get("status")))),
		Provider:   strings.TrimSpace(q.Get("provider")),
		Visibility: domain.Visibility(strings.ToUpper(strings.TrimSpace(q.Get("visibility")))),
		Search:     strings.TrimSpace(q.Get("search")),
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if items == nil {
		items = []*domain.FileRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) handleListProviders(w http.ResponseWriter, r *http.Request) {
	configs, err := h.svc.ListProviderConfigs(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"default_provider": h.svc.DefaultProvider(),
		"providers":        configs,
	})
}

func (h *Handler) handleSaveProvider(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("provider")
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read body"})
		return
	}
	var req struct {
		Enabled   bool              `json:"enabled"`
		IsDefault bool              `json:"is_default"`
		Config    map[string]string `json:"config"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON payload"})
		return
	}
	if err := h.svc.SaveProviderConfig(r.Context(), name, req.Enabled, req.IsDefault, req.Config); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"saved":            true,
		"provider":         strings.ToLower(name),
		"enabled":          req.Enabled,
		"default_provider": h.svc.DefaultProvider(),
		"active_providers": h.svc.ActiveProviders(),
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
