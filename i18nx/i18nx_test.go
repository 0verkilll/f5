// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package i18nx

import (
	"os"
	"testing"
)

// translatorProvider mirrors the TranslatorProvider interface defined by the
// embed and extract packages. The translator returned by NewTranslator must
// structurally satisfy it so the same instance can be passed to both packages'
// SetTranslator methods.
type translatorProvider interface {
	Translate(key string) string
	TranslateWithArgs(key string, args ...any) string
	HasKey(key string) bool
	SetLocale(locale string)
	GetLocale() string
}

// setTestEnv sets an environment variable for testing, ignoring errors.
// This is safe because os.Setenv only fails on invalid variable names, and we
// always use valid, hardcoded names in tests.
func setTestEnv(key, value string) {
	_ = os.Setenv(key, value) //nolint:errcheck // test helper - valid key names never fail
}

// TestNewTranslatorEnUS verifies creating a translator for en-US succeeds.
func TestNewTranslatorEnUS(t *testing.T) {
	translator, err := NewTranslator("en-US")
	if err != nil {
		t.Fatalf("NewTranslator(en-US) failed: %v", err)
	}
	if translator == nil {
		t.Fatal("NewTranslator should return a non-nil translator")
	}
	if translator.GetLocale() != "en-US" {
		t.Errorf("GetLocale() = %s, expected en-US", translator.GetLocale())
	}
}

// TestTranslatorSatisfiesProvider verifies the returned translator structurally
// satisfies the embed/extract TranslatorProvider method set.
func TestTranslatorSatisfiesProvider(t *testing.T) {
	translator, err := NewTranslator("en-US")
	if err != nil {
		t.Fatalf("NewTranslator failed: %v", err)
	}
	var _ translatorProvider = translator
}

// TestGetSupportedLocales verifies the supported locale list is non-empty and
// contains en-US.
func TestGetSupportedLocales(t *testing.T) {
	locales := GetSupportedLocales()
	if len(locales) == 0 {
		t.Fatal("GetSupportedLocales should return at least one locale")
	}

	found := false
	for _, loc := range locales {
		if loc == "en-US" {
			found = true
			break
		}
	}
	if !found {
		t.Error("GetSupportedLocales should include en-US")
	}
}

// TestGetSupportedLocalesSorted verifies the supported locales are sorted.
func TestGetSupportedLocalesSorted(t *testing.T) {
	locales := GetSupportedLocales()
	for i := 1; i < len(locales); i++ {
		if locales[i-1] > locales[i] {
			t.Errorf("locales not sorted: %s comes after %s", locales[i-1], locales[i])
		}
	}
}

// TestDetectLocale verifies DetectLocale returns a non-empty string.
func TestDetectLocale(t *testing.T) {
	origLcAll := os.Getenv("LC_ALL")
	origLcMessages := os.Getenv("LC_MESSAGES")
	origLang := os.Getenv("LANG")
	defer func() {
		setTestEnv("LC_ALL", origLcAll)
		setTestEnv("LC_MESSAGES", origLcMessages)
		setTestEnv("LANG", origLang)
	}()

	setTestEnv("LC_ALL", "")
	setTestEnv("LC_MESSAGES", "")
	setTestEnv("LANG", "")

	if got := DetectLocale(); got == "" {
		t.Error("DetectLocale should return a non-empty locale")
	}
}

// TestNewTranslatorAutoDetect verifies auto-detection (no args and empty string)
// succeeds and returns a non-nil translator.
func TestNewTranslatorAutoDetect(t *testing.T) {
	origLcAll := os.Getenv("LC_ALL")
	origLcMessages := os.Getenv("LC_MESSAGES")
	origLang := os.Getenv("LANG")
	defer func() {
		setTestEnv("LC_ALL", origLcAll)
		setTestEnv("LC_MESSAGES", origLcMessages)
		setTestEnv("LANG", origLang)
	}()

	setTestEnv("LC_ALL", "")
	setTestEnv("LC_MESSAGES", "")
	setTestEnv("LANG", "")

	translator, err := NewTranslator()
	if err != nil {
		t.Fatalf("NewTranslator() auto-detect failed: %v", err)
	}
	if translator == nil {
		t.Fatal("NewTranslator() should return a non-nil translator")
	}

	translator2, err := NewTranslator("")
	if err != nil {
		t.Fatalf("NewTranslator(\"\") auto-detect failed: %v", err)
	}
	if translator2 == nil {
		t.Fatal("NewTranslator(\"\") should return a non-nil translator")
	}
}

// TestNewTranslatorInvalidLocale verifies an unsupported locale returns an error.
func TestNewTranslatorInvalidLocale(t *testing.T) {
	if _, err := NewTranslator("xx-XX"); err == nil {
		t.Error("NewTranslator(xx-XX) should return an error for an unsupported locale")
	}
}

// TestBothNamespacesResolve verifies an en-US translator resolves a
// representative set of keys from BOTH the f5messageembed and f5messageextract
// namespaces to translated text rather than echoing the key back.
func TestBothNamespacesResolve(t *testing.T) {
	translator, err := NewTranslator("en-US")
	if err != nil {
		t.Fatalf("NewTranslator failed: %v", err)
	}

	keys := []string{
		// f5messageembed namespace.
		"f5messageembed.error.empty_coefficients",
		"f5messageembed.error.empty_password",
		"f5messageembed.error.invalid_k_parameter",
		"f5messageembed.error.permutation_failed",
		// f5messageextract namespace.
		"f5messageextract.error.empty_coefficients",
		"f5messageextract.error.empty_password",
		"f5messageextract.error.invalid_k_parameter",
		"f5messageextract.error.permutation_failed",
	}

	for _, key := range keys {
		if !translator.HasKey(key) {
			t.Errorf("HasKey(%q) = false, expected the key to exist", key)
			continue
		}
		value := translator.Translate(key)
		if value == "" || value == key {
			t.Errorf("Translate(%q) = %q, expected translated text, not the key", key, value)
		}
	}
}

// TestEmbeddedLocalesLoad verifies every supported locale can be loaded.
func TestEmbeddedLocalesLoad(t *testing.T) {
	for _, locale := range GetSupportedLocales() {
		if _, err := NewTranslator(locale); err != nil {
			t.Errorf("failed to create translator for supported locale %s: %v", locale, err)
		}
	}
}
