// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package fuse

import (
	"strings"
	"testing"
)

// TestCombine exercises every decision branch of the fusion so the CLI and the
// wasm build (which both call Combine) are pinned to the same verdicts.
func TestCombine(t *testing.T) {
	// hi is a high (f5.jar-fingerprint) structural score; lo is a laundered re-save.
	const hi, lo = 1.0, 0.20
	cases := []struct {
		name         string
		wantVerdict  string
		wantBasis    string
		rationaleHas string
		in           Signals
	}{
		{
			name:        "gate ARTIFACT routes regardless of score",
			in:          Signals{HasSignatures: true, StructScore: hi, HasNeural: true, NeuralP: 0.99, GateVerdict: GateArtifact, GateScore: 0.9},
			wantVerdict: "ARTIFACT", wantBasis: "gate", rationaleHas: "recompression gate",
		},
		{
			name:        "gate SKIP",
			in:          Signals{HasSignatures: true, StructScore: hi, HasNeural: true, NeuralP: 0.99, GateVerdict: GateSkip},
			wantVerdict: "SKIP", wantBasis: "gate",
		},
		{
			name:        "standard f5.jar carrier: hi struct + hot neural",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: hi, HasNeural: true, NeuralP: 0.99},
			wantVerdict: "F5_DETECTED", wantBasis: "combined", rationaleHas: "fused score",
		},
		{
			// neuralP 0.63 → score 0.5985 ≥ 0.59 but < NeuralFloor 0.65 ⇒ CLEAN.
			name:        "neural-floor guard tempers a low-confidence neural",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: hi, HasNeural: true, NeuralP: 0.63},
			wantVerdict: "CLEAN", wantBasis: "combined", rationaleHas: "floor",
		},
		{
			// low struct, neural ≥ 0.71 but below the override bar ⇒ SUSPECTED (was CLEAN).
			name:        "low-struct neural positive below override ⇒ SUSPECTED",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: lo, HasNeural: true, NeuralP: 0.80},
			wantVerdict: "SUSPECTED", wantBasis: "combined", rationaleHas: "UNCONFIRMED",
		},
		{
			// low struct, neural below SuspectNeural (0.71) ⇒ still flat CLEAN.
			name:        "low-struct weak neural ⇒ CLEAN (below suspect bar)",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: lo, HasNeural: true, NeuralP: 0.66},
			wantVerdict: "CLEAN", wantBasis: "combined", rationaleHas: "no f5.jar/PixelKnot fingerprint",
		},
		{
			// §6 override: low struct but neural ≥ 0.95 (baseline) ⇒ non-standard F5.
			name:        "soft-struct override admits non-standard F5 (baseline)",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: lo, HasNeural: true, NeuralP: 0.96},
			wantVerdict: "F5_DETECTED", wantBasis: "combined", rationaleHas: "non-standard",
		},
		{
			// progressive needs the HIGHER bar (0.97); 0.96 doesn't override, but it's
			// well above SuspectNeural ⇒ SUSPECTED (not a flat CLEAN).
			name:        "progressive 0.96 below override bar ⇒ SUSPECTED",
			in:          Signals{HasSignatures: true, Baseline: false, StructScore: lo, HasNeural: true, NeuralP: 0.96},
			wantVerdict: "SUSPECTED", wantBasis: "combined", rationaleHas: "UNCONFIRMED",
		},
		{
			name:        "progressive override admits at 0.98",
			in:          Signals{HasSignatures: true, Baseline: false, StructScore: lo, HasNeural: true, NeuralP: 0.98},
			wantVerdict: "F5_DETECTED", wantBasis: "combined", rationaleHas: "non-standard",
		},
		{
			// β-only path (no neural): reliable β with the f5.jar fingerprint ⇒ F5.
			name:        "beta-only with fingerprint detects",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: hi, BetaConf: 1.0},
			wantVerdict: "F5_DETECTED", wantBasis: "combined",
		},
		{
			// β-only path on a low-struct frame: no neural to trip the override ⇒ CLEAN.
			name:        "beta-only on low-struct is vetoed",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: lo, BetaConf: 1.0},
			wantVerdict: "CLEAN", wantBasis: "combined",
		},
		{
			name:        "clean: cold neural, no beta",
			in:          Signals{HasSignatures: true, Baseline: true, StructScore: hi, HasNeural: true, NeuralP: 0.02},
			wantVerdict: "CLEAN", wantBasis: "combined",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Combine(tc.in)
			if got.Verdict != tc.wantVerdict {
				t.Errorf("verdict = %q, want %q (rationale: %s)", got.Verdict, tc.wantVerdict, got.Rationale)
			}
			if tc.wantBasis != "" && got.Basis != tc.wantBasis {
				t.Errorf("basis = %q, want %q", got.Basis, tc.wantBasis)
			}
			if tc.rationaleHas != "" && !strings.Contains(got.Rationale, tc.rationaleHas) {
				t.Errorf("rationale %q does not contain %q", got.Rationale, tc.rationaleHas)
			}
		})
	}
}

func TestBetaConfidence(t *testing.T) {
	cases := []struct {
		name                                       string
		beta                                       float64
		unreliable, saturated, inconclusive, detec bool
		want                                       float64
	}{
		{"reliable full scale", 0.20, false, false, false, true, 1.0},
		{"reliable half scale", 0.10, false, false, false, true, 0.5},
		{"over full scale clamps", 0.40, false, false, false, true, 1.0},
		{"unreliable → 0", 0.20, true, false, false, true, 0},
		{"saturated → 0", 0.20, false, true, false, true, 0},
		{"inconclusive → 0", 0.20, false, false, true, true, 0},
		{"not detected → 0", 0.20, false, false, false, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := BetaConfidence(tc.beta, tc.unreliable, tc.saturated, tc.inconclusive, tc.detec)
			if got != tc.want {
				t.Errorf("BetaConfidence = %v, want %v", got, tc.want)
			}
		})
	}
}
