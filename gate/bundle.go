// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/0verkilll/onnx/tensor"
)

// Bundle is the redesign_v5 detection pipeline: a recompression gate (Stage 1,
// OR-rule) in front of an F5 detector (Stage 2). The detector is either a single
// distilled model (Tier 1, m_student_m) or the full ensemble (Tier 2, mean of
// the luma + calibration + histogram members). Loaded from a directory of ONNX
// files + thresholds.
//
// Tier-1 layout:  detector.onnx
// Tier-2 layout:  detect_luma_{0..}.onnx, detect_cal_{0..}.onnx,
//
//	detect_cooc.onnx + detect_cooc.meta.json
//
// Both layouts:   recompb_{a..e}.onnx, recompdet_sharp.onnx(+ .meta.json),
//
//	recompo_thresholds.json
//
// A Bundle is NOT safe for concurrent use across goroutines (its detectors each
// own an engine pool); construct one per goroutine or guard with a mutex.
type Bundle struct {
	detector   *Detector   // Tier-1 single detector; nil for Tier-2
	detectLuma []*Detector // Tier-2 luma/robust members (single-input)
	detectCal  []*Detector // Tier-2 calibration members (need the cover estimate)
	detectCooc *coocModel  // Tier-2 histogram member (m_cooc_big); nil if absent

	coocGate *coocModel  // Stage-1 cooc gate (m_recompdet_sharp); nil if absent
	gateCNNs []gateModel // Stage-1 recompression-gate CNNs
}

// gateModel is one Stage-1 recompression-gate CNN with its fire threshold.
type gateModel struct {
	det  *Detector
	name string
	thr  float32
}

// NamedScore is one model's raw output, exposed so the scoring system can be
// fine-tuned with full per-model visibility. For gate models Score is p(re-save)
// and Threshold/Fired apply; for detection members Score is p_stego.
type NamedScore struct {
	Name      string  `json:"name"`
	Kind      string  `json:"kind"` // luma|robust|cal|cooc|gate_cnn|gate_cooc
	Score     float64 `json:"score"`
	Threshold float64 `json:"threshold,omitempty"`
	Fired     bool    `json:"fired,omitempty"`
}

// ScanResult is the bundle's per-image verdict, including every model's raw
// score (GateModels + DetectModels) for tuning.
type ScanResult struct {
	Verdict      Verdict
	Reason       string
	GateModels   []NamedScore // every Stage-1 gate model's p(re-save)
	DetectModels []NamedScore // every Stage-2 detection member's p_stego
	PStego       float64      // mean Stage-2 p_stego
	BetaEst      float64
	GateScore    float64 // max Stage-1 re-save score across gate models
	Members      int     // Stage-2 ensemble member count
	Detected     bool
	Gated        bool
}

// LoadBundle loads a bundle directory, auto-detecting Tier-1 (detector.onnx) vs
// Tier-2 (detect_luma_0.onnx present). The gate models are optional (a
// detector-only bundle still scans, without ARTIFACT routing).
func LoadBundle(dir string) (*Bundle, error) {
	files, err := readBundleDir(dir)
	if err != nil {
		return nil, err
	}
	return LoadBundleFromBytes(files)
}

// LoadBundleFromBytes builds a bundle from a name→bytes map (the .onnx / .json
// files keyed by base name). This backs both LoadBundle (from a directory) and
// the binary-embedded bundle (from go:embed).
func LoadBundleFromBytes(files map[string][]byte) (*Bundle, error) {
	b := &Bundle{}

	if has(files, "detect_luma_0.onnx") {
		if err := b.loadEnsemble(files); err != nil {
			return nil, err
		}
	} else {
		det, err := newDetectorFromMap(files, "detector.onnx", WithThreshold(F5T))
		if err != nil {
			return nil, fmt.Errorf("gate: bundle detector: %w", err)
		}
		b.detector = det
	}

	thrBytes, ok := files["recompo_thresholds.json"]
	if !ok {
		return nil, errors.Join(errors.New("gate: bundle missing recompo_thresholds.json"), b.closeAll())
	}
	thr, err := parseGateThresholds(thrBytes)
	if err != nil {
		return nil, errors.Join(err, b.closeAll())
	}
	if err := b.loadGate(files, thr); err != nil {
		return nil, errors.Join(err, b.closeAll())
	}
	return b, nil
}

