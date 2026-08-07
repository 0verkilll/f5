// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import "testing"

func TestEnsembleFromEmptyDirUnavailable(t *testing.T) {
	e, err := NewEnsembleDetectorFromDir("")
	if err != nil {
		t.Fatalf("empty dir: %v", err)
	}
	if e.Available {
		t.Fatal("empty dir should yield Available=false")
	}
	// DetectJPEG on an unavailable ensemble is a no-op, not an error.
	r, err := e.DetectJPEG([]byte("ignored"))
	if err != nil || r.Available {
		t.Fatalf("unavailable DetectJPEG => (%v, %v), want (Available=false, nil)", r.Available, err)
	}
}

func TestEnsembleFromDirNoMembers(t *testing.T) {
	// A directory with no member_N.onnx files resolves to no paths => unavailable.
	e, err := NewEnsembleDetectorFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	if e.Available || e.NumMembers() != 0 {
		t.Fatalf("want unavailable/0 members, got available=%v n=%d", e.Available, e.NumMembers())
	}
}

func TestEnsembleFromBytesEmpty(t *testing.T) {
	e, err := NewEnsembleDetectorFromBytes(nil)
	if err != nil || e.Available {
		t.Fatalf("nil members => (%v, available=%v), want (nil, false)", err, e.Available)
	}
}

func TestApplyThresholdOpts(t *testing.T) {
	if got := applyThresholdOpts(nil); got != DefaultThreshold {
		t.Errorf("no opts => %v, want %v", got, DefaultThreshold)
	}
	if got := applyThresholdOpts([]Option{WithThreshold(0.7)}); got != 0.7 {
		t.Errorf("WithThreshold(0.7) => %v, want 0.7", got)
	}
}
