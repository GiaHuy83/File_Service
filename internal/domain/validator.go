package domain

import (
	"crypto/rand"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

var (
	safeTenantRe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
	safeExtRe    = regexp.MustCompile(`^[a-z0-9]{1,10}$`)
)

// Validator enforces strict MIME allowlists, size limits, and safe UUID object key generation.
type Validator struct {
	allowedMIMEs map[string]bool
	maxSizeBytes int64
}

func NewValidator(allowedMIMEs []string, maxSizeBytes int64) *Validator {
	m := make(map[string]bool, len(allowedMIMEs))
	for _, mt := range allowedMIMEs {
		norm := normalizeMIME(mt)
		if norm != "" {
			m[norm] = true
		}
	}
	if maxSizeBytes <= 0 {
		maxSizeBytes = 25 * 1024 * 1024
	}
	return &Validator{allowedMIMEs: m, maxSizeBytes: maxSizeBytes}
}

func (v *Validator) ValidateUpload(mimeType string, sizeBytes int64) error {
	norm := normalizeMIME(mimeType)
	if norm == "" || !v.allowedMIMEs[norm] {
		return fmt.Errorf("%w: %q is not allowed", ErrUnsupportedMIME, mimeType)
	}
	if sizeBytes <= 0 {
		return fmt.Errorf("%w: size_bytes must be greater than zero", ErrInvalidInput)
	}
	if sizeBytes > v.maxSizeBytes {
		return fmt.Errorf("%w: %d bytes exceeds limit of %d bytes", ErrFileTooLarge, sizeBytes, v.maxSizeBytes)
	}
	return nil
}

// GenerateSafeObjectKey creates a path-traversal-proof key: `{tenant}/{yyyy}/{mm}/{uuid}.{ext}`.
// Never trusts client-supplied directories or filenames.
func GenerateSafeObjectKey(tenantID, originalFilename, mimeType string, now time.Time) string {
	tenant := sanitizeTenant(tenantID)
	ext := sanitizeExtension(originalFilename, mimeType)
	uuid := newUUIDv4()
	if ext != "" {
		return fmt.Sprintf("%s/%04d/%02d/%s.%s", tenant, now.UTC().Year(), int(now.UTC().Month()), uuid, ext)
	}
	return fmt.Sprintf("%s/%04d/%02d/%s", tenant, now.UTC().Year(), int(now.UTC().Month()), uuid)
}

func sanitizeTenant(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = safeTenantRe.ReplaceAllString(s, "")
	if s == "" {
		return "default"
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}

func sanitizeExtension(filename, mimeType string) string {
	// Strip any directory components (both Unix / and Windows \)
	base := strings.ReplaceAll(filename, "\\", "/")
	base = path.Base(base)
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(base)), ".")
	if safeExtRe.MatchString(ext) {
		return ext
	}
	// Fallback from MIME type
	switch normalizeMIME(mimeType) {
	case "image/jpeg":
		return "jpg"
	case "image/png":
		return "png"
	case "image/webp":
		return "webp"
	case "image/gif":
		return "gif"
	case "application/pdf":
		return "pdf"
	case "video/mp4":
		return "mp4"
	case "text/plain":
		return "txt"
	default:
		return "bin"
	}
}

func normalizeMIME(mt string) string {
	mt = strings.ToLower(strings.TrimSpace(mt))
	if idx := strings.Index(mt, ";"); idx != -1 {
		mt = strings.TrimSpace(mt[:idx])
	}
	return mt
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
