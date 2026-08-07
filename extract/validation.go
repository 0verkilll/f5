// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package extract provides F5 steganographic extraction functionality.
// This file contains input validation functions, error key management, and
// translator provider interface with i18n support.

package extract

import (
	"fmt"
	"sync/atomic"

	"github.com/0verkilll/f5/internal/valid"
)

// Error keys for i18n translation.
// These keys correspond to entries in locales/*.json.
// #nosec G101 -- These are translation keys, not hardcoded credentials
const (
	ErrKeyEmptyCoefficients     = "f5messageextract.error.empty_coefficients" //nolint:gosec // G101: translation key, not credential
	ErrKeyEmptyPassword         = "f5messageextract.error.empty_password"     //nolint:gosec // G101: translation key, not credential
	ErrKeyInvalidCoefficientVal = "f5messageextract.error.invalid_coefficient_range"
	ErrKeyInvalidKParameter     = "f5messageextract.error.invalid_k_parameter"
	ErrKeyInvalidFileSize       = "f5messageextract.error.invalid_file_size"
	ErrKeyFileSizeExceedsMax    = "f5messageextract.error.file_size_exceeds_max"
	ErrKeyInsufficientCoeffs    = "f5messageextract.error.insufficient_coefficients"
	ErrKeyIncompleteExtraction  = "f5messageextract.error.incomplete_extraction"
	ErrKeyPermutationFailed     = "f5messageextract.error.permutation_failed"
	ErrKeySeedingFailed         = "f5messageextract.error.seeding_failed" //nolint:gosec // G101: translation key, not credential
)

// Coefficient range constants re-exported from the shared valid package (which
// in turn re-exports f5core) for validation.
const (
	// CoefficientMin is the minimum valid JPEG quantized DCT coefficient value.
	// See f5core.CoefficientMin for documentation.
	CoefficientMin = valid.CoefficientMin

	// CoefficientMax is the maximum valid JPEG quantized DCT coefficient value.
	// See f5core.CoefficientMax for documentation.
	CoefficientMax = valid.CoefficientMax
)

// TranslatorProvider allows optional translation support.
// This interface matches github.com/0verkilll/i18n.TranslatorProvider
// but is defined here to avoid a hard dependency on the i18n package.
//
// Packages using this pattern allow application developers to optionally
// provide translations without forcing the i18n package on all users.
//
// Example usage:
//
//	import "github.com/0verkilll/i18n"
//
//	translator, _ := i18n.New(
//	    i18n.WithFileSystemLoader("locales"),
//	    i18n.WithDefaultLocale("en-US"),
//	)
//	extract.SetTranslator(translator)
//
// Now all extract error messages will be translated according to the
// current locale setting in the translator.
type TranslatorProvider interface {
	// Translate looks up a translation key in the current locale.
	// If the key is not found, it tries the fallback chain.
	// Returns the key itself if not found in any locale.
	Translate(key string) string

	// TranslateWithArgs looks up a translation key and formats it with arguments.
	// Uses fmt.Sprintf formatting. If the key is not found, returns the key itself.
	TranslateWithArgs(key string, args ...interface{}) string

	// HasKey checks if a translation key exists in the current locale or fallback chain.
	HasKey(key string) bool

	// SetLocale changes the current locale for translation lookups.
	SetLocale(locale string)

	// GetLocale returns the current locale being used for translations.
	GetLocale() string
}

// translatorBox wraps TranslatorProvider so atomic.Value sees a consistent
// concrete type regardless of which implementation is stored. Standard Go
// idiom for atomic swap of an interface value.
type translatorBox struct{ t TranslatorProvider }

// globalTranslator holds the optional translator instance inside a
// translatorBox. If unset (or stored with a nil TranslatorProvider), all
// translation functions return their English defaults.
//
// The value is swapped atomically by SetTranslator and read lock-free by
// GetTranslator.
var globalTranslator atomic.Value // holds translatorBox

// loadTranslator returns the currently stored TranslatorProvider, or nil if none.
func loadTranslator() TranslatorProvider {
	if v := globalTranslator.Load(); v != nil {
		if b, ok := v.(translatorBox); ok {
			return b.t
		}
	}
	return nil
}

// SetTranslator sets the global translator for this package.
// This allows the application to provide translations for error messages
// and other user-facing strings.
//
// Pass nil to disable translations and use English defaults.
//
// This function is thread-safe and can be called from multiple goroutines.
//
// Example:
//
//	translator, _ := i18n.New(
//	    i18n.WithFileSystemLoader("locales"),
//	    i18n.WithDefaultLocale("en-US"),
//	)
//	extract.SetTranslator(translator)
func SetTranslator(translator TranslatorProvider) {
	globalTranslator.Store(translatorBox{t: translator})
}

// GetTranslator returns the currently configured translator, or nil if none is set.
//
// This function is thread-safe and can be called from multiple goroutines.
func GetTranslator() TranslatorProvider {
	return loadTranslator()
}

