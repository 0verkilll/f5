// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"errors"
	"math"
	"testing"
)

func TestExtractGridRejectsTooFew(t *testing.T) {
	if _, err := extractGrid(make([]int, NCoeffs-64)); !errors.Is(err, ErrTooFewCoefficients) {
		t.Fatalf("want ErrTooFewCoefficients, got %v", err)
	}
	// Empty and nil must not panic and must be rejected.
	if _, err := extractGrid(nil); !errors.Is(err, ErrTooFewCoefficients) {
		t.Fatalf("nil: want ErrTooFewCoefficients, got %v", err)
	}
}

func TestExtractGridExactAndSaturating(t *testing.T) {
	raw := make([]int, NCoeffs+5) // trailing partial values past NCoeffs are ignored
	raw[0] = math.MaxInt16 + 100  // must saturate, not wrap
	raw[1] = math.MinInt16 - 100
	raw[2] = 42
	out, err := extractGrid(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != NCoeffs {
		t.Fatalf("len = %d, want %d", len(out), NCoeffs)
	}
	if out[0] != math.MaxInt16 || out[1] != math.MinInt16 || out[2] != 42 {
		t.Fatalf("saturation wrong: got %d,%d,%d", out[0], out[1], out[2])
	}
}

func TestSaturateInt16(t *testing.T) {
	cases := map[int]int16{
		0: 0, 5: 5, -5: -5,
		math.MaxInt16: math.MaxInt16, math.MaxInt16 + 1: math.MaxInt16,
		math.MinInt16: math.MinInt16, math.MinInt16 - 1: math.MinInt16,
	}
	for in, want := range cases {
		if got := saturateInt16(in); got != want {
			t.Errorf("saturateInt16(%d) = %d, want %d", in, got, want)
		}
	}
}
