// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package jpegscan

import "testing"

// FuzzParse asserts the marker scanner never panics on arbitrary input and that
// any returned Scan has internally consistent component data.
func FuzzParse(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xD9})
	f.Add(jamesJPEG())
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Parse(data)
		if err != nil && s == nil {
			return // not a JPEG
		}
		if s == nil {
			t.Fatal("nil scan with nil error")
		}
		// Sampling factors are nibbles, so they can never exceed 15.
		for _, c := range s.Components {
			if c.HSampling < 0 || c.HSampling > 15 || c.VSampling < 0 || c.VSampling > 15 {
				t.Fatalf("impossible sampling factor: %+v", c)
			}
		}
		// Every parsed quant table has exactly 64 entries.
		for _, q := range s.QuantTables {
			if len(q.Values) != 64 {
				t.Fatalf("quant table has %d entries", len(q.Values))
			}
		}
	})
}
