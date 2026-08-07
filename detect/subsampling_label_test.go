// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"os"
	"testing"
)

// TestSubsamplingLabelsOnRealFixtures pins jpegscan's chroma-subsampling
// classification on real fixtures: the label must be correct and the chroma_420
// structural signature must fire only on the 4:2:0 ones. (f5.jar/PixelKnot emit
// only 4:2:0; this is a structural signal, not a hard verdict rule-out.)
func TestSubsamplingLabelsOnRealFixtures(t *testing.T) {
	cases := []struct {
		file      string
		wantLabel string
		want420   bool
	}{
		{"testdata/pixelknot-stego.jpg", "4:2:0", true},
		{"testdata/f5jar-stego.jpg", "4:2:0", true},
		{"testdata/sub422.jpg", "4:2:2", false},
		{"testdata/sub444.jpg", "4:4:4", false},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			rep, err := Signatures(data)
			if err != nil {
				t.Fatalf("Signatures: %v", err)
			}
			if rep.Subsampling != tc.wantLabel {
				t.Errorf("subsampling = %q, want %q", rep.Subsampling, tc.wantLabel)
			}
			if got := sigByName(rep, "chroma_420").Matched; got != tc.want420 {
				t.Errorf("chroma_420 matched = %v, want %v", got, tc.want420)
			}
		})
	}
}
