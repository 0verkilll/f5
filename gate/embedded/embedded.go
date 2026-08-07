// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package embedded ships the redesign_v5 detection models inside the binary
// (compiled in with the standard library's embed package), so the full pipeline
// runs turnkey with no external files. Weights are stored in fp16 (half the size
// of fp32, negligible inference impact — the pure-Go onnx engine reads FLOAT16
// initializers natively); see scripts/build_embedded.sh + scripts/quantize_fp16.py.
//
// It is an OPT-IN subpackage: importing it links ~50 MB of model bytes, so only
// callers that want the embedded models pay that weight — the core gate package
// and every light f5 path stay model-free.
//
// Two pipelines:
//   - NewBundle()       Tier-1: distilled m_enc student detector + recompression gate
//   - NewTier2Bundle()  Tier-2: 4-member m_enc5 luma ensemble + the same gate
package embedded

import (
	"embed"
	"fmt"

	"github.com/0verkilll/f5/gate"
)

// modelsFS holds the embedded fp16 ONNX models + thresholds/meta JSON.
//
//go:embed models
var modelsFS embed.FS

// gateNames are the Stage-1 recompression-gate files shared by both tiers.
var gateNames = []string{
	"recompb_a.onnx", "recompb_b.onnx", "recompb_c.onnx", "recompb_d.onnx", "recompb_e.onnx",
	"recompdet_sharp.onnx", "recompdet_sharp.meta.json", "recompo_thresholds.json",
}

// encLumaCount is the number of m_enc5 detection members (detect_luma_0..3).
// These encoder- and cover-invariant luma CNNs replaced the old 29-luma + 3-cal +
// 1-cooc set: they are luma-only and outperform the full old ensemble (news-cover
// recall 17%→79%, no regression on standard f5.jar), and mixing the old
// different-distribution members back in only dilutes them. Both the Tier-2 and
// v10 CLI tiers map to this same 4-member ensemble.
const encLumaCount = 4

// lumaNames returns detect_luma_0.onnx .. detect_luma_{n-1}.onnx.
func lumaNames(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("detect_luma_%d.onnx", i)
	}
	return out
}

func readModel(name string) ([]byte, error) { return modelsFS.ReadFile("models/" + name) }

// Available reports whether real models were embedded at build time.
func Available() bool {
	b, err := readModel("detector.onnx")
	return err == nil && len(b) > 0
}

// ModelBytes returns the embedded Tier-1 detector (m_student_m) ONNX bytes, or
// nil if none was embedded.
func ModelBytes() []byte {
	b, err := readModel("detector.onnx")
	if err != nil {
		return nil
	}
	return b
}

// NewDetector constructs the Tier-1 single detector (m_student_m) from the
// embedded bytes, defaulting to gate.F5T (0.71). Returns gate.ErrWeightFileMissing
// when no model was embedded.
func NewDetector(opts ...gate.Option) (*gate.Detector, error) {
	b, err := readModel("detector.onnx")
	if err != nil || len(b) == 0 {
		return nil, fmt.Errorf("%w: embedded detector", gate.ErrWeightFileMissing)
	}
	all := make([]gate.Option, 0, len(opts)+1)
	all = append(all, gate.WithThreshold(gate.F5T))
	all = append(all, opts...)
	return gate.NewDetectorFromBytes(b, all...)
}

// NewBundle constructs the embedded Tier-1 2-stage pipeline (m_student_m
// detector + recompression gate) — no external files.
func NewBundle() (*gate.Bundle, error) {
	files, err := bundleFiles(append([]string{"detector.onnx"}, gateNames...))
	if err != nil {
		return nil, err
	}
	return gate.LoadBundleFromBytes(files)
}

// NewTier2Bundle constructs the embedded Tier-2 2-stage pipeline: the 4-member
// m_enc5 luma ensemble + the recompression gate. This is the best DETECTION
// ensemble — encoder/cover-invariant (news-cover recall 79%) with no regression
// on standard f5.jar.
func NewTier2Bundle() (*gate.Bundle, error) { return newEnsemble(encLumaCount) }

// NewV10Bundle maps the v10 CLI tier onto the same 4-member m_enc5 ensemble as
// Tier-2 — the old 33-member set it named was superseded (and removed). Kept as a
// distinct constructor so `-tier v10` callers keep working.
func NewV10Bundle() (*gate.Bundle, error) { return newEnsemble(encLumaCount) }

// fastGateNames are the gate CNNs + thresholds WITHOUT the cooc gate (which
// needs the crop-4 cover estimate / a JPEG re-encode).
var fastGateNames = []string{
	"recompb_a.onnx", "recompb_b.onnx", "recompb_c.onnx", "recompb_d.onnx", "recompb_e.onnx",
	"recompo_thresholds.json",
}

// NewFastBundle constructs the FASTEST pipeline: the single distilled detector
// (m_student_m) + the 5 recompb gate CNNs — 6 small inferences, NO calibration/
// cooc members (so no crop-4 cover estimate / JPEG re-encode per image). The
// inference COUNT is the per-image bottleneck, so this is the throughput choice
// for first-pass triage of large corpora; re-scan its hits at a higher tier.
func NewFastBundle() (*gate.Bundle, error) {
	names := append([]string{"detector.onnx"}, fastGateNames...)
	files, err := bundleFiles(names)
	if err != nil {
		return nil, err
	}
	return gate.LoadBundleFromBytes(files)
}

// newEnsemble builds an embedded ensemble bundle with the given number of
// single-input luma members plus the recompression gate. The m_enc5 members are
// luma-only, so there are no cal/cooc members to load.
func newEnsemble(nLuma int) (*gate.Bundle, error) {
	names := append(lumaNames(nLuma), gateNames...)
	files, err := bundleFiles(names)
	if err != nil {
		return nil, err
	}
	return gate.LoadBundleFromBytes(files)
}

// bundleFiles reads the named embedded models into a name→bytes map for
// gate.LoadBundleFromBytes.
func bundleFiles(names []string) (map[string][]byte, error) {
	if !Available() {
		return nil, fmt.Errorf("%w: no embedded models", gate.ErrWeightFileMissing)
	}
	files := make(map[string][]byte, len(names))
	for _, n := range names {
		b, err := readModel(n)
		if err != nil {
			return nil, fmt.Errorf("embedded: read %s: %w", n, err)
		}
		files[n] = b
	}
	return files, nil
}
