// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"testing"

	"github.com/0verkilll/jpeg"
)

// FuzzMatchIJGQuality asserts the quality matcher never panics on arbitrary
// table contents and lengths, and that a returned quality is always in [0,100].
func FuzzMatchIJGQuality(f *testing.F) {
	f.Add([]byte{})
	f.Add(make([]byte, 64))
	f.Fuzz(func(t *testing.T, raw []byte) {
		table := make([]int, len(raw))
		for i, b := range raw {
			table[i] = int(b)
		}
		q := matchIJGQuality(table, &jpeg.StandardLuminanceQuantTable)
		if q < 0 || q > 100 {
			t.Fatalf("quality out of range: %d", q)
		}
	})
}
