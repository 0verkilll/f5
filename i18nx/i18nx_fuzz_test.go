// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package i18nx

import "testing"

// FuzzNewTranslator feeds arbitrary locale strings to NewTranslator and asserts
// it never panics: it must always return either a non-nil translator with no
// error, or a nil translator with an error.
func FuzzNewTranslator(f *testing.F) {
	seeds := []string{
		"",
		"en-US",
		"es-ES",
		"xx-XX",
		"en_US.UTF-8",
		"../../etc/passwd",
		"en-US/../en-US",
		"\x00",
		"....",
		"locales/en-US",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, locale string) {
		translator, err := NewTranslator(locale)
		if err != nil {
			if translator != nil {
				t.Errorf("NewTranslator(%q) returned a non-nil translator alongside error %v", locale, err)
			}
			return
		}
		if translator == nil {
			t.Errorf("NewTranslator(%q) returned nil translator and nil error", locale)
		}
	})
}
