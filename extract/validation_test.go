// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"errors"
	"fmt"
	"testing"
)

// fakeTranslator is a minimal TranslatorProvider used to exercise this
// package's translator-injection paths (SetTranslator/GetTranslator/Translate/
// ValidationErrorf) without depending on the i18n locale-detection and embedded
// locale machinery, which has been consolidated out of this package. It returns
// real (non-key) translations for the keys the tests inspect.
type fakeTranslator struct {
	translations map[string]string
	locale       string
}

// newFakeTranslator builds a translator seeded with English strings matching
// the locale-file translations the original i18n-backed tests asserted on.
func newFakeTranslator(locale ...string) (*fakeTranslator, error) {
	loc := "en-US"
	if len(locale) > 0 && locale[0] != "" {
		loc = locale[0]
	}
	return &fakeTranslator{
		locale: loc,
		translations: map[string]string{
			ErrKeyEmptyCoefficients:     "coefficient array is empty",
			ErrKeyEmptyPassword:         "password cannot be empty",
			ErrKeyInvalidCoefficientVal: "coefficient value out of valid range",
			ErrKeyInvalidKParameter:     "k parameter %d must be between %d and %d",
			ErrKeyInvalidFileSize:       "file size %d is invalid (must be positive and <= %d)",
			ErrKeyFileSizeExceedsMax:    "file size %d exceeds maximum allowed size %d",
			ErrKeyInsufficientCoeffs:    "insufficient coefficients for extraction: need %d, got %d",
			ErrKeyIncompleteExtraction:  "extraction incomplete: only %d of %d bytes extracted",
			ErrKeyPermutationFailed:     "failed to generate coefficient permutation: %v",
			ErrKeySeedingFailed:         "failed to seed PRNG with password: %v",
		},
	}, nil
}

func (f *fakeTranslator) Translate(key string) string {
	if msg, ok := f.translations[key]; ok {
		return msg
	}
	return key
}

func (f *fakeTranslator) TranslateWithArgs(key string, args ...interface{}) string {
	if msg, ok := f.translations[key]; ok {
		return fmt.Sprintf(msg, args...)
	}
	return key
}

func (f *fakeTranslator) HasKey(key string) bool {
	_, ok := f.translations[key]
	return ok
}

func (f *fakeTranslator) SetLocale(locale string) { f.locale = locale }

func (f *fakeTranslator) GetLocale() string { return f.locale }

// ========================================
// ValidateCoefficients Tests
// ========================================

// TestValidateCoefficientsValid verifies valid coefficient slices pass validation.
func TestValidateCoefficientsValid(t *testing.T) {
	validCoeffs := []int16{-100, 0, 50, 100, -2048, 2047}
	if err := ValidateCoefficients(validCoeffs); err != nil {
		t.Errorf("ValidateCoefficients(valid): unexpected error: %v", err)
	}
}

// TestValidateCoefficientsEmpty verifies empty slices return error.
func TestValidateCoefficientsEmpty(t *testing.T) {
	if err := ValidateCoefficients(nil); err == nil {
		t.Error("ValidateCoefficients(nil): expected error, got nil")
	} else {
		var ve *ValidationError
		if errors.As(err, &ve) {
			if ve.Key != ErrKeyEmptyCoefficients {
				t.Errorf("ValidateCoefficients(nil): expected key %q, got %q",
					ErrKeyEmptyCoefficients, ve.Key)
			}
		} else {
			t.Errorf("ValidateCoefficients(nil): expected *ValidationError, got %T", err)
		}
	}

	if err := ValidateCoefficients([]int16{}); err == nil {
		t.Error("ValidateCoefficients(empty): expected error, got nil")
	}
}

// TestValidateCoefficientsOutOfRange verifies out-of-range values return error.
func TestValidateCoefficientsOutOfRange(t *testing.T) {
	// Out of range coefficient (below min)
	invalidLow := []int16{0, -2049, 100}
	if err := ValidateCoefficients(invalidLow); err == nil {
		t.Error("ValidateCoefficients(below min): expected error, got nil")
	} else {
		var ve *ValidationError
		if errors.As(err, &ve) {
			if ve.Key != ErrKeyInvalidCoefficientVal {
				t.Errorf("ValidateCoefficients(below min): expected key %q, got %q",
					ErrKeyInvalidCoefficientVal, ve.Key)
			}
		}
	}

	// Out of range coefficient (above max)
	invalidHigh := []int16{0, 2048, 100}
	if err := ValidateCoefficients(invalidHigh); err == nil {
		t.Error("ValidateCoefficients(above max): expected error, got nil")
	}
}

