// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import "testing"

// FuzzOpDetect feeds arbitrary bytes to the detector and asserts it never
// panics: malformed input must surface as an error, not a crash.
func FuzzOpDetect(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("\xff\xd8\xff\xe0not-a-real-jpeg"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		if _, err := opDetect(data, 0); err != nil {
			return // malformed input is expected to error, not panic
		}
	})
}

// FuzzOpExtract feeds arbitrary bytes and passwords to extraction and asserts it
// never panics.
func FuzzOpExtract(f *testing.F) {
	f.Add([]byte{}, "")
	f.Add([]byte("\xff\xd8\xff\xe0junk"), "password")
	f.Fuzz(func(_ *testing.T, data []byte, password string) {
		if _, err := opExtract(data, password); err != nil {
			return // malformed input is expected to error, not panic
		}
	})
}
