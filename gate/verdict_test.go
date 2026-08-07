// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

func TestResultVerdict(t *testing.T) {
	if v := (Result{IsStego: true}).Verdict(); v != VerdictF5Detected {
		t.Errorf("stego => %q, want %q", v, VerdictF5Detected)
	}
	if v := (Result{IsStego: false}).Verdict(); v != VerdictClean {
		t.Errorf("clean => %q, want %q", v, VerdictClean)
	}
}
