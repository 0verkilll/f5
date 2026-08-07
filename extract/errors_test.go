// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"errors"
	"strings"
	"testing"
)

// ========================================
// Sentinel Error Tests
// ========================================

// TestSentinelErrors verifies that all sentinel errors are defined and work with errors.Is.
func TestSentinelErrors(t *testing.T) {
	tests := []struct {
		err  error
		name string
	}{
		{ErrNoCoefficients, "ErrNoCoefficients"},
		{ErrEmptyPassword, "ErrEmptyPassword"},
		{ErrInsufficientCoefficients, "ErrInsufficientCoefficients"},
		{ErrInvalidKParameter, "ErrInvalidKParameter"},
		{ErrInvalidFileSize, "ErrInvalidFileSize"},
		{ErrIncompleteExtraction, "ErrIncompleteExtraction"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err == nil {
				t.Errorf("%s should not be nil", tt.name)
			}
			if tt.err.Error() == "" {
				t.Errorf("%s should have a non-empty error message", tt.name)
			}
		})
	}
}

// TestSentinelErrorWrapping verifies that wrapped errors can be identified with errors.Is.
func TestSentinelErrorWrapping(t *testing.T) {
	// Test wrapping without format arguments
	wrapped := wrapError(ErrNoCoefficients, "additional context")
	if !errors.Is(wrapped, ErrNoCoefficients) {
		t.Error("wrapped error should match ErrNoCoefficients with errors.Is")
	}
	if !strings.Contains(wrapped.Error(), "additional context") {
		t.Error("wrapped error should contain the context message")
	}

	// Test wrapping with format arguments
	wrappedWithArgs := wrapError(ErrInvalidFileSize, "size %d exceeds maximum %d", 1000, 100)
	if !errors.Is(wrappedWithArgs, ErrInvalidFileSize) {
		t.Error("wrapped error should match ErrInvalidFileSize with errors.Is")
	}
	if !strings.Contains(wrappedWithArgs.Error(), "size 1000 exceeds maximum 100") {
		t.Errorf("wrapped error should contain formatted message, got: %s", wrappedWithArgs.Error())
	}
}

// TestSentinelErrorMessages verifies error messages are descriptive.
func TestSentinelErrorMessages(t *testing.T) {
	tests := []struct {
		err            error
		name           string
		containsSubstr string
	}{
		{ErrNoCoefficients, "ErrNoCoefficients", "coefficient"},
		{ErrEmptyPassword, "ErrEmptyPassword", "password"},
		{ErrInsufficientCoefficients, "ErrInsufficientCoefficients", "insufficient"},
		{ErrInvalidKParameter, "ErrInvalidKParameter", "k parameter"},
		{ErrInvalidFileSize, "ErrInvalidFileSize", "file size"},
		{ErrIncompleteExtraction, "ErrIncompleteExtraction", "incomplete"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := tt.err.Error()
			if !strings.Contains(strings.ToLower(msg), strings.ToLower(tt.containsSubstr)) {
				t.Errorf("%s message %q should contain %q", tt.name, msg, tt.containsSubstr)
			}
		})
	}
}

// TestWrapErrorPreservesSentinel verifies wrapError creates errors that satisfy errors.Is.
func TestWrapErrorPreservesSentinel(t *testing.T) {
	sentinels := []error{
		ErrNoCoefficients,
		ErrEmptyPassword,
		ErrInsufficientCoefficients,
		ErrInvalidKParameter,
		ErrInvalidFileSize,
		ErrIncompleteExtraction,
	}

	for _, sentinel := range sentinels {
		t.Run(sentinel.Error(), func(t *testing.T) {
			wrapped := wrapError(sentinel, "test context for %s", "testing")

			if !errors.Is(wrapped, sentinel) {
				t.Errorf("wrapError should preserve sentinel for errors.Is check")
			}

			// Verify context is included
			if !strings.Contains(wrapped.Error(), "test context for testing") {
				t.Errorf("wrapped error should contain context message")
			}
		})
	}
}
