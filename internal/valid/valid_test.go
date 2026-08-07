// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package valid

import "testing"

func TestFirstInvalidReason(t *testing.T) {
	tests := []struct {
		name   string
		coeffs []int16
		want   Reason
	}{
		{"empty", nil, EmptyCoefficients},
		{"empty slice", []int16{}, EmptyCoefficients},
		{"valid", []int16{0, 1, -1, CoefficientMin, CoefficientMax}, OK},
		{"below min", []int16{0, CoefficientMin - 1}, CoefficientOutOfRange},
		{"above max", []int16{0, CoefficientMax + 1}, CoefficientOutOfRange},
		{"at bounds", []int16{CoefficientMin, CoefficientMax}, OK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FirstInvalidReason(tt.coeffs); got != tt.want {
				t.Fatalf("FirstInvalidReason(%v) = %v, want %v", tt.coeffs, got, tt.want)
			}
		})
	}
}

func TestCoefficientsValid(t *testing.T) {
	if !CoefficientsValid([]int16{1, 2, 3}) {
		t.Fatal("expected valid coefficients to pass")
	}
	if CoefficientsValid(nil) {
		t.Fatal("expected empty coefficients to fail")
	}
}

func TestPasswordValid(t *testing.T) {
	if PasswordValid("") {
		t.Fatal("empty password must be invalid")
	}
	if !PasswordValid("x") {
		t.Fatal("non-empty password must be valid")
	}
}

func TestReasonString(t *testing.T) {
	cases := map[Reason]string{
		OK:                    "ok",
		EmptyCoefficients:     "empty_coefficients",
		CoefficientOutOfRange: "coefficient_out_of_range",
		Reason(99):            "unknown",
	}
	for r, want := range cases {
		if got := r.String(); got != want {
			t.Fatalf("Reason(%d).String() = %q, want %q", int(r), got, want)
		}
	}
}
