// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"testing"
)

// =============================================================================
// i18n Tests -- moved from errors_test.go
// =============================================================================

// TestI18nTranslationFallbackToEnglish tests i18n translation fallback to English.
func TestI18nTranslationFallbackToEnglish(t *testing.T) {
	// Test with no translator set (should fall back to default English message)
	SetTranslator(nil)

	// Create an error with i18n key
	err := &Error{
		Code:    ErrEmptyHistogram,
		Message: "histogram is empty",
		I18nKey: "error.empty_histogram",
	}

	// Without translator, Error() should return the default English message
	if err.Error() != "histogram is empty" {
		t.Errorf("expected default message %q, got %q", "histogram is empty", err.Error())
	}

	// Test translate helper directly
	result := translate("error.empty_histogram", "default empty histogram message")
	if result != "default empty histogram message" {
		t.Errorf("expected fallback to default, got %q", result)
	}

	// Test translateWithArgs helper directly
	resultArgs := translateWithArgs("error.invalid_quality", "quality %d is invalid", 150)
	if resultArgs != "quality 150 is invalid" {
		t.Errorf("expected formatted fallback, got %q", resultArgs)
	}
}

// TestSetTranslatorGetTranslatorThreadSafety tests SetTranslator/GetTranslator thread safety.
func TestSetTranslatorGetTranslatorThreadSafety(t *testing.T) {
	// Create a mock translator
	mockTranslator := &i18nMockTranslatorProvider{
		translations: map[string]string{
			"steganalysis.error.empty_histogram": "Mock: histogram is empty",
		},
	}

	// Reset translator state
	SetTranslator(nil)

	// Test initial state
	if GetTranslator() != nil {
		t.Error("expected nil translator initially")
	}

	// Run concurrent SetTranslator/GetTranslator operations
	done := make(chan bool, 100)

	// Start writers
	for i := 0; i < 50; i++ {
		go func(idx int) {
			if idx%2 == 0 {
				SetTranslator(mockTranslator)
			} else {
				SetTranslator(nil)
			}
			done <- true
		}(i)
	}

	// Start readers
	for i := 0; i < 50; i++ {
		go func() {
			_ = GetTranslator()
			done <- true
		}()
	}

	// Wait for all goroutines
	for i := 0; i < 100; i++ {
		<-done
	}

	// Clean up
	SetTranslator(nil)

	// If we get here without deadlock or panic, the test passes
	t.Log("concurrent SetTranslator/GetTranslator operations completed without race conditions")
}

// TestGetSupportedLocalesReturnsValidList tests GetSupportedLocales returns valid list.
func TestGetSupportedLocalesReturnsValidList(t *testing.T) {
	locales := GetSupportedLocales()

	// Must return at least one locale
	if len(locales) == 0 {
		t.Error("GetSupportedLocales should return at least one locale")
	}

	// Must include en-US as the primary/fallback locale
	hasEnUS := false
	for _, locale := range locales {
		if locale == "en-US" {
			hasEnUS = true
			break
		}
	}

	if !hasEnUS {
		t.Error("GetSupportedLocales should include 'en-US'")
	}

	// Locales should be sorted
	for i := 1; i < len(locales); i++ {
		if locales[i] < locales[i-1] {
			t.Errorf("locales should be sorted, but %q comes after %q", locales[i], locales[i-1])
		}
	}

	// Each locale should be non-empty
	for _, locale := range locales {
		if locale == "" {
			t.Error("GetSupportedLocales should not return empty locale strings")
		}
	}
}

// =============================================================================
// Fuzz Tests for i18n
// =============================================================================

// FuzzNewTranslator tests NewTranslator() with arbitrary locale strings.
//
// This fuzz test ensures that:
//   - The function never panics for any locale string
//   - Invalid or malformed locale strings return errors gracefully
//   - Unicode, empty, and extremely long strings are handled safely
//
// Run with: go test -fuzz=FuzzNewTranslator -fuzztime=30s
func FuzzNewTranslator(f *testing.F) {
	// Seed corpus: valid locales, invalid locales, edge cases
	seeds := []string{
		"",
		"en",
		"fr",
		"de",
		"en-US",
		"fr-FR",
		"zh-CN",
		"ja-JP",
		"xx",
		"invalid-locale",
		"not_a_locale",
		"\x00",
		"\xff\xfe",
		"en\x00US",
		string(make([]byte, 1000)),
		"a",
		"en-US-POSIX",
	}

	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, locale string) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("NewTranslator panicked with locale %q (len=%d): %v",
					locale, len(locale), r)
			}
		}()

		translator, err := NewTranslator(locale)

		// Either error or valid translator is acceptable
		if err != nil {
			// Error is expected for invalid locales
			return
		}

		if translator == nil {
			t.Fatal("NewTranslator returned nil translator with nil error")
		}

		// If translator was created, verify basic operations don't panic
		_ = translator.GetLocale()
		_ = translator.Translate("steganalysis.error.empty_histogram")
		_ = translator.HasKey("steganalysis.error.empty_histogram")
	})
}

// =============================================================================
// Mock Implementations for i18n Tests
// =============================================================================

// i18nMockTranslatorProvider is a test double for TranslatorProvider.
// Renamed from mockTranslatorProvider to avoid collision with errors_test.go.
type i18nMockTranslatorProvider struct {
	translations map[string]string
	locale       string
}

func (m *i18nMockTranslatorProvider) Translate(key string) string {
	if val, ok := m.translations[key]; ok {
		return val
	}
	return key
}

func (m *i18nMockTranslatorProvider) TranslateWithArgs(key string, _ ...interface{}) string {
	return m.Translate(key)
}

func (m *i18nMockTranslatorProvider) HasKey(key string) bool {
	_, ok := m.translations[key]
	return ok
}

func (m *i18nMockTranslatorProvider) SetLocale(locale string) {
	m.locale = locale
}

func (m *i18nMockTranslatorProvider) GetLocale() string {
	return m.locale
}