// TestValidateCoefficientsEdgeCases verifies edge case values.
func TestValidateCoefficientsEdgeCases(t *testing.T) {
	// Exactly at min and max should be valid
	edgeCases := []int16{CoefficientMin, CoefficientMax, 0}
	if err := ValidateCoefficients(edgeCases); err != nil {
		t.Errorf("ValidateCoefficients(edge cases): unexpected error: %v", err)
	}
}

// ========================================
// ValidatePassword Tests
// ========================================

// TestValidatePasswordValid verifies valid passwords pass validation.
func TestValidatePasswordValid(t *testing.T) {
	validPasswords := []string{
		"secret123",
		"a",
		"very long password with spaces",
		"\x00\x01\x02",
		"unicode: \u00e9\u00e0\u00fc",
	}

	for _, pwd := range validPasswords {
		if err := ValidatePassword(pwd); err != nil {
			t.Errorf("ValidatePassword(%q): unexpected error: %v", pwd, err)
		}
	}
}

// TestValidatePasswordEmpty verifies empty password returns error.
func TestValidatePasswordEmpty(t *testing.T) {
	if err := ValidatePassword(""); err == nil {
		t.Error("ValidatePassword(empty): expected error, got nil")
	} else {
		var ve *ValidationError
		if errors.As(err, &ve) {
			if ve.Key != ErrKeyEmptyPassword {
				t.Errorf("ValidatePassword(empty): expected key %q, got %q",
					ErrKeyEmptyPassword, ve.Key)
			}
		} else {
			t.Errorf("ValidatePassword(empty): expected *ValidationError, got %T", err)
		}
	}
}

// ========================================
// TranslatorProvider Tests
// ========================================

// TestSetAndGetTranslator verifies translator management.
func TestSetAndGetTranslatorValidation(t *testing.T) {
	// Clear any existing translator
	SetTranslator(nil)
	if got := GetTranslator(); got != nil {
		t.Error("GetTranslator should return nil when no translator is set")
	}

	// Create and set a translator
	translator, err := newFakeTranslator("en-US")
	if err != nil {
		t.Fatalf("newFakeTranslator failed: %v", err)
	}

	SetTranslator(translator)
	defer SetTranslator(nil)

	if got := GetTranslator(); got != translator {
		t.Error("GetTranslator should return the set translator")
	}
}

// TestTranslatorThreadSafetyValidation verifies concurrent access.
func TestTranslatorThreadSafetyValidation(t *testing.T) {
	done := make(chan bool, 10)

	translator, err := newFakeTranslator("en-US")
	if err != nil {
		t.Fatalf("newFakeTranslator failed: %v", err)
	}

	for i := 0; i < 5; i++ {
		go func() {
			SetTranslator(translator)
			done <- true
		}()
		go func() {
			_ = GetTranslator()
			done <- true
		}()
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	SetTranslator(nil)
}

// ========================================
// ValidationError Tests
// ========================================

// TestValidationErrorInterface verifies ValidationError implements error interface.
func TestValidationErrorInterface(t *testing.T) {
	ve := &ValidationError{
		Key:     ErrKeyEmptyPassword,
		Message: "test message",
	}

	var err error = ve
	if err.Error() != "test message" {
		t.Errorf("ValidationError.Error() = %q, want %q", err.Error(), "test message")
	}
}

// TestValidationErrorFields verifies ValidationError fields.
func TestValidationErrorFields(t *testing.T) {
	ve := &ValidationError{
		Key:     ErrKeyEmptyCoefficients,
		Message: "coefficients cannot be empty",
	}

	if ve.Key != ErrKeyEmptyCoefficients {
		t.Errorf("ValidationError.Key = %q, want %q", ve.Key, ErrKeyEmptyCoefficients)
	}
	if ve.Message != "coefficients cannot be empty" {
		t.Errorf("ValidationError.Message = %q, want %q", ve.Message, "coefficients cannot be empty")
	}
}

// ========================================
// Error Key Constants Tests
// ========================================

// TestErrorKeyConstants verifies all error keys are defined.
func TestErrorKeyConstants(t *testing.T) {
	keys := []string{
		ErrKeyEmptyCoefficients,
		ErrKeyEmptyPassword,
		ErrKeyInvalidCoefficientVal,
		ErrKeyInvalidKParameter,
		ErrKeyInvalidFileSize,
		ErrKeyInsufficientCoeffs,
		ErrKeyIncompleteExtraction,
		ErrKeyPermutationFailed,
	}

	for _, key := range keys {
		if key == "" {
			t.Errorf("Error key constant should not be empty")
		}
	}
}

// TestErrorKeyPrefix verifies error keys have consistent prefix.
func TestErrorKeyPrefix(t *testing.T) {
	keys := []string{
		ErrKeyEmptyCoefficients,
		ErrKeyEmptyPassword,
		ErrKeyInvalidCoefficientVal,
		ErrKeyInvalidKParameter,
		ErrKeyInvalidFileSize,
		ErrKeyInsufficientCoeffs,
		ErrKeyIncompleteExtraction,
		ErrKeyPermutationFailed,
	}

	prefix := "f5messageextract.error."
	for _, key := range keys {
		if len(key) < len(prefix) || key[:len(prefix)] != prefix {
			t.Errorf("Error key %q should have prefix %q", key, prefix)
		}
	}
}

// ========================================
// Translate Function Tests
// ========================================

// TestTranslateWithoutTranslatorValidation verifies fallback behavior.
func TestTranslateWithoutTranslatorValidation(t *testing.T) {
	SetTranslator(nil)

	result := Translate(ErrKeyEmptyCoefficients)
	if result == "" {
		t.Error("Translate should return non-empty string even without translator")
	}
	if result == ErrKeyEmptyCoefficients {
		t.Error("Translate should return default message, not the key itself")
	}
}

// TestTranslateWithTranslatorValidation verifies translation lookup.
func TestTranslateWithTranslatorValidation(t *testing.T) {
	translator, err := newFakeTranslator("en-US")
	if err != nil {
		t.Fatalf("newFakeTranslator failed: %v", err)
	}
	SetTranslator(translator)
	defer SetTranslator(nil)

	result := Translate(ErrKeyEmptyCoefficients)
	if result == "" {
		t.Error("Translate should return non-empty string")
	}
}

// ========================================
// Coefficient Range Constants Tests
// ========================================

// TestCoefficientRangeConstants verifies coefficient range matches f5core.
func TestCoefficientRangeConstants(t *testing.T) {
	tests := []struct {
		name     string
		got      int16
		expected int16
	}{
		{"CoefficientMin", CoefficientMin, -2048},
		{"CoefficientMax", CoefficientMax, 2047},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s should be %d, got %d", tt.name, tt.expected, tt.got)
			}
		})
	}
}

