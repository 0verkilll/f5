// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package coefficient

import (
	"testing"

	"github.com/0verkilll/f5coefficient"
)

// The internal package is a pure forwarding layer, so the contract under test is
// "forwards verbatim to f5coefficient". Comparing against the upstream function
// across the full int16 range proves that without hard-coding the semantics.

func TestGetStegoBitForwards(t *testing.T) {
	for v := -2048; v <= 2047; v++ {
		c := int16(v)
		if got, want := GetStegoBit(c), f5coefficient.GetStegoBit(c); got != want {
			t.Fatalf("GetStegoBit(%d) = %d, upstream = %d", c, got, want)
		}
	}
}

func TestModifyCoefficientForwards(t *testing.T) {
	for v := -2048; v <= 2047; v++ {
		c := int16(v)
		if got, want := ModifyCoefficient(c), f5coefficient.ModifyCoefficient(c); got != want {
			t.Fatalf("ModifyCoefficient(%d) = %d, upstream = %d", c, got, want)
		}
	}
}

func TestIsUsableForwards(t *testing.T) {
	for idx := 0; idx < 128; idx++ {
		for v := -3; v <= 3; v++ {
			c := int16(v)
			if got, want := IsUsable(idx, c), f5coefficient.IsUsableCoefficient(idx, c); got != want {
				t.Fatalf("IsUsable(%d, %d) = %v, upstream = %v", idx, c, got, want)
			}
		}
	}
}