// loadEnsemble loads the Tier-2 detection members (luma, cal, cooc).
func (b *Bundle) loadEnsemble(files map[string][]byte) error {
	for i := 0; ; i++ {
		name := fmt.Sprintf("detect_luma_%d.onnx", i)
		if !has(files, name) {
			break
		}
		d, err := newDetectorFromMap(files, name, WithThreshold(F5T))
		if err != nil {
			return errors.Join(fmt.Errorf("gate: ensemble luma %d: %w", i, err), b.closeAll())
		}
		b.detectLuma = append(b.detectLuma, d)
	}
	for i := 0; ; i++ {
		name := fmt.Sprintf("detect_cal_%d.onnx", i)
		if !has(files, name) {
			break
		}
		d, err := newDetectorFromMap(files, name, WithThreshold(F5T))
		if err != nil {
			return errors.Join(fmt.Errorf("gate: ensemble cal %d: %w", i, err), b.closeAll())
		}
		b.detectCal = append(b.detectCal, d)
	}
	if has(files, "detect_cooc.onnx") && has(files, "detect_cooc.meta.json") {
		cm, err := newCoocModel(files["detect_cooc.onnx"], files["detect_cooc.meta.json"], F5T)
		if err != nil {
			return errors.Join(fmt.Errorf("gate: ensemble cooc: %w", err), b.closeAll())
		}
		b.detectCooc = cm
	}
	return nil
}

// loadGate loads the Stage-1 recompression gate (CNNs + optional cooc).
func (b *Bundle) loadGate(files map[string][]byte, thr map[string]float32) error {
	for _, x := range []string{"a", "b", "c", "d", "e"} {
		name := "recompb_" + x + ".onnx"
		if !has(files, name) {
			continue
		}
		mn := "m_recompb_" + x
		gd, err := newDetectorFromMap(files, name)
		if err != nil {
			return fmt.Errorf("gate: bundle gate %s: %w", mn, err)
		}
		t, ok := thr[mn]
		if !ok {
			return errors.Join(fmt.Errorf("gate: no threshold for %s", mn), gd.Close())
		}
		b.gateCNNs = append(b.gateCNNs, gateModel{det: gd, name: mn, thr: t})
	}
	if has(files, "recompdet_sharp.onnx") && has(files, "recompdet_sharp.meta.json") {
		t, ok := thr["m_recompdet_sharp"]
		if !ok {
			return errors.New("gate: no threshold for m_recompdet_sharp")
		}
		cm, err := newCoocModel(files["recompdet_sharp.onnx"], files["recompdet_sharp.meta.json"], t)
		if err != nil {
			return fmt.Errorf("gate: bundle cooc gate: %w", err)
		}
		b.coocGate = cm
	}
	return nil
}

// Scan runs the full pipeline on one JPEG. Verdicts: SKIP (too small /
// undecodable), ARTIFACT (a Stage-1 gate model fired), F5_DETECTED (Stage-2
// p_stego ≥ F5T), CLEAN (otherwise).
func (b *Bundle) Scan(jpegData []byte) (ScanResult, error) {
	stego, err := coeffsFromJPEG(jpegData)
	if err != nil {
		if errors.Is(err, ErrInvalidInput) {
			return ScanResult{Verdict: VerdictSkip, Reason: "below 256x256 luma minimum or undecodable"}, nil
		}
		return ScanResult{}, err
	}

	// The crop-4 cover estimate is shared by the cooc gate, the calibration
	// members, and the cooc detection member — build it at most once.
	var cover []int16
	if b.coocGate != nil || len(b.detectCal) > 0 || b.detectCooc != nil {
		cover, err = coverEstimate(jpegData)
		if err != nil {
			// The cover estimate needs 264 px (256 + the 4-px crop margin); an
			// image that decodes but is too small for it is a SKIP, not an error.
			if errors.Is(err, ErrInvalidInput) {
				return ScanResult{Verdict: VerdictSkip, Reason: "below 264px minimum for the cover estimate"}, nil
			}
			return ScanResult{}, fmt.Errorf("gate: cover estimate: %w", err)
		}
	}

	// Build the shared input tensors ONCE. Every single-input model (the
	// luma/robust detectors AND the recompb gate CNNs) takes the identical f5in
	// stream tensor, so building it once and feeding all of them via InferShared
	// avoids ~37 redundant (1,1024,32,32) tensor builds per image. The cal
	// members likewise share one 2-plane tensor.
	var singleT, calT *tensor.Tensor
	var singleWire, calWire string
	if proto := b.singleProto(); proto != nil {
		singleT, err = proto.BuildInputTensor(stego)
		if err != nil {
			return ScanResult{}, fmt.Errorf("gate: build input tensor: %w", err)
		}
		singleWire = proto.Wire()
	}
	if len(b.detectCal) > 0 {
		calT, err = b.detectCal[0].BuildCalTensor(stego, cover)
		if err != nil {
			return ScanResult{}, fmt.Errorf("gate: build cal tensor: %w", err)
		}
		calWire = b.detectCal[0].Wire()
	}

	// Both stages always run so the breakdown is complete for tuning, even when
	// the gate fires (the gate still overrides the verdict).
	gateScores, maxScore, fired, err := b.runGate(stego, cover, singleT, singleWire)
	if err != nil {
		return ScanResult{}, err
	}
	detScores, pStego, betaEst, err := b.runDetect(stego, cover, singleT, singleWire, calT, calWire)
	if err != nil {
		return ScanResult{}, err
	}

	res := ScanResult{
		GateModels:   gateScores,
		DetectModels: detScores,
		PStego:       round3f(pStego),
		BetaEst:      round3f(betaEst),
		GateScore:    round3f(maxScore),
		Members:      len(detScores),
	}
	switch {
	case fired:
		res.Verdict = VerdictArtifact
		res.Gated = true
		res.Reason = fmt.Sprintf("lossy re-save (gate score %.3f); F5 unreliable", maxScore)
	case pStego >= F5T:
		res.Verdict = VerdictF5Detected
		res.Detected = true
		res.Reason = fmt.Sprintf("p_stego=%.3f ≥ %.2f", pStego, F5T)
	default:
		res.Verdict = VerdictClean
		res.Reason = fmt.Sprintf("p_stego=%.3f < %.2f", pStego, F5T)
	}
	return res, nil
}

