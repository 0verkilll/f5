// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import "github.com/0verkilll/f5/fuse"

// The fusion weights, thresholds, gates, and §6 soft-struct-override all live in
// the shared fuse package now, so the CLI and the browser wasm build reach the
// same verdict on the same image (parity by construction). structGateMin is
// aliased here because the scoring guard tests reference it by this name.
const structGateMin = fuse.StructGateMin

// combinedJSON is the unified verdict fusing all detectors. The per-signal
// fields are exposed for transparency and for tuning the weights above.
type combinedJSON struct {
	Verdict     string  `json:"verdict"` // F5_DETECTED | CLEAN | ARTIFACT | SKIP
	Basis       string  `json:"basis"`
	Rationale   string  `json:"rationale"`
	Score       float64 `json:"score"`        // 0-1 fused F5 likelihood
	NeuralP     float64 `json:"neural_p"`     // ensemble p_stego
	BetaConf    float64 `json:"beta_conf"`    // β detection confidence (0 when unreliable)
	StructScore float64 `json:"struct_score"` // structural fingerprint score
}

// combineScore fuses the Fridrich β attack, the structural signatures, and the
// neural ensemble (+ gate) into one tunable F5 likelihood and verdict, delegating
// the actual decision to the shared fuse package. The gate's ARTIFACT / SKIP
// routing overrides the score: a lossy re-save makes F5 statistically unreliable,
// and a too-small image cannot be analysed.
func combineScore(r *DetectResult, neural *neuralJSON) combinedJSON {
	s := fuse.Signals{
		HasSignatures: r.Signatures != nil,
		BetaConf:      betaConfidence(r),
	}
	if r.Signatures != nil {
		s.StructScore = r.Signatures.Score
		s.Baseline = r.Signatures.Baseline
	}
	if neural != nil {
		s.HasNeural = true
		s.NeuralP = neural.PStego
		s.GateVerdict = neural.Verdict
		s.GateScore = neural.GateScore
	}
	fr := fuse.Combine(s)
	return combinedJSON{
		Verdict:     fr.Verdict,
		Basis:       fr.Basis,
		Rationale:   fr.Rationale,
		Score:       fr.Score,
		NeuralP:     fr.NeuralP,
		BetaConf:    fr.BetaConf,
		StructScore: fr.StructScore,
	}
}

// betaConfidence maps the Fridrich β attack to a 0-1 detection confidence via the
// shared fuse helper (0 when β is untrustworthy — high quality / double
// compression / saturated / inconclusive — so the neural detector carries it).
func betaConfidence(r *DetectResult) float64 {
	return fuse.BetaConfidence(r.Beta, r.Reliability == "unreliable", r.Saturated, r.Verdict == "inconclusive", r.Detected)
}
