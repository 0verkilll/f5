// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"testing"

	"github.com/0verkilll/f5/gate/embedded"
)

// TestScanOnePipeline exercises the full per-image detection pipeline the binary
// runs (subsampling rule-out → structural signatures → embedded neural ensemble +
// gate → fused verdict) on real test images, locking the end-to-end verdicts. The
// wasm neural module runs this same pipeline through the shared fuse package, so a
// Node parity harness confirms wasm==binary against these same expectations.
func TestScanOnePipeline(t *testing.T) {
	if testing.Short() {
		t.Skip("loads ~31MB of embedded models and runs neural inference; skipped under -short")
	}
	b, err := embedded.NewTier2Bundle()
	if err != nil {
		t.Fatalf("load embedded Tier-2 bundle: %v", err)
	}
	defer func() {
		if cerr := b.Close(); cerr != nil {
			t.Errorf("close bundle: %v", cerr)
		}
	}()

	cases := []struct {
		path string
		want string
	}{
		{"../../detect/testdata/f5jar-stego.jpg", "F5_DETECTED"},     // genuine f5.jar carrier
		{"../../detect/testdata/pixelknot-stego.jpg", "F5_DETECTED"}, // PixelKnot carrier
		{"../../detect/testdata/cover.jpg", "CLEAN"},                 // clean cover
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			row := scanOne(tc.path, b, false)
			if row.Verdict != tc.want {
				t.Errorf("scanOne(%s) verdict = %q, want %q (neural_p=%.3f struct=%.3f gate=%.3f)",
					tc.path, row.Verdict, tc.want, row.NeuralP, row.StructScore, row.GateScore)
			}
		})
	}
}
