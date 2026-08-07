// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

// FuzzExtractGrid asserts extractGrid never panics and never reads out of
// bounds for an arbitrary raw stream — its input is attacker-controlled.
func FuzzExtractGrid(f *testing.F) {
	f.Add(0)
	f.Add(NCoeffs)
	f.Add(NCoeffs + 63)
	f.Fuzz(func(t *testing.T, n int) {
		// Bound the allocation so the fuzzer cannot OOM the test process.
		if n < 0 || n > NCoeffs+4096 {
			return
		}
		raw := make([]int, n)
		for i := range raw {
			raw[i] = i - n/2 // a spread of positive/negative values
		}
		out, err := extractGrid(raw)
		if err == nil && len(out) != NCoeffs {
			t.Fatalf("no error but len(out) = %d, want %d", len(out), NCoeffs)
		}
	})
}
