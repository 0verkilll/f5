// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package embedded_test

import (
	"testing"

	"github.com/0verkilll/f5/gate/embedded"
)

// FuzzDetectJPEG asserts the full embedded-model inference path never panics on
// arbitrary bytes — the end-to-end untrusted-input guarantee.
func FuzzDetectJPEG(f *testing.F) {
	if !embedded.Available() {
		f.Skip("no model embedded")
	}
	d, err := embedded.NewDetector()
	if err != nil {
		f.Fatalf("NewDetector: %v", err)
	}
	f.Cleanup(func() {
		if cerr := d.Close(); cerr != nil {
			f.Errorf("Close: %v", cerr)
		}
	})

	f.Add([]byte{})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xD9})
	f.Fuzz(func(t *testing.T, data []byte) {
		if _, derr := d.DetectJPEG(data); derr != nil { // must not panic; error is fine
			return
		}
	})
}
