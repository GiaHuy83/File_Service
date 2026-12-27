package httpserver

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"file-service/internal/domain"
	"file-service/internal/service"
)

const maxBodyBytes = 1 << 20 // 1 MiB (metadata JSON only; files go directly to R2/Supabase!)

// Server exposes the unified File & Media REST API over Go 1.22 net/http.
type Server struct {
	svc     *service.FileService
	apiKeys []string
	logger  *slog.Logger
	mux     *http.ServeMux
}

func New(svc *service.FileService, apiKeys []string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		svc:     svc,
		apiKeys: apiKeys,
		logger:  logger,
		mux:     http.NewServeMux(),
	}

	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.Handle("POST /api/v1/files/presign-upload", s.requireAPIKey(http.HandlerFunc(s.handlePresignUpload)))
	s.mux.Handle("POST /api/v1/files/{id}/confirm", s.requireAPIKey(http.HandlerFunc(s.handleConfirmUpload)))
	s.mux.Handle("GET /api/v1/files/{id}/url", s.requireAPIKey(http.HandlerFunc(s.handleGetFileURL)))
	s.mux.Handle("DELETE /api/v1/files/{id}", s.requireAPIKey(http.HandlerFunc(s.handleDeleteFile)))
	s.mux.Handle("POST /api/v1/internal/cleanup-pending", s.requireAPIKey(http.HandlerFunc(s.handleCleanupPending)))

	return s
}

func (s *Server) MountMCP(handler http.Handler) {
	if handler != nil {
		s.mux.Handle("/mcp", handler)
	}
}

func (s *Server) MountConsole(handler http.Handler) {
	if handler != nil {
		s.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/console", http.StatusFound)
		})
		s.mux.Handle("/console", handler)
		s.mux.Handle("/console/", handler)
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) requireAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if provided == "" || !s.validAPIKey(provided) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid X-API-Key")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) validAPIKey(provided string) bool {
	pb := []byte(provided)
	for _, k := range s.apiKeys {
		if subtle.ConstantTimeCompare(pb, []byte(k)) == 1 {
			return true
		}
	}
	return false
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.HealthCheck(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "unhealthy",
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "ok",
		"default_provider": s.svc.DefaultProvider(),
		"providers":        s.svc.ActiveProviders(),
	})
}

func (s *Server) handlePresignUpload(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "failed to read request body")
		return
	}
	var req domain.PresignUploadRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "malformed JSON payload")
		return
	}
	resp, err := s.svc.PresignUpload(r.Context(), req)
	if err != nil {
		s.mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleConfirmUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.svc.ConfirmUpload(r.Context(), id)
	if err != nil {
		s.mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleGetFileURL(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	resp, err := s.svc.GetFileURL(r.Context(), id)
	if err != nil {
		s.mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.svc.DeleteFile(r.Context(), id); err != nil {
		s.mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "file_id": id})
}

func (s *Server) handleCleanupPending(w http.ResponseWriter, r *http.Request) {
	hours := 24
	if raw := strings.TrimSpace(r.URL.Query().Get("older_than_hours")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			if parsed > 87600 {
				parsed = 87600
			}
			hours = parsed
		}
	}
	res, err := s.svc.CleanupPending(r.Context(), time.Duration(hours)*time.Hour)
	if err != nil {
		s.mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) mapDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidInput), errors.Is(err, domain.ErrUnsupportedMIME), errors.Is(err, domain.ErrFileTooLarge), errors.Is(err, domain.ErrMetadataMismatch):
		writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, "unauthorized", err.Error())
	case errors.Is(err, domain.ErrFileNotFound), errors.Is(err, domain.ErrObjectNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrProviderNotFound):
		writeError(w, http.StatusBadRequest, "provider_not_found", err.Error())
	case errors.Is(err, domain.ErrInvalidFileState):
		writeError(w, http.StatusConflict, "invalid_file_state", err.Error())
	case errors.Is(err, domain.ErrStorageFailure):
		writeError(w, http.StatusBadGateway, "storage_error", err.Error())
	default:
		s.logger.Error("unhandled server error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}
