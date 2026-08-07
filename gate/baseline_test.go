// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"bytes"
	"os"
	"testing"
)

func TestIsProgressiveJPEG(t *testing.T) {
	if isProgressiveJPEG(nil) {
		t.Error("nil reported progressive")
	}
	if isProgressiveJPEG([]byte("xx")) {
		t.Error("non-JPEG reported progressive")
	}
	// SOI + SOF2 marker = progressive.
	prog := []byte{0xFF, 0xD8, 0xFF, 0xC2, 0x00, 0x11}
	if !isProgressiveJPEG(prog) {
		t.Error("SOF2 not reported progressive")
	}
	// SOI + SOF0 (baseline) = not progressive.
	base := []byte{0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x11}
	if isProgressiveJPEG(base) {
		t.Error("SOF0 reported progressive")
	}
}

func TestNormalizeToBaselinePassthrough(t *testing.T) {
	data, err := os.ReadFile("../pk-luke.jpg")
	if err != nil {
		t.Skip("pk-luke.jpg not present")
	}
	out, err := normalizeToBaseline(data)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	// pk-luke is baseline, so it must be returned byte-identical (no transcode).
	if !bytes.Equal(out, data) {
		t.Fatal("baseline input was not returned unchanged")
	}
}
