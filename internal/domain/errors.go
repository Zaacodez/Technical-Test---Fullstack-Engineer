package domain

import "errors"

var (
	ErrNotFound     = errors.New("resource not found")
	ErrConflict     = errors.New("resource conflict")
	ErrInvalidInput = errors.New("invalid input")
)

// ValidationError carries a client-safe validation reason while matching ErrInvalidInput.
type ValidationError struct {
	Message string
}

func (e ValidationError) Error() string { return e.Message }

func (e ValidationError) Unwrap() error { return ErrInvalidInput }

func NewValidationError(msg string) error {
	return ValidationError{Message: msg}
}
