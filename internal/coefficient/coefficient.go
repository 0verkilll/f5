// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package coefficient adapts the f5coefficient primitive to the internal API
// used by the embed and extract capabilities. It is a thin, allocation-free
// forwarding layer that keeps the dependency on f5coefficient in one place so
// the capability packages do not each import it directly.
package coefficient

import "github.com/0verkilll/f5coefficient"

// GetStegoBit returns the steganographic bit (0 or 1) carried by a DCT
// coefficient. See [f5coefficient.GetStegoBit] for the sign-based rule.
func GetStegoBit(c int16) int {
	return f5coefficient.GetStegoBit(c)
}

// ModifyCoefficient decrements the magnitude of a coefficient toward zero, the
// modification F5 applies when a carried bit must change. See
// [f5coefficient.ModifyCoefficient].
func ModifyCoefficient(c int16) int16 {
	return f5coefficient.ModifyCoefficient(c)
}

// IsUsable reports whether the coefficient at index can carry data, i.e. it is
// non-zero and not a DC term. See [f5coefficient.IsUsableCoefficient].
func IsUsable(index int, c int16) bool {
	return f5coefficient.IsUsableCoefficient(index, c)
}
