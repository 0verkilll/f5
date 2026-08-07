// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"testing"

	"github.com/0verkilll/f5core"
)

// ========================================
// Constants Tests
// ========================================

// TestConstants verifies that constants are defined with expected values.
func TestConstants(t *testing.T) {
	tests := []struct {
		name     string
		got      int
		expected int
	}{
		{"MaxFileSize", MaxFileSize, 10 * 1024 * 1024},
		{"MinKParameter", MinKParameter, 1},
		{"MaxKParameter", MaxKParameter, 8},
		{"MaxCoefficientArraySize", MaxCoefficientArraySize, 100_000_000},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s should be %d, got %d", tt.name, tt.expected, tt.got)
			}
		})
	}
}

// TestExtractionResultFields verifies ExtractionResult struct fields.
func TestExtractionResultFields(t *testing.T) {
	result := ExtractionResult{
		Data:     []byte("test data"),
		K:        4,
		FileSize: 9,
	}

	if string(result.Data) != "test data" {
		t.Errorf("Data field mismatch")
	}
	if result.K != 4 {
		t.Errorf("K field should be 4, got %d", result.K)
	}
	if result.FileSize != 9 {
		t.Errorf("FileSize field should be 9, got %d", result.FileSize)
	}
}

// TestConstantsMatchF5Core verifies re-exported constants match f5core.
func TestConstantsMatchF5Core(t *testing.T) {
	tests := []struct {
		name     string
		got      int
		expected int
	}{
		{"MaxFileSize vs f5core.DefaultMaxFileSize", MaxFileSize, f5core.DefaultMaxFileSize},
		{"MinKParameter vs f5core.MinKParameter", MinKParameter, f5core.MinKParameter},
		{"MaxKParameter vs f5core.MaxKParameter", MaxKParameter, f5core.MaxKParameter},
		{"HeaderSize vs f5core.HeaderSize", HeaderSize, f5core.HeaderSize},
		{"MaxMessageSize vs f5core.MaxMessageSize", MaxMessageSize, f5core.MaxMessageSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s: %d vs %d", tt.name, tt.got, tt.expected)
			}
		})
	}
}

// TestHeaderSizeIs32Bits verifies header size constant.
func TestHeaderSizeIs32Bits(t *testing.T) {
	tests := []struct {
		name     string
		got      int
		expected int
	}{
		{"HeaderSize", HeaderSize, 32},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s should be %d bits, got %d", tt.name, tt.expected, tt.got)
			}
		})
	}
}

// TestMaxMessageSizeIs23Bits verifies max message size is limited by 23-bit field.
func TestMaxMessageSizeIs23Bits(t *testing.T) {
	tests := []struct {
		name     string
		got      int
		expected int
	}{
		{"MaxMessageSize", MaxMessageSize, (1 << 23) - 1}, // 8,388,607 bytes
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.expected {
				t.Errorf("%s should be %d (2^23 - 1), got %d", tt.name, tt.expected, tt.got)
			}
		})
	}
}

// TestExtractionResultZeroValue verifies zero-value behavior.
func TestExtractionResultZeroValue(t *testing.T) {
	var result ExtractionResult

	if result.Data != nil {
		t.Error("Zero-value Data should be nil")
	}
	if result.K != 0 {
		t.Errorf("Zero-value K should be 0, got %d", result.K)
	}
	if result.FileSize != 0 {
		t.Errorf("Zero-value FileSize should be 0, got %d", result.FileSize)
	}
}

// TestKParameterNCalculation verifies n = 2^k - 1 for all valid k values.
func TestKParameterNCalculation(t *testing.T) {
	expectedN := []int{1, 3, 7, 15, 31, 63, 127, 255}

	for k := MinKParameter; k <= MaxKParameter; k++ {
		n := (1 << k) - 1
		expected := expectedN[k-1]
		if n != expected {
			t.Errorf("k=%d: n=%d, expected %d", k, n, expected)
		}
	}
}
