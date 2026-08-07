// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import "testing"

// FuzzSignatures asserts the structural signature analyzer never panics on
// arbitrary input: malformed or truncated JPEGs must yield an error or a partial
// report, not a crash.
func FuzzSignatures(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xD9})
	f.Add([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x00\x00\x00\x01\x00\x01\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := Signatures(data)
		if err != nil {
			return
		}
		if r == nil {
			t.Fatal("nil report with nil error")
		}
		// Score must stay within the sum of all weights.
		if r.Score < 0 || r.Score > 1.0001 {
			t.Fatalf("score out of range: %f", r.Score)
		}
	})
}
