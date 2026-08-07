// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

// FuzzDecodeCoeffs asserts decodeCoeffs never panics on arbitrary bytes — JPEG
// input is an untrusted surface; a malformed file must yield an error, not a
// crash.
func FuzzDecodeCoeffs(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xD9}) // shortest SOI/EOI
	f.Add([]byte("not a jpeg"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if _, err := decodeCoeffs(data); err != nil { // must not panic; error is fine
			return
		}
	})
}
