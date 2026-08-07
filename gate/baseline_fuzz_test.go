// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

// FuzzIsProgressiveJPEG asserts the marker walker never panics or reads out of
// bounds on arbitrary bytes (it scans attacker-controlled segment lengths).
func FuzzIsProgressiveJPEG(f *testing.F) {
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xC2, 0x00, 0x11})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xC0, 0xFF, 0xFF})
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = isProgressiveJPEG(data) // must not panic
	})
}
