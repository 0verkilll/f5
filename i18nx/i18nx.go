// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package i18nx is the opt-in localization loader for the F5 toolkit's embed
// and extract packages.
//
// The embed, extract, and detect packages never compile the locale tables
// themselves: they accept translation through small TranslatorProvider
// interfaces and default to English fallback strings. This package embeds the
// merged locale tables (both the f5messageembed and f5messageextract
// namespaces) and builds a translator that those packages accept via their
// SetTranslator(...) methods.
//
// Because nothing in the library (embed/extract/detect) imports i18nx, a
// minimal build never links the locale tables. Only end-user applications and
// examples that want localized error messages import this package.
//
// # Wiring
//
//	t, _ := i18nx.NewTranslator("es-ES")
//	embed.SetTranslator(t)
//	extract.SetTranslator(t)
//
// The translator returned by NewTranslator structurally satisfies the
// TranslatorProvider interface defined by both the embed and extract packages
// (Translate, TranslateWithArgs, HasKey, SetLocale, GetLocale), so the same
// instance can be shared between them.
package i18nx

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/0verkilll/i18n"
)

//go:embed locales/*.json
var embeddedLocales embed.FS

// DetectLocale automatically detects the system locale from environment
// variables.
//
// It checks the following environment variables in order:
//   - LC_ALL
//   - LC_MESSAGES
//   - LANG
//
// The detected locale is normalized to the format used by this package (e.g.,
// "en-US"). Common system formats like "en_US.UTF-8" are converted to "en-US".
//
// If the detected locale is not in the list returned by GetSupportedLocales(),
// or if no locale can be detected, it falls back to "en-US".
//
// Returns:
//   - string: The detected locale code (e.g., "en-US") or "en-US" as fallback.
func DetectLocale() string {
	// Check environment variables in priority order.
	envVars := []string{"LC_ALL", "LC_MESSAGES", "LANG"}

	var rawLocale string
	for _, envVar := range envVars {
		if val := os.Getenv(envVar); val != "" && val != "C" && val != "POSIX" {
			rawLocale = val
			break
		}
	}

	// If no locale found, return default.
	if rawLocale == "" {
		return "en-US"
	}

	// Normalize the locale format.
	normalized := normalizeLocale(rawLocale)

	// Check if this locale is supported.
	supported := GetSupportedLocales()
	for _, loc := range supported {
		if loc == normalized {
			return normalized
		}
	}

	// Try matching just the language part (e.g., "en" matches "en-US").
	langPart := strings.Split(normalized, "-")[0]
	for _, loc := range supported {
		if strings.HasPrefix(loc, langPart+"-") {
			return loc
		}
	}

	// Fallback to default.
	return "en-US"
}

// normalizeLocale converts system locale formats to the package format.
// Examples:
//   - "en_US.UTF-8" -> "en-US"
//   - "es_ES" -> "es-ES"
//   - "fr_FR.utf8" -> "fr-FR"
//   - "de" -> "de"
func normalizeLocale(locale string) string {
	// Remove encoding suffix (e.g., ".UTF-8", ".utf8").
	if idx := strings.Index(locale, "."); idx != -1 {
		locale = locale[:idx]
	}

	// Remove any modifier (e.g., "@euro").
	if idx := strings.Index(locale, "@"); idx != -1 {
		locale = locale[:idx]
	}

	// Replace underscore with hyphen (en_US -> en-US).
	locale = strings.Replace(locale, "_", "-", 1)

	// Ensure proper casing: language lowercase, region uppercase.
	parts := strings.Split(locale, "-")
	if len(parts) == 2 {
		return strings.ToLower(parts[0]) + "-" + strings.ToUpper(parts[1])
	}

	return strings.ToLower(locale)
}

// embedFSLoader implements i18n.TranslationLoader for embed.FS.
type embedFSLoader struct {
	fs      embed.FS
	baseDir string
}

// Load retrieves translation data for the specified locale from embedded FS.
func (l *embedFSLoader) Load(locale string) ([]byte, error) {
	filename := fmt.Sprintf("%s/%s.json", l.baseDir, locale)
	data, err := fs.ReadFile(l.fs, filename)
	if err != nil {
		return nil, fmt.Errorf("failed to load locale %s: %w", locale, err)
	}
	return data, nil
}

// GetSupportedLocales returns the list of locales supported by this package.
//
// It reads the embedded locale files and returns their locale codes, sorted
// alphabetically for consistency.
//
// If the embedded filesystem cannot be read (which should never happen in
// normal operation), this function returns a fallback list containing only
// "en-US" to ensure graceful degradation.
//
// Returns:
//   - []string: Sorted slice of supported locale codes.
func GetSupportedLocales() []string {
	entries, err := fs.ReadDir(embeddedLocales, "locales")
	if err != nil {
		// Fallback to English if embedded FS cannot be read.
		return []string{"en-US"}
	}

	locales := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}

		// Extract locale code by removing the .json extension.
		locale := strings.TrimSuffix(name, ".json")
		locales = append(locales, locale)
	}

	// Sort for consistent ordering.
	sort.Strings(locales)

	return locales
}

// NewTranslator creates an i18n translator with the embedded locale tables.
//
// The returned *i18n.Translator structurally satisfies the TranslatorProvider
// interfaces of the embed and extract packages, so it can be passed directly to
// their SetTranslator methods:
//
//	t, _ := i18nx.NewTranslator("es-ES")
//	embed.SetTranslator(t)
//	extract.SetTranslator(t)
//
// The created translator:
//   - Loads from the embedded locale files (no external files needed).
//   - Uses "en-US" as the default/fallback locale.
//   - Sets the requested locale as the current locale.
//   - Supports every locale returned by GetSupportedLocales().
//
// If the requested locale is not supported, an error is returned. Use
// GetSupportedLocales() to see the list of available locales.
//
// Auto-detection:
//
// Call without arguments or with an empty string to auto-detect the locale from
// system environment variables (LC_ALL, LC_MESSAGES, LANG). If detection fails
// or the detected locale is not supported, it falls back to "en-US".
//
// Parameters:
//   - locale: Optional locale code (e.g., "en-US"). Omit or pass an empty
//     string for auto-detection.
//
// Returns:
//   - *i18n.Translator: Configured translator instance.
//   - error: Error if the locale is not supported or initialization fails.
func NewTranslator(locale ...string) (*i18n.Translator, error) {
	// Determine locale: use provided locale or auto-detect.
	selectedLocale := ""
	if len(locale) > 0 && locale[0] != "" {
		selectedLocale = locale[0]
	} else {
		selectedLocale = DetectLocale()
	}

	loader := &embedFSLoader{
		fs:      embeddedLocales,
		baseDir: "locales",
	}

	// Verify the locale file exists before creating the translator.
	if _, err := loader.Load(selectedLocale); err != nil {
		return nil, fmt.Errorf("locale %s is not supported: %w", selectedLocale, err)
	}

	translator, err := i18n.New(
		i18n.WithLoader(loader),
		i18n.WithDefaultLocale("en-US"),
	)
	if err != nil {
		return nil, err
	}

	// Set the requested locale.
	translator.SetLocale(selectedLocale)

	return translator, nil
}
