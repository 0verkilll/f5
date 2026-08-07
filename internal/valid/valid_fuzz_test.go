// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package valid

import "testing"

// FuzzFirstInvalidReason asserts the rule never panics and that its boolean and
// enum forms always agree: CoefficientsValid is true exactly when the reason is
// OK.
func FuzzFirstInvalidReason(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0x00, 0x01})
	f.Add([]byte{0xff, 0xff, 0x7f})
	f.Fuzz(func(t *testing.T, data []byte) {
		// Pack bytes pairwise into int16 coefficients.
		coeffs := make([]int16, 0, len(data)/2)
		for i := 0; i+1 < len(data); i += 2 {
			coeffs = append(coeffs, int16(data[i])<<8|int16(data[i+1]))
		}

		reason := FirstInvalidReason(coeffs)
		valid := CoefficientsValid(coeffs)

		if valid != (reason == OK) {
			t.Fatalf("CoefficientsValid=%v disagrees with reason=%v", valid, reason)
		}

		// Independently confirm the verdict.
		wantOK := len(coeffs) > 0
		for _, c := range coeffs {
			if c < CoefficientMin || c > CoefficientMax {
				wantOK = false
			}
		}
		if valid != wantOK {
			t.Fatalf("CoefficientsValid=%v, independent check=%v", valid, wantOK)
		}
	})
}
