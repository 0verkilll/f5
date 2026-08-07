// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package calibration

// =============================================================================
// i18n Translation Delegation
// =============================================================================
//
// This file provides i18n translation support for the calibration package using
// a delegation pattern. The calibration package does NOT embed locale files or
// import the root steganalysis package. Instead, the root package wires a
// translator into this package via SetTranslator during initialization.
//
// When a translator is set, translate() and translateWithArgs() delegate to it
// using keys prefixed with "steganalysis.calibration." for namespacing.
//
// When no translator is set, these functions return the default English string,
// ensuring the package works standalone without i18n configuration.
// =============================================================================

import (
	"fmt"
	"sync"
)

// translator defines the minimal interface required for translation delegation.
// The root package's TranslatorProvider satisfies this interface, allowing the
// root to wire its translator without the calibration importing root.
type translator interface {
	// Translate returns the translated string for the given key.
	Translate(key string) string

	// HasKey returns true if the translation key exists.
	HasKey(key string) bool
}

var (
	pkgTranslator translator
	pkgMu         sync.RWMutex
)

// SetTranslator sets the translator for this package.
// Pass nil to disable translations and use default English messages.
// The root steganalysis package calls this to propagate its translator.
func SetTranslator(t translator) {
	pkgMu.Lock()
	defer pkgMu.Unlock()
	pkgTranslator = t
}

// GetTranslator returns the current translator, or nil if not set.
func GetTranslator() translator {
	pkgMu.RLock()
	defer pkgMu.RUnlock()
	return pkgTranslator
}

// translate returns the translated message or the default if no translator is set.
// The key is automatically prefixed with "steganalysis.calibration." for namespacing.
func translate(key, defaultValue string) string {
	pkgMu.RLock()
	defer pkgMu.RUnlock()

	if pkgTranslator == nil {
		return defaultValue
	}

	fullKey := "steganalysis.calibration." + key
	if pkgTranslator.HasKey(fullKey) {
		return pkgTranslator.Translate(fullKey)
	}
	return defaultValue
}

// translateWithArgs returns the translated message with format arguments.
// The key is automatically prefixed with "steganalysis.calibration." for namespacing.
func translateWithArgs(key, defaultValue string, args ...interface{}) string {
	pkgMu.RLock()
	defer pkgMu.RUnlock()

	if pkgTranslator == nil {
		return fmt.Sprintf(defaultValue, args...)
	}

	fullKey := "steganalysis.calibration." + key
	if pkgTranslator.HasKey(fullKey) {
		return fmt.Sprintf(pkgTranslator.Translate(fullKey), args...)
	}
	return fmt.Sprintf(defaultValue, args...)
}
