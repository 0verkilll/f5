// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package estimator

import (
	"testing"
)

// =============================================================================
// i18n Tests (internal package access for translate/translateWithArgs)
// =============================================================================

// mockEstTranslator satisfies the estimator package's translator interface.
type mockEstTranslator struct {
	translations map[string]string
}

func (m *mockEstTranslator) Translate(key string) string {
	if val, ok := m.translations[key]; ok {
		return val
	}
	return key
}

func (m *mockEstTranslator) HasKey(key string) bool {
	_, ok := m.translations[key]
	return ok
}

func TestSetTranslator_And_GetTranslator(t *testing.T) {
	// Reset state
	SetTranslator(nil)

	if GetTranslator() != nil {
		t.Error("expected nil translator initially after reset")
	}

	mock := &mockEstTranslator{
		translations: map[string]string{
			"steganalysis.estimator.error.empty_histograms": "Histogrammes %s vides",
		},
	}

	SetTranslator(mock)
	if GetTranslator() == nil {
		t.Error("expected non-nil translator after SetTranslator")
	}

	// Verify translate uses the translator
	result := translate("error.empty_histograms", "histogram is empty")
	if result != "Histogrammes %s vides" {
		t.Errorf("expected translated string, got %q", result)
	}

	// Verify translate falls back for unknown keys
	result = translate("error.unknown_key", "default message")
	if result != "default message" {
		t.Errorf("expected default for unknown key, got %q", result)
	}

	// Verify translateWithArgs uses the translator
	resultArgs := translateWithArgs("error.empty_histograms", "hist %s is empty", "test")
	if resultArgs != "Histogrammes test vides" {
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
	result = translate("error.empty_histograms", "histogram is empty")
	if result != "histogram is empty" {
		t.Errorf("expected default without translator, got %q", result)
	}

	// Without translator, translateWithArgs returns formatted default
	resultArgs = translateWithArgs("error.test", "value is %d", 7)
	if resultArgs != "value is 7" {
		t.Errorf("expected formatted default without translator, got %q", resultArgs)
	}
}

// =============================================================================
// Tests: Internal helpers
// =============================================================================

func TestClampBeta_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    float64
		expected float64
	}{
		{"negative", -0.5, 0.0},
		{"above_one", 1.5, 1.0},
		{"zero", 0.0, 0.0},
		{"one", 1.0, 1.0},
		{"middle", 0.5, 0.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := clampBeta(tc.input)
			if got != tc.expected {
				t.Errorf("clampBeta(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}

func TestSqrtFloat64_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    float64
		expected float64
	}{
		{"zero", 0.0, 0.0},
		{"positive", 4.0, 2.0},
		{"negative", -1.0, 0.0},
		{"one", 1.0, 1.0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := sqrtFloat64(tc.input)
			if got != tc.expected {
				t.Errorf("sqrtFloat64(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}

func TestFrequencyBandToModeString_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		expected string
		band     int
	}{
		{"mode12", "1,2", FrequencyBandMode12},
		{"mode21", "2,1", FrequencyBandMode21},
		{"mode22", "2,2", FrequencyBandMode22},
		{"unknown", "", 99},
		{"zero", "", 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := frequencyBandToModeString(tc.band)
			if got != tc.expected {
				t.Errorf("frequencyBandToModeString(%d) = %q, expected %q", tc.band, got, tc.expected)
			}
		})
	}
}

func TestModeKey_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		expected string
		index    int
	}{
		{"zero", "mode0", 0},
		{"five", "mode5", 5},
		{"nine", "mode9", 9},
		{"ten", "mode", 10},
		{"negative", "mode", -1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := modeKey(tc.index)
			if got != tc.expected {
				t.Errorf("modeKey(%d) = %q, expected %q", tc.index, got, tc.expected)
			}
		})
	}
}

func TestClampShrinkage_Internal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    float64
		expected float64
	}{
		{"negative", -0.5, 0.0},
		{"above_one", 1.5, 1.0},
		{"zero", 0.0, 0.0},
		{"one", 1.0, 1.0},
		{"middle", 0.5, 0.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := clampShrinkage(tc.input)
			if got != tc.expected {
				t.Errorf("clampShrinkage(%f) = %f, expected %f", tc.input, got, tc.expected)
			}
		})
	}
}
