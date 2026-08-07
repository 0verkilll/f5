// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package coefficient

import (
	"testing"

	"github.com/0verkilll/f5coefficient"
)

// FuzzForwarding checks across arbitrary inputs that every forwarding function
// returns exactly what the upstream primitive returns and never panics.
func FuzzForwarding(f *testing.F) {
	f.Add(0, int16(0))
	f.Add(1, int16(1))
	f.Add(63, int16(-1))
	f.Fuzz(func(t *testing.T, index int, c int16) {
		if index < 0 {
			index = -index
		}

		if got, want := GetStegoBit(c), f5coefficient.GetStegoBit(c); got != want {
			t.Fatalf("GetStegoBit(%d) = %d, upstream = %d", c, got, want)
		}
		if got, want := ModifyCoefficient(c), f5coefficient.ModifyCoefficient(c); got != want {
			t.Fatalf("ModifyCoefficient(%d) = %d, upstream = %d", c, got, want)
		}
		if got, want := IsUsable(index, c), f5coefficient.IsUsableCoefficient(index, c); got != want {
			t.Fatalf("IsUsable(%d, %d) = %v, upstream = %v", index, c, got, want)
		}
	})
}
