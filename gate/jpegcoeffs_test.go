// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"errors"
	"os"
	"testing"
)

func TestDecodeCoeffsEmpty(t *testing.T) {
	if _, err := decodeCoeffs(nil); !errors.Is(err, ErrEmptyInput) {
		t.Fatalf("nil: want ErrEmptyInput, got %v", err)
	}
	if _, err := decodeCoeffs([]byte{}); !errors.Is(err, ErrEmptyInput) {
		t.Fatalf("empty: want ErrEmptyInput, got %v", err)
	}
}

func TestDecodeCoeffsGarbageErrorsNoPanic(t *testing.T) {
	if _, err := decodeCoeffs([]byte("not a jpeg at all")); err == nil {
		t.Fatal("want a decode error for non-JPEG bytes, got nil")
	}
}

func TestDecodeCoeffsRealJPEG(t *testing.T) {
	data, err := os.ReadFile("../pk-luke.jpg")
	if err != nil {
		t.Skip("pk-luke.jpg not present")
	}
	raw, err := decodeCoeffs(data)
	if err != nil {
		t.Fatalf("decode pk-luke: %v", err)
	}
	if len(raw) < NCoeffs {
		t.Fatalf("pk-luke yielded %d coeffs, want >= %d", len(raw), NCoeffs)
	}
}
