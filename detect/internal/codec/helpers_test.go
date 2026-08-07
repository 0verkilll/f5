// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package codec

import (
	"math"
	"testing"
)

// =============================================================================
// i18n Tests (internal package access for translate/translateWithArgs)
// =============================================================================

// mockCodecTranslator satisfies the codec package's translator interface.
type mockCodecTranslator struct {
	translations map[string]string
}

func (m *mockCodecTranslator) Translate(key string) string {
	if val, ok := m.translations[key]; ok {
		return val
	}
	return key
}

func (m *mockCodecTranslator) HasKey(key string) bool {
	_, ok := m.translations[key]
	return ok
}

func TestSetTranslator_And_GetTranslator(t *testing.T) {
	// Reset state
	SetTranslator(nil)

	if GetTranslator() != nil {
		t.Error("expected nil translator initially after reset")
	}

	mock := &mockCodecTranslator{
		translations: map[string]string{
			"steganalysis.codec.error.decode_failed": "Decodage %s echoue",
		},
	}

	SetTranslator(mock)
	if GetTranslator() == nil {
		t.Error("expected non-nil translator after SetTranslator")
	}

	// Verify translate uses the translator
	result := translate("error.decode_failed", "decode failed")
	if result != "Decodage %s echoue" {
		t.Errorf("expected translated string, got %q", result)
	}

	// Verify translate falls back for unknown keys
	result = translate("error.unknown_key", "default message")
	if result != "default message" {
		t.Errorf("expected default for unknown key, got %q", result)
	}

	// Verify translateWithArgs uses the translator
	resultArgs := translateWithArgs("error.decode_failed", "decode %s failed", "test")
	if resultArgs != "Decodage test echoue" {
		t.Errorf("expected translated from translateWithArgs, got %q", resultArgs)
	}

	// Verify translateWithArgs falls back for unknown key
	resultArgs = translateWithArgs("error.unknown", "value %d is bad", 42)
	if resultArgs != "value 42 is bad" {
		t.Errorf("expected formatted default, got %q", resultArgs)
	}

	// Reset
	SetTranslator(nil)
	if GetTranslator() != nil {
		t.Error("expected nil after reset")
	}

	// Without translator, translate returns default
	result = translate("error.decode_failed", "decode failed")
	if result != "decode failed" {
		t.Errorf("expected default without translator, got %q", result)
	}

	// Without translator, translateWithArgs returns formatted default
	resultArgs = translateWithArgs("error.test", "value is %d", 7)
	if resultArgs != "value is 7" {
		t.Errorf("expected formatted default without translator, got %q", resultArgs)
	}
}

// =============================================================================
// Tests: Internal validation functions
// =============================================================================

func TestSafeMul_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		a, b     int
		expected int
		ok       bool
	}{
		{"zero_a", 0, 100, 0, true},
		{"zero_b", 100, 0, 0, true},
		{"positive", 10, 20, 200, true},
		{"negative_both", -2, -3, 6, true},
		{"negative_a", -2, 3, -6, true},
		{"negative_b", 2, -3, -6, true},
		{"overflow_pos", math.MaxInt, 2, 0, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, ok := safeMul(tc.a, tc.b)
			if ok != tc.ok {
				t.Errorf("safeMul(%d, %d) ok=%v, expected %v", tc.a, tc.b, ok, tc.ok)
			}
			if ok && result != tc.expected {
				t.Errorf("safeMul(%d, %d) = %d, expected %d", tc.a, tc.b, result, tc.expected)
			}
		})
	}
}

func TestValidateEpsilon_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		epsilon float64
		wantErr bool
	}{
		{"valid_zero", 0.0, false},
		{"valid_one", 1.0, false},
		{"valid_middle", 0.5, false},
		{"negative", -0.01, true},
		{"above_one", 1.01, true},
		{"nan", math.NaN(), true},
		{"inf", math.Inf(1), true},
		{"neg_inf", math.Inf(-1), true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateEpsilon(tc.epsilon)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateEpsilon(%v) error=%v, wantErr=%v", tc.epsilon, err, tc.wantErr)
			}
		})
	}
}

func TestValidateQuality_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		quality int
		wantErr bool
	}{
		{"valid_1", 1, false},
		{"valid_100", 100, false},
		{"valid_75", 75, false},
		{"zero", 0, true},
		{"negative", -1, true},
		{"too_high", 101, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateQuality(tc.quality)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateQuality(%d) error=%v, wantErr=%v", tc.quality, err, tc.wantErr)
			}
		})
	}
}

func TestValidateCropSize_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		expectCode string
		cropSize   int
		width      int
		height     int
		wantErr    bool
	}{
		// Top-left-only crop semantics: invalid when cropSize >= min(w, h).
		{"valid", "", 2, 16, 16, false},
		{"zero_crop", "", 0, 16, 16, false},
		{"negative", ErrCodeNegativeCropSize, -1, 16, 16, true},
		{"too_large", ErrCodeCropTooLarge, 16, 16, 16, true},
		{"too_large_width", ErrCodeCropTooLarge, 15, 15, 20, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCropSize(tc.cropSize, tc.width, tc.height)
			if (err != nil) != tc.wantErr {
				t.Errorf("validateCropSize(%d, %d, %d) error=%v, wantErr=%v",
					tc.cropSize, tc.width, tc.height, err, tc.wantErr)
			}
		})
	}
}