// ========================================
// Integration Tests
// ========================================

// TestValidateCoefficientsAndPassword verifies both validation functions work correctly.
func TestValidateCoefficientsAndPassword(t *testing.T) {
	t.Run("ValidateCoefficients", func(t *testing.T) {
		// Valid coefficients
		validCoeffs := []int16{-100, 0, 50, 100, -2048, 2047}
		if err := ValidateCoefficients(validCoeffs); err != nil {
			t.Errorf("ValidateCoefficients(valid): unexpected error: %v", err)
		}

		// Empty coefficients
		if err := ValidateCoefficients(nil); err == nil {
			t.Error("ValidateCoefficients(nil): expected error, got nil")
		} else {
			var ve *ValidationError
			if errors.As(err, &ve) {
				if ve.Key != ErrKeyEmptyCoefficients {
					t.Errorf("ValidateCoefficients(nil): expected key %q, got %q",
						ErrKeyEmptyCoefficients, ve.Key)
				}
			} else {
				t.Errorf("ValidateCoefficients(nil): expected *ValidationError, got %T", err)
			}
		}

		if err := ValidateCoefficients([]int16{}); err == nil {
			t.Error("ValidateCoefficients(empty): expected error, got nil")
		}

		// Out of range coefficient (below min)
		invalidLow := []int16{0, -2049, 100}
		if err := ValidateCoefficients(invalidLow); err == nil {
			t.Error("ValidateCoefficients(below min): expected error, got nil")
		} else {
			var ve *ValidationError
			if errors.As(err, &ve) {
				if ve.Key != ErrKeyInvalidCoefficientVal {
					t.Errorf("ValidateCoefficients(below min): expected key %q, got %q",
						ErrKeyInvalidCoefficientVal, ve.Key)
				}
			}
		}

		// Out of range coefficient (above max)
		invalidHigh := []int16{0, 2048, 100}
		if err := ValidateCoefficients(invalidHigh); err == nil {
			t.Error("ValidateCoefficients(above max): expected error, got nil")
		}
	})

	t.Run("ValidatePassword", func(t *testing.T) {
		// Valid password
		if err := ValidatePassword("secret123"); err != nil {
			t.Errorf("ValidatePassword(valid): unexpected error: %v", err)
		}

		// Empty password
		if err := ValidatePassword(""); err == nil {
			t.Error("ValidatePassword(empty): expected error, got nil")
		} else {
			var ve *ValidationError
			if errors.As(err, &ve) {
				if ve.Key != ErrKeyEmptyPassword {
					t.Errorf("ValidatePassword(empty): expected key %q, got %q",
						ErrKeyEmptyPassword, ve.Key)
				}
			} else {
				t.Errorf("ValidatePassword(empty): expected *ValidationError, got %T", err)
			}
		}
	})
}