// singleProto returns a representative single-input model to build the shared
// stream tensor from (any of luma / detector / gate CNN — they share the wire).
func (b *Bundle) singleProto() *Detector {
	switch {
	case len(b.detectLuma) > 0:
		return b.detectLuma[0]
	case b.detector != nil:
		return b.detector
	case len(b.gateCNNs) > 0:
		return b.gateCNNs[0].det
	default:
		return nil
	}
}

// inferOne runs a single-input model on the shared tensor when the wire matches,
// else falls back to building its own input from stego.
func inferOne(d *Detector, stego []int16, shared *tensor.Tensor, wire string) (Result, error) {
	r, ok, err := d.InferShared(shared, wire)
	if err != nil {
		return Result{}, err
	}
	if ok {
		return r, nil
	}
	return d.DetectCoeffs(stego)
}

// runGate evaluates every Stage-1 gate model, returning each one's score, the
// max re-save score, and whether any fired (OR-rule).
func (b *Bundle) runGate(stego, cover []int16, singleT *tensor.Tensor, wire string) (scores []NamedScore, maxScore float64, fired bool, err error) {
	for i := range b.gateCNNs {
		g := &b.gateCNNs[i]
		r, derr := inferOne(g.det, stego, singleT, wire)
		if derr != nil {
			return nil, 0, false, fmt.Errorf("gate: %s: %w", g.name, derr)
		}
		s := float64(r.PStego)
		f := r.PStego >= g.thr
		scores = append(scores, NamedScore{Name: g.name, Kind: "gate_cnn", Score: round3f(s), Threshold: round3f(float64(g.thr)), Fired: f})
		if s > maxScore {
			maxScore = s
		}
		fired = fired || f
	}
	if b.coocGate != nil {
		s, serr := b.coocGate.score(stego, cover)
		if serr != nil {
			return nil, 0, false, fmt.Errorf("gate: cooc: %w", serr)
		}
		f := s >= float64(b.coocGate.thr)
		scores = append(scores, NamedScore{Name: "m_recompdet_sharp", Kind: "gate_cooc", Score: round3f(s), Threshold: round3f(float64(b.coocGate.thr)), Fired: f})
		if s > maxScore {
			maxScore = s
		}
		fired = fired || f
	}
	return scores, maxScore, fired, nil
}

// lumaCoreCount is the number of pure luma detection members; detect_luma_i for
// i >= this are the FP-robust members (v10).
const lumaCoreCount = 5

