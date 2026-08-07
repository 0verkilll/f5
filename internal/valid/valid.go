// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package valid holds the shared input-validation rules for F5 coefficients and
// passwords. It deliberately returns booleans and a [Reason] enum rather than
// errors: the rule is shared, but each capability presents failures in its own
// way (the extract package wraps sentinel errors for errors.Is, the embed
// package reports plain localized messages). Keeping the rule here and the
// presentation in each package avoids re-coupling the two.
//
// The package depends only on f5core, so importing it pulls in no localization
// tables, logger, or JPEG codec.
package valid

import "github.com/0verkilll/f5core"

// Coefficient bounds, re-exported from f5core so callers validating against the
// JPEG quantized DCT range need not import f5core directly.
const (
	// CoefficientMin is the minimum valid quantized DCT coefficient value.
	CoefficientMin = f5core.CoefficientMin
	// CoefficientMax is the maximum valid quantized DCT coefficient value.
	CoefficientMax = f5core.CoefficientMax
)

// Reason classifies why a coefficient slice failed validation. It is an enum so
// callers can switch over it exhaustively and map each case to their own error
// type and localized message.
type Reason int

const (
	// OK indicates the input is valid.
	OK Reason = iota
	// EmptyCoefficients indicates the coefficient slice had no elements.
	EmptyCoefficients
	// CoefficientOutOfRange indicates a coefficient fell outside
	// [CoefficientMin, CoefficientMax].
	CoefficientOutOfRange
)

// String returns a short, stable identifier for the reason, useful in logs and
// test failures. It is not a user-facing message.
func (r Reason) String() string {
	switch r {
	case OK:
		return "ok"
	case EmptyCoefficients:
		return "empty_coefficients"
	case CoefficientOutOfRange:
		return "coefficient_out_of_range"
	default:
		return "unknown"
	}
}

// FirstInvalidReason reports the first validation problem with coefficients, or
// [OK] if the slice is valid. It returns on the first out-of-range value so the
// common valid case still scans the whole slice exactly once.
func FirstInvalidReason(coefficients []int16) Reason {
	if len(coefficients) == 0 {
		return EmptyCoefficients
	}
	for _, c := range coefficients {
		if c < CoefficientMin || c > CoefficientMax {
			return CoefficientOutOfRange
		}
	}
	return OK
}

// CoefficientsValid reports whether coefficients is non-empty and every value is
// within [CoefficientMin, CoefficientMax].
func CoefficientsValid(coefficients []int16) bool {
	return FirstInvalidReason(coefficients) == OK
}

// PasswordValid reports whether password is usable for PRNG seeding, i.e. it is
// non-empty.
func PasswordValid(password string) bool {
	return password != ""
}