// Default English error messages for fallback when no translator is set.
var defaultMessages = map[string]string{
	ErrKeyEmptyCoefficients:     "coefficient slice cannot be empty",
	ErrKeyEmptyPassword:         "password cannot be empty",
	ErrKeyInvalidCoefficientVal: "coefficient value out of valid range (-2048 to 2047)",
	ErrKeyInvalidKParameter:     "k parameter %d must be between %d and %d",
	ErrKeyInvalidFileSize:       "file size %d is invalid (must be positive and <= %d)",
	ErrKeyFileSizeExceedsMax:    "file size %d exceeds maximum allowed size %d",
	ErrKeyInsufficientCoeffs:    "insufficient coefficients for extraction: need %d, got %d",
	ErrKeyIncompleteExtraction:  "extraction incomplete: only %d of %d bytes extracted",
	ErrKeyPermutationFailed:     "failed to generate coefficient permutation: %v",
	ErrKeySeedingFailed:         "failed to seed PRNG with password: %v",
}

// Translate returns a translated message for the given key.
// If no translator is set or the key is not found, returns the default English message.
// This is the public translation helper function for i18n support.
func Translate(key string) string {
	return translateValidationError(key)
}

// translateValidationError returns a translated error message for the given key.
// If no translator is set or the key is not found, returns the default English message.
func translateValidationError(key string) string {
	t := GetTranslator()

	if t != nil {
		translated := t.Translate(key)
		// If translation returns the key itself, the key wasn't found
		if translated != key {
			return translated
		}
	}

	// Fallback to default English message
	if msg, ok := defaultMessages[key]; ok {
		return msg
	}

	// Last resort: return the key itself
	return key
}

// ValidationError represents an input validation error with i18n support.
type ValidationError struct {
	// Wrapped is the underlying sentinel error for errors.Is() support
	Wrapped error
	// Key is the i18n key for the error message
	Key string
	// Message is the translated or fallback error message
	Message string
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	return e.Message
}

// Unwrap returns the underlying sentinel error for errors.Is() support.
func (e *ValidationError) Unwrap() error {
	return e.Wrapped
}

// newValidationError creates a new ValidationError with translated message.
func newValidationError(key string) *ValidationError {
	return &ValidationError{
		Key:     key,
		Message: translateValidationError(key),
	}
}

// ValidateCoefficients validates that the coefficient slice is valid for extraction.
// It checks that:
//   - The slice is not empty
//   - All coefficient values are within the valid JPEG DCT range [-2048, 2047]
//
// The validation rule itself is delegated to the shared valid package; this
// function maps the shared [valid.Reason] back onto this package's i18n keys
// and ValidationError model.
//
// Returns nil if validation passes, or a ValidationError if it fails.
func ValidateCoefficients(coefficients []int16) error {
	switch valid.FirstInvalidReason(coefficients) {
	case valid.EmptyCoefficients:
		return newValidationError(ErrKeyEmptyCoefficients)
	case valid.CoefficientOutOfRange:
		return newValidationError(ErrKeyInvalidCoefficientVal)
	case valid.OK:
		return nil
	default:
		return nil
	}
}

// ValidatePassword validates that the password is valid for extraction.
// It checks that the password is not an empty string.
//
// The rule is delegated to the shared valid package; presentation as a
// ValidationError stays in this package.
//
// Returns nil if validation passes, or a ValidationError if it fails.
func ValidatePassword(password string) error {
	if !valid.PasswordValid(password) {
		return newValidationError(ErrKeyEmptyPassword)
	}
	return nil
}

// ValidationErrorf creates a validation error with a formatted message.
// This is useful for validation errors that need dynamic content.
// The key should be an i18n key, and args are passed to fmt.Sprintf
// after translation if the translator supports TranslateWithArgs.
func ValidationErrorf(key string, args ...interface{}) *ValidationError {
	t := GetTranslator()

	var message string
	if t != nil {
		translated := t.TranslateWithArgs(key, args...)
		if translated != key {
			message = translated
		}
	}

	if message == "" {
		// Fallback: use default message with formatting
		if msg, ok := defaultMessages[key]; ok {
			message = fmt.Sprintf(msg, args...)
		} else {
			message = key
		}
	}

	return &ValidationError{
		Key:     key,
		Message: message,
	}
}

// NewValidationErrorWithSentinel creates a validation error that wraps a sentinel error.
// This allows both i18n translation and errors.Is() checking.
//
// Example:
//
//	err := NewValidationErrorWithSentinel(ErrKeyInvalidKParameter, ErrInvalidKParameter, k)
//	// errors.Is(err, ErrInvalidKParameter) returns true
//	// err.Error() returns translated message
func NewValidationErrorWithSentinel(key string, sentinel error, args ...interface{}) *ValidationError {
	ve := ValidationErrorf(key, args...)
	ve.Wrapped = sentinel
	return ve
}
