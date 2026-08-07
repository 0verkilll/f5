// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"strings"
	"testing"

	"github.com/0verkilll/f5/detect"
)

// stegoNeural builds a neural result at the given p_stego that, ungated, would
// force F5_DETECTED (0.95 * p ≥ 0.59 for p ≥ 0.62).
func stegoNeural(p float64) *neuralJSON {
	return &neuralJSON{Verdict: "F5_DETECTED", PStego: p, Detected: true}
}

// TestCombineScoreStructGate verifies the structural-plausibility gate and its
// §6 soft override. A frame lacking the f5.jar/PixelKnot fingerprint (low struct)
// is normally ruled CLEAN even when the neural detector is certain — EXCEPT a
// frame (baseline OR progressive) whose neural p_stego clears structOverrideNeural,
// which is the encoder-invariant v7 detection of non-f5.jar F5 (mozjpeg/Apple).
// Progressive was previously vetoed; the v7 retrain lowered its clean ceiling
// below the override bar, so it is now admitted on the same neural-confidence rule.
func TestCombineScoreStructGate(t *testing.T) {
	tests := []struct {
		name        string
		want        string
		structScore float64
		neuralP     float64
		baseline    bool
	}{
		// High-struct (f5.jar fingerprint) → normal neuralFloor path.
		{"baseline_high_struct_detected", "F5_DETECTED", 1.00, 0.99, true},
		{"baseline_at_gate_detected", "F5_DETECTED", 0.50, 0.99, true},
		{"progressive_high_struct_detected", "F5_DETECTED", 1.00, 0.99, false},
		// Low-struct baseline: neural ≥ 0.71 but below the 0.95 override bar is now
		// surfaced as SUSPECTED (was a flat CLEAN); at/above the bar it overrides to
		// F5_DETECTED.
		{"baseline_low_struct_mid_neural_suspected", "SUSPECTED", 0.25, 0.80, true},
		{"baseline_low_struct_just_below_override_suspected", "SUSPECTED", 0.25, 0.94, true},
		{"baseline_low_struct_override_detected", "F5_DETECTED", 0.25, 0.96, true},
		{"baseline_just_below_gate_override", "F5_DETECTED", 0.49, 0.99, true},
		// Low-struct PROGRESSIVE: overridden only at/above the HIGHER progressive bar
		// (0.97); between the suspect bar and the override bar it is SUSPECTED.
		{"progressive_low_struct_high_neural_override_detected", "F5_DETECTED", 0.25, 0.99, false},
		{"progressive_low_struct_between_bars_suspected", "SUSPECTED", 0.25, 0.96, false},
		{"progressive_low_struct_mid_neural_suspected", "SUSPECTED", 0.25, 0.80, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &DetectResult{
				Signatures: &detect.SignatureReport{
					Subsampling: "4:2:0", Score: tc.structScore, Baseline: tc.baseline,
				},
			}
			v := combineScore(r, stegoNeural(tc.neuralP))
			if v.Verdict != tc.want {
				t.Fatalf("verdict = %q, want %q (rationale: %q)", v.Verdict, tc.want, v.Rationale)
			}
			// A struct-vetoed CLEAN explains the missing fingerprint; an overridden
			// detection explains it is non-standard F5.
			if tc.want == "CLEAN" && tc.structScore < structGateMin && !strings.Contains(v.Rationale, "fingerprint") {
				t.Errorf("ruled-out rationale should explain the missing fingerprint, got %q", v.Rationale)
			}
			if tc.want == "F5_DETECTED" && tc.structScore < structGateMin && !strings.Contains(v.Rationale, "non-standard") {
				t.Errorf("override rationale should flag non-standard F5, got %q", v.Rationale)
			}
			// A SUSPECTED frame is a positive-but-unconfirmed neural signal.
			if tc.want == "SUSPECTED" && !strings.Contains(v.Rationale, "UNCONFIRMED") {
				t.Errorf("suspected rationale should mark it UNCONFIRMED, got %q", v.Rationale)
			}
		})
	}
}

// TestCombineScoreNeuralFloorGuard verifies that a neural p_stego below the
// neuralFloor (0.65) does not promote to F5_DETECTED even though 0.95 * p ≥ 0.59
// would cross the fusion cut, while a p at/above the floor detects. A high-
// structure frame isolates this guard from the subsampling and struct gates.
func TestCombineScoreNeuralFloorGuard(t *testing.T) {
	hiStruct := &detect.SignatureReport{Subsampling: "4:2:0", Score: 1.0, Baseline: false}

	// Below the floor (0.95*0.63=0.5985 ≥ 0.59 would otherwise fire) → CLEAN.
	clean := combineScore(&DetectResult{Signatures: hiStruct},
		&neuralJSON{Verdict: "CLEAN", PStego: 0.63, Detected: false})
	if clean.Verdict != "CLEAN" {
		t.Errorf("p=0.63 (<floor): verdict = %q, want CLEAN (rationale: %q)", clean.Verdict, clean.Rationale)
	}
	if !strings.Contains(clean.Rationale, "floor") {
		t.Errorf("guard rationale should mention the neural floor, got %q", clean.Rationale)
	}

	// At/above the floor → detection stands.
	det := combineScore(&DetectResult{Signatures: hiStruct},
		&neuralJSON{Verdict: "F5_DETECTED", PStego: 0.70, Detected: true})
	if det.Verdict != "F5_DETECTED" {
		t.Errorf("p=0.70 (≥floor): verdict = %q, want F5_DETECTED (rationale: %q)", det.Verdict, det.Rationale)
	}
}
