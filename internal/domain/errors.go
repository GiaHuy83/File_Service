package domain

import "errors"

var (
	ErrInvalidInput      = errors.New("invalid input")
	ErrUnauthorized      = errors.New("unauthorized")
	ErrFileNotFound      = errors.New("file not found")
	ErrObjectNotFound    = errors.New("object not found on storage provider")
	ErrProviderNotFound  = errors.New("storage provider not found or not enabled")
	ErrUnsupportedMIME   = errors.New("unsupported MIME type")
	ErrFileTooLarge      = errors.New("file size exceeds maximum allowed limit")
	ErrInvalidFileState  = errors.New("invalid file status for this operation")
	ErrMetadataMismatch  = errors.New("uploaded object metadata does not match declared size or MIME type")
	ErrStorageFailure    = errors.New("upstream storage provider error")
)
