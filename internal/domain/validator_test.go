package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"file-service/internal/domain"
)

func TestValidator_MIMEAndMaxSize(t *testing.T) {
	v := domain.NewValidator([]string{"image/png", "application/pdf"}, 5*1024*1024)

	if err := v.ValidateUpload("image/png", 1024); err != nil {
		t.Fatalf("expected valid image/png, got %v", err)
	}
	if err := v.ValidateUpload("application/x-msdownload", 1024); !errors.Is(err, domain.ErrUnsupportedMIME) {
		t.Fatalf("expected ErrUnsupportedMIME, got %v", err)
	}
	if err := v.ValidateUpload("image/png", 10*1024*1024); !errors.Is(err, domain.ErrFileTooLarge) {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
}

func TestGenerateSafeObjectKey_PreventsPathTraversal(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	key := domain.GenerateSafeObjectKey("../../evil tenant!", `..\..\..\etc\passwd.PNG`, "image/png", now)

	if strings.Contains(key, "..") || strings.Contains(key, "\\") || strings.Contains(key, "passwd") {
		t.Fatalf("unsafe object key generated: %q", key)
	}
	if !strings.HasPrefix(key, "eviltenant/2026/12/") {
		t.Fatalf("unexpected key prefix: %q", key)
	}
	if !strings.HasSuffix(key, ".png") {
		t.Fatalf("expected sanitized .png extension: %q", key)
	}
}
