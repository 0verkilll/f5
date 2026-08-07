// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"os"
	"testing"
)

// TestVerdictContract locks the court-safe invariants introduced with the
// tri-state Verdict:
//
//  1. Verdict is always one of the three valid values.
//  2. A hidden payload is asserted ONLY by VerdictStego — an inconclusive
//     result (diverged reconstruction / out-of-range quality) must never be a
//     detection. DetectF5 must return detected == (Verdict == VerdictStego).
//  3. IsClean is true iff Verdict == VerdictClean (so a false IsClean no longer
//     implies "stego" — it may be inconclusive).
//  4. Inconclusive ⇒ DetectF5 detected == false, and an InconclusiveReason is set.
func TestVerdictContract(t *testing.T) {
	fixtures := []string{
		"testdata/f5passthrew.jpg",
		"testdata/boop-embedded.jpg",
		"testdata/cover.jpg",
	}

	tested := 0
	for _, fx := range fixtures {
		data, err := os.ReadFile(fx)
		if err != nil {
			t.Logf("skip %s: %v", fx, err)
			continue
		}
		tested++

		res, err := Analyze(data)
		if err != nil {
			t.Fatalf("%s: Analyze: %v", fx, err)
		}

		switch res.Verdict {
		case VerdictClean, VerdictStego, VerdictInconclusive:
		default:
			t.Fatalf("%s: invalid Verdict %q", fx, res.Verdict)
		}

		// IsClean iff Clean.
		if got := res.IsClean; got != (res.Verdict == VerdictClean) {
			t.Errorf("%s: IsClean=%v but Verdict=%q", fx, got, res.Verdict)
		}

		// Inconclusive bool mirrors the verdict and carries a reason.
		if res.Inconclusive != (res.Verdict == VerdictInconclusive) {
			t.Errorf("%s: Inconclusive=%v but Verdict=%q", fx, res.Inconclusive, res.Verdict)
		}
		if res.Verdict == VerdictInconclusive && res.InconclusiveReason == "" {
			t.Errorf("%s: inconclusive without a reason", fx)
		}

		// DetectF5 must assert detection ONLY on VerdictStego.
		detected, _, derr := DetectF5(data)
		if derr != nil {
			t.Fatalf("%s: DetectF5: %v", fx, derr)
		}
		if detected != (res.Verdict == VerdictStego) {
			t.Errorf("%s: DetectF5 detected=%v but Verdict=%q (must be detected iff stego)",
				fx, detected, res.Verdict)
		}

		// Detect() must agree with the full result.
		det, derr := Detect(data)
		if derr != nil {
			t.Fatalf("%s: Detect: %v", fx, derr)
		}
		if det.Verdict != res.Verdict {
			t.Errorf("%s: Detect verdict %q != Analyze verdict %q", fx, det.Verdict, res.Verdict)
		}
	}

	if tested == 0 {
		t.Skip("no fixtures available")
	}
}