// ========================================
// ValidationErrorf Tests
// ========================================

// TestValidationErrorfWithoutTranslator tests ValidationErrorf fallback behavior.
func TestValidationErrorfWithoutTranslator(t *testing.T) {
	SetTranslator(nil)

	t.Run("KnownKeyWithArgs", func(t *testing.T) {
		// ValidationErrorf uses a translation key, not a format string directly.
		// The format string with placeholders comes from the locale file.
		//goland:noinspection GoPlaceholderCountInFormatString
		err := ValidationErrorf(ErrKeyInsufficientCoeffs, 32, 10)
		if err == nil {
			t.Fatal("ValidationErrorf should return non-nil error")
		}
		if err.Key != ErrKeyInsufficientCoeffs {
			t.Errorf("Key should be %q, got %q", ErrKeyInsufficientCoeffs, err.Key)
		}
		if err.Message == "" {
			t.Error("Message should not be empty")
		}
		if err.Message == ErrKeyInsufficientCoeffs {
			t.Error("Message should be formatted, not the raw key")
		}
	})

	t.Run("UnknownKey", func(t *testing.T) {
		unknownKey := "f5messageextract.error.unknown_test_key"
		//goland:noinspection GoPlaceholderCountInFormatString
		err := ValidationErrorf(unknownKey, "arg1", "arg2")
		if err == nil {
			t.Fatal("ValidationErrorf should return non-nil error")
		}
		if err.Key != unknownKey {
			t.Errorf("Key should be %q, got %q", unknownKey, err.Key)
		}
		// For unknown keys, message should be the key itself
		if err.Message != unknownKey {
			t.Errorf("Message for unknown key should be the key, got %q", err.Message)
		}
	})
}

// TestValidationErrorfWithTranslator tests ValidationErrorf with translator.
func TestValidationErrorfWithTranslator(t *testing.T) {
	translator, err := newFakeTranslator("en-US")
	if err != nil {
		t.Fatalf("newFakeTranslator failed: %v", err)
	}
	SetTranslator(translator)
	defer SetTranslator(nil)

	t.Run("KnownKeyWithArgs", func(t *testing.T) {
		//goland:noinspection GoPlaceholderCountInFormatString
		verr := ValidationErrorf(ErrKeyInsufficientCoeffs, 32, 10)
		if verr == nil {
			t.Fatal("ValidationErrorf should return non-nil error")
		}
		if verr.Key != ErrKeyInsufficientCoeffs {
			t.Errorf("Key should be %q, got %q", ErrKeyInsufficientCoeffs, verr.Key)
		}
		if verr.Message == "" {
			t.Error("Message should not be empty")
		}
	})
}

// TestTranslateValidationErrorWithTranslator tests translator path in translateValidationError.
func TestTranslateValidationErrorWithTranslator(t *testing.T) {
	translator, err := newFakeTranslator("en-US")
	if err != nil {
		t.Fatalf("newFakeTranslator failed: %v", err)
	}
	SetTranslator(translator)
	defer SetTranslator(nil)

	// Call Translate which uses translateValidationError internally
	result := Translate(ErrKeyEmptyCoefficients)
	if result == "" {
		t.Error("Translate should return non-empty string")
	}
	if result == ErrKeyEmptyCoefficients {
		t.Error("Translate should return translated message, not the key")
	}
}

// TestTranslateValidationErrorUnknownKey tests fallback for unknown key.
func TestTranslateValidationErrorUnknownKey(t *testing.T) {
	SetTranslator(nil)

	unknownKey := "f5messageextract.error.completely_unknown"
	result := Translate(unknownKey)
	// For unknown keys without default message, should return the key
	if result != unknownKey {
		t.Errorf("Translate unknown key should return key, got %q", result)
	}
}

// TestTranslateValidationErrorWithTranslatorReturnsTranslation tests the path
// where the translator returns a valid translation (not the key).
func TestTranslateValidationErrorWithTranslatorReturnsTranslation(t *testing.T) {
	translator, err := newFakeTranslator("en-US")
	if err != nil {
		t.Fatalf("newFakeTranslator failed: %v", err)
	}
	SetTranslator(translator)
	defer SetTranslator(nil)

	// Use a key that exists in the locale file (extract.error.empty_coefficients)
	// The translateValidationError function passes the key directly to the translator
	testKey := "f5messageextract.error.empty_coefficients"
	result := Translate(testKey)

	// The translator should return a real translation, not the key
	if result == testKey {
		t.Error("Translate should return translated message, not the key itself")
	}
	if result == "" {
		t.Error("Translate should return non-empty translation")
	}
	// Verify it's the expected translation
	if result != "coefficient array is empty" {
		t.Errorf("Expected 'coefficient array is empty', got %q", result)
	}
}