// runDetect evaluates every Stage-2 detection member, returning each one's
// p_stego, the mean p_stego, and the mean β over the CNN members.
func (b *Bundle) runDetect(stego, cover []int16, singleT *tensor.Tensor, singleWire string, calT *tensor.Tensor, calWire string) (scores []NamedScore, pStego, betaEst float64, err error) {
	if b.detector != nil {
		r, derr := inferOne(b.detector, stego, singleT, singleWire)
		if derr != nil {
			return nil, 0, 0, fmt.Errorf("gate: detector: %w", derr)
		}
		scores = append(scores, NamedScore{Name: "m_student_m", Kind: "luma", Score: round3f(float64(r.PStego))})
		return scores, float64(r.PStego), float64(r.BetaEst), nil
	}

	var sumP, sumBeta float64
	for i, m := range b.detectLuma {
		r, derr := inferOne(m, stego, singleT, singleWire)
		if derr != nil {
			return nil, 0, 0, fmt.Errorf("gate: ensemble luma %d: %w", i, derr)
		}
		kind := "luma"
		if i >= lumaCoreCount {
			kind = "robust"
		}
		scores = append(scores, NamedScore{Name: fmt.Sprintf("detect_luma_%d", i), Kind: kind, Score: round3f(float64(r.PStego))})
		sumP += float64(r.PStego)
		sumBeta += float64(r.BetaEst)
	}
	for i, m := range b.detectCal {
		r, ok, derr := m.InferShared(calT, calWire)
		if derr == nil && !ok {
			r, derr = m.DetectCoeffsCal(stego, cover)
		}
		if derr != nil {
			return nil, 0, 0, fmt.Errorf("gate: ensemble cal %d: %w", i, derr)
		}
		scores = append(scores, NamedScore{Name: fmt.Sprintf("detect_cal_%d", i), Kind: "cal", Score: round3f(float64(r.PStego))})
		sumP += float64(r.PStego)
		sumBeta += float64(r.BetaEst)
	}
	betaMembers := len(scores) // CNN members carry a beta head
	if b.detectCooc != nil {
		p, serr := b.detectCooc.score(stego, cover)
		if serr != nil {
			return nil, 0, 0, fmt.Errorf("gate: ensemble cooc: %w", serr)
		}
		scores = append(scores, NamedScore{Name: "detect_cooc", Kind: "cooc", Score: round3f(p)})
		sumP += p
	}
	if len(scores) == 0 {
		return nil, 0, 0, errors.New("gate: ensemble has no detection members")
	}
	beta := 0.0
	if betaMembers > 0 {
		beta = sumBeta / float64(betaMembers)
	}
	return scores, sumP / float64(len(scores)), beta, nil
}

// NumGateModels reports how many Stage-1 gate models loaded (CNNs + cooc).
func (b *Bundle) NumGateModels() int {
	n := len(b.gateCNNs)
	if b.coocGate != nil {
		n++
	}
	return n
}

// NumDetectModels reports the Stage-2 member count (1 for Tier-1).
func (b *Bundle) NumDetectModels() int {
	if b.detector != nil {
		return 1
	}
	n := len(b.detectLuma) + len(b.detectCal)
	if b.detectCooc != nil {
		n++
	}
	return n
}

// Tier reports the detection tier: "Tier-1" (single distilled detector),
// "Tier-2" (9-member best-detection ensemble), or "v10" (33-member ensemble).
func (b *Bundle) Tier() string {
	switch {
	case b.detector != nil:
		return "Tier-1"
	case len(b.detectLuma) > 5:
		return "v10"
	default:
		return "Tier-2"
	}
}

// Close releases every model in the bundle.
func (b *Bundle) Close() error { return b.closeAll() }

// closeAll closes every loaded model and returns the joined error. Safe on a
// partially-built bundle.
func (b *Bundle) closeAll() error {
	var errs []error
	if b.detector != nil {
		errs = append(errs, b.detector.Close())
	}
	for _, m := range b.detectLuma {
		errs = append(errs, m.Close())
	}
	for _, m := range b.detectCal {
		errs = append(errs, m.Close())
	}
	if b.detectCooc != nil {
		errs = append(errs, b.detectCooc.close())
	}
	for i := range b.gateCNNs {
		errs = append(errs, b.gateCNNs[i].det.Close())
	}
	if b.coocGate != nil {
		errs = append(errs, b.coocGate.close())
	}
	return errors.Join(errs...)
}

// parseGateThresholds parses the per-model OR-rule fire thresholds JSON.
func parseGateThresholds(data []byte) (map[string]float32, error) {
	var raw map[string]float64
	if jerr := json.Unmarshal(data, &raw); jerr != nil {
		return nil, fmt.Errorf("gate: parse thresholds: %w", jerr)
	}
	out := make(map[string]float32, len(raw))
	for k, v := range raw {
		out[k] = float32(v)
	}
	return out, nil
}

// readBundleDir reads every .onnx / .json file in dir into a name→bytes map.
func readBundleDir(dir string) (map[string][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("gate: read bundle dir: %w", err)
	}
	files := make(map[string][]byte)
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || (!strings.HasSuffix(n, ".onnx") && !strings.HasSuffix(n, ".json")) {
			continue
		}
		data, rerr := os.ReadFile(filepath.Join(dir, n)) //nolint:gosec // operator-supplied bundle dir
		if rerr != nil {
			return nil, fmt.Errorf("gate: read %s: %w", n, rerr)
		}
		files[n] = data
	}
	return files, nil
}

func has(files map[string][]byte, name string) bool { _, ok := files[name]; return ok }

func newDetectorFromMap(files map[string][]byte, name string, opts ...Option) (*Detector, error) {
	data, ok := files[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrWeightFileMissing, name)
	}
	return NewDetectorFromBytes(data, opts...)
}

// round3f rounds to 3 decimals with the same semantics as cmd/f5's round3
// (math.Round — round-half-away-from-zero), so the two helpers agree on negatives
// and exact .5 ties.
func round3f(v float64) float64 {
	return math.Round(v*1000) / 1000
}
