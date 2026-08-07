// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/0verkilll/onnx/engine"
	"github.com/0verkilll/onnx/tensor"
)

// DefaultThreshold is the conventional P(stego) cutoff for the binary verdict —
// the BALANCED-benchmark operating point (50/50 clean:stego). It is the WRONG
// point for real-world use, where almost every image is clean and any
// false-positive rate dominates — see SingleModelThreshold / DeploymentThreshold.
const DefaultThreshold = 0.5

// DeploymentThreshold is the high-precision P(stego) cutoff for the multi-member
// ensemble, where the base rate of F5 stego is ~0% and false positives must be
// rare. At 0.6 the clean false-positive rate is ~1.7% (COCO) / ~0% (web) while
// heavy-embed recall holds. It applies to the ENSEMBLE; a single model is not
// calibrated enough for any safe threshold (see SingleModelThreshold).
const DeploymentThreshold = 0.6

// F5T is the redesign_v5 detection operating point (m_student_m / the v6
// ensemble): p_stego ≥ this ⇒ F5_DETECTED, calibrated to a 1% false-positive
// rate. It is the Stage-2 threshold of the 2-stage bundle pipeline.
const F5T = 0.71

// SingleModelThreshold is the operating cutoff for the embedded single model —
// the soft-label-distilled student, which IS calibrated. Measured on real clean
// images: clean p_stego peaks ≈0.61, so at 0.58 the false-positive rate is ~0.5%
// (COCO) / ~3% (web) while recall(β>0.1) holds ≈0.75. This single model is
// embeddable on every platform (incl. WASM).
const SingleModelThreshold = 0.58

// modelInputName is the legacy graph input name — a flat (B, 65536) int16
// tensor whose in-graph Cast + Clip + Reshape + Transpose nodes do the rest.
const modelInputName = "coeffs_int16"

// onehotInputPrefix is the prefix the v5nd exporter applies to the graph input
// name for the one-hot wire layout — e.g. "onehot_T4_c576" for T=4 (576 input
// channels). The exporter pins the T value in the name so the Go preprocessor
// can recover it without a separate manifest.
const onehotInputPrefix = "onehot_T"

// f5inInputPrefix marks the multi-stream wire emitted by the v44 exporter —
// e.g. "f5in_T4_m15_c1088". The name pins T (one-hot clip range), a stream
// bitmask m, and the total channel count c. The bitmask selects which
// deterministic layer-0 streams the Go preprocessor concatenates (onehot is
// always present): bit0 onehot, bit1 is1, bit2 hist, bit3 sca. Every stream is
// a pure function of the rounded coefficients, so the engine never has to
// implement OneHot / Round / AvgPool over the input.
const f5inInputPrefix = "f5in_T"

// Stream bitmask bits and channel widths (T=4). Must match the exporter.
const (
	streamOnehot = 1 << iota // always set
	streamIs1
	streamHist
	streamSca
	streamLogmag // per-frequency signed log-magnitude (high-Q tail; redesign_v5)
	streamCal    // doubles every stream with a crop-4 cover-estimate copy (calibration models)
)

const (
	is1Channels    = 128 // 2 * 64
	histChannels   = 256 // 4 * 64
	scaChannels    = 128 // 2 * 64
	logmagChannels = 64  // 1 * 64 (one signed-log value per frequency)
)

// Sentinel errors so callers can match on errors.Is.
var (
	// ErrWeightFileMissing is returned by NewDetector when the path it is asked
	// to load does not exist, or by NewDetectorFromBytes when given empty bytes.
	ErrWeightFileMissing = errors.New("gate: weight file not found")
	// ErrInvalidInput is returned by DetectJPEG / DetectCoeffs when the input
	// cannot be decoded into a 256x256-luma-minimum baseline JPEG, or when the
	// loaded graph's input name is unrecognised.
	ErrInvalidInput = errors.New("gate: invalid JPEG input")
	// ErrModelOutput is returned when the engine produced no value for the
	// expected output name — typically a sign the .onnx was exported without the
	// trained detect / beta heads.
	ErrModelOutput = errors.New("gate: model produced no detect / beta output")
)

// Result is the per-image verdict the detector emits. PStego is the posterior
// probability from the trained detect head. BetaEst is the F5 modification-rate
// estimate from the beta head (only meaningful when PStego is high). IsStego is
// the threshold-applied binary call.
type Result struct {
	PStego    float32
	BetaEst   float32
	IsStego   bool
	Threshold float32
}

// Detector is a reusable inference handle owning one ONNX engine. Construction
// is the expensive step (parses + tensor-loads the weights); per-image
// inference thereafter is cheap.
//
// Detector is NOT safe for concurrent use across goroutines — the underlying
// engine pool would race. Guard with a sync.Mutex or construct one Detector per
// goroutine.
type Detector struct {
	eng *engine.Engine

	// inputName is the graph input the engine expects. We probe
	// engine.InputNames() at construction so the same Detector source handles
	// the legacy flat-int16 wire, the v5nd one-hot wire, and the v44
	// multi-stream wire without a code branch at the caller.
	inputName string

	// onehotT is the OneHot encoder's T (clip range +/-T) parsed from the input
	// name. Zero for the legacy flat-int16 wire; positive for one-hot / f5in.
	onehotT int

	// onehotChannels is the channel count of the model input tensor —
	// 64*(2T+1) for the single one-hot wire, or the full multi-stream channel
	// count for the f5in wire.
	onehotChannels int

	// streamMask selects the layer-0 streams the f5in wire concatenates. Zero
	// means the legacy single-stream onehot wire (or flat-int16 when onehotT==0).
	streamMask int

	threshold float32

	// useCal is set when streamMask has streamCal: the model is a calibration
	// member that takes a second stream copy from the crop-4 cover estimate, so
	// it must be run via DetectCoeffsCal rather than DetectCoeffs.
	useCal bool
}

// NeedsCover reports whether this model is a calibration member that requires
// the crop-4 cover estimate (run it via DetectCoeffsCal, not DetectCoeffs).
func (d *Detector) NeedsCover() bool { return d.useCal }

// Option configures a Detector at construction time.
type Option func(*Detector)

// WithThreshold sets the P(stego) cutoff for IsStego. Values outside [0, 1] are
// clamped.
func WithThreshold(thr float32) Option {
	return func(d *Detector) {
		switch {
		case thr < 0:
			d.threshold = 0
		case thr > 1:
			d.threshold = 1
		default:
			d.threshold = thr
		}
	}
}

// NewDetector loads an .onnx model file and returns a ready Detector. The file
// is read in full at construction; subsequent inferences do not touch disk.
// Distinguish "wrong path" from "wrong content" with
// errors.Is(err, ErrWeightFileMissing).
func NewDetector(onnxPath string, opts ...Option) (*Detector, error) {
	info, err := os.Stat(onnxPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %q", ErrWeightFileMissing, onnxPath)
		}
		return nil, fmt.Errorf("gate: stat %q: %w", onnxPath, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %q is not a regular file", ErrWeightFileMissing, onnxPath)
	}
	eng, err := engine.New(onnxPath)
	if err != nil {
		return nil, fmt.Errorf("gate: engine.New: %w", err)
	}
	return newFromEngine(eng, opts...)
}

// NewDetectorFromBytes mirrors NewDetector but loads from an in-memory .onnx
// byte slice — used by the //go:embed path where the model ships inside the
// binary. No temporary file is written.
func NewDetectorFromBytes(onnxBytes []byte, opts ...Option) (*Detector, error) {
	if len(onnxBytes) == 0 {
		return nil, fmt.Errorf("%w: empty ONNX bytes", ErrWeightFileMissing)
	}
	eng, err := engine.NewFromBytes(onnxBytes)
	if err != nil {
		return nil, fmt.Errorf("gate: engine.NewFromBytes: %w", err)
	}
	return newFromEngine(eng, opts...)
}

// newFromEngine wires a loaded engine into a Detector, resolving the input wire
// and applying options. It closes the engine on any resolution failure.
func newFromEngine(eng *engine.Engine, opts ...Option) (*Detector, error) {
	d := &Detector{eng: eng, threshold: DefaultThreshold}
	if err := d.resolveInput(); err != nil {
		return nil, errors.Join(err, eng.Close())
	}
	for _, opt := range opts {
		opt(d)
	}
	return d, nil
}

// Close releases the engine's CPU provider resources. After Close the Detector
// must not be used.
func (d *Detector) Close() error { return d.eng.Close() }

// resolveInput inspects the loaded graph's input names and picks the matching
// preprocessor.
func (d *Detector) resolveInput() error {
	names := d.eng.InputNames()
	if len(names) != 1 {
		return fmt.Errorf("%w: expected exactly one graph input, got %d (%v)",
			ErrInvalidInput, len(names), names)
	}
	name := names[0]
	d.inputName = name
	if name == modelInputName {
		return nil // legacy flat-int16 wire
	}
	if strings.HasPrefix(name, f5inInputPrefix) {
		return d.resolveF5InInput(name)
	}
	if !strings.HasPrefix(name, onehotInputPrefix) {
		return fmt.Errorf("%w: unrecognised graph input name %q (expected %q, %q* or %q*)",
			ErrInvalidInput, name, modelInputName, onehotInputPrefix, f5inInputPrefix)
	}
	// Parse T from "onehot_T<N>_c<C>".
	rest := name[len(onehotInputPrefix):]
	uIdx := strings.IndexByte(rest, '_')
	if uIdx <= 0 {
		return fmt.Errorf("%w: malformed onehot input name %q (missing _c marker)",
			ErrInvalidInput, name)
	}
	tStr := rest[:uIdx]
	tVal, err := strconv.Atoi(tStr)
	if err != nil || tVal < 1 {
		return fmt.Errorf("%w: malformed onehot input name %q (bad T %q): %w",
			ErrInvalidInput, name, tStr, err)
	}
	d.onehotT = tVal
	d.onehotChannels = 64 * (2*tVal + 1)
	return nil
}

// resolveF5InInput parses a multi-stream wire name "f5in_T<T>_m<MASK>_c<C>" and
// records T, the stream bitmask, and the channel count, verifying C is
// consistent with (T, MASK).
func (d *Detector) resolveF5InInput(name string) error {
	rest := name[len(f5inInputPrefix):] // "<T>_m<MASK>_c<C>"
	var tVal, mask, channels int
	if _, err := fmt.Sscanf(rest, "%d_m%d_c%d", &tVal, &mask, &channels); err != nil {
		return fmt.Errorf("%w: malformed f5in input name %q: %w", ErrInvalidInput, name, err)
	}
	if tVal < 1 {
		return fmt.Errorf("%w: f5in input %q has bad T %d", ErrInvalidInput, name, tVal)
	}
	if mask&streamOnehot == 0 {
		return fmt.Errorf("%w: f5in input %q mask %d missing the mandatory onehot bit",
			ErrInvalidInput, name, mask)
	}
	want := expectedF5InChannels(tVal, mask)
	if channels != want {
		return fmt.Errorf("%w: f5in input %q declares c%d but mask %d at T%d implies %d channels",
			ErrInvalidInput, name, channels, mask, tVal, want)
	}
	d.onehotT = tVal
	d.streamMask = mask
	d.onehotChannels = channels
	d.useCal = mask&streamCal != 0
	return nil
}

// expectedF5InChannels returns the concatenated channel count for the given
// one-hot T and stream bitmask. onehot is always included; streamCal doubles
// the total (a second copy of every stream from the cover estimate).
func expectedF5InChannels(t, mask int) int {
	c := 64 * (2*t + 1)
	if mask&streamIs1 != 0 {
		c += is1Channels
	}
	if mask&streamHist != 0 {
		c += histChannels
	}
	if mask&streamSca != 0 {
		c += scaChannels
	}
	if mask&streamLogmag != 0 {
		c += logmagChannels
	}
	if mask&streamCal != 0 {
		c *= 2
	}
	return c
}

// DetectJPEG classifies one JPEG. data is the raw JPEG bytes (any size with
// luminance ≥ 256x256; only the top-left 256x256 block grid is used).
// Progressive inputs are losslessly transcoded to baseline first.
func (d *Detector) DetectJPEG(data []byte) (Result, error) {
	coeffs, err := coeffsFromJPEG(data)
	if err != nil {
		return Result{}, err
	}
	return d.DetectCoeffs(coeffs)
}

// coeffsFromJPEG decodes a JPEG and extracts its 65,536-element int16 luma DCT
// coefficient grid. It is shared by DetectJPEG and the EnsembleDetector, which
// decodes once and fans the coefficients out to every member.
func coeffsFromJPEG(data []byte) ([]int16, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: empty bytes", ErrInvalidInput)
	}
	data, err := normalizeToBaseline(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	raw, err := decodeCoeffs(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	coeffs, err := extractGrid(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	return coeffs, nil
}

// DetectCoeffs is the lower-level entry point: classify from an already-
// extracted 65,536-element int16 DCT coefficient grid. Calibration models
// (NeedsCover) reject this path — use DetectCoeffsCal.
func (d *Detector) DetectCoeffs(coeffs []int16) (Result, error) {
	if d.useCal {
		return Result{}, fmt.Errorf("%w: calibration model needs a cover estimate (use DetectCoeffsCal)", ErrInvalidInput)
	}
	if len(coeffs) != NCoeffs {
		return Result{}, fmt.Errorf("%w: coeff grid has %d entries, expected %d",
			ErrInvalidInput, len(coeffs), NCoeffs)
	}
	inT, err := d.buildInputTensor(coeffs)
	if err != nil {
		return Result{}, err
	}
	return d.runInference(inT)
}

// Wire returns this model's graph input name (e.g. "f5in_T5_m27_c1024"). Models
// with the same wire take an identical input tensor, so an ensemble can build it
// once and share it.
func (d *Detector) Wire() string { return d.inputName }

// InferShared runs the model on a PRE-BUILT input tensor when that tensor's wire
// matches this model, so identical-wire ensemble members share one tensor build.
// Returns ok=false when the wire differs (the caller builds per-model). The
// engine treats the input as read-only, so reuse across members is safe.
func (d *Detector) InferShared(inT *tensor.Tensor, wire string) (res Result, ok bool, err error) {
	if inT == nil || d.inputName != wire {
		return Result{}, false, nil
	}
	r, rerr := d.runInference(inT)
	return r, true, rerr
}

// BuildInputTensor exposes the stream-tensor builder so a bundle can build the
// shared single-plane tensor once (from a representative model) and feed it to
// every same-wire member via InferShared.
func (d *Detector) BuildInputTensor(coeffs []int16) (*tensor.Tensor, error) {
	return d.buildInputTensor(coeffs)
}

// BuildCalTensor exposes the cal-mode (2-plane) stream builder for the same
// shared-build purpose across the calibration members.
func (d *Detector) BuildCalTensor(stego, cover []int16) (*tensor.Tensor, error) {
	return d.buildCalStreamTensor(stego, cover)
}

// DetectCoeffsCal classifies a calibration model from the stego grid and its
// crop-4 cover estimate (both 65,536-element int16). For a non-cal model it
// falls back to DetectCoeffs(stego).
func (d *Detector) DetectCoeffsCal(stego, cover []int16) (Result, error) {
	if !d.useCal {
		return d.DetectCoeffs(stego)
	}
	if len(stego) != NCoeffs || len(cover) != NCoeffs {
		return Result{}, fmt.Errorf("%w: cal needs two %d-element grids", ErrInvalidInput, NCoeffs)
	}
	inT, err := d.buildCalStreamTensor(stego, cover)
	if err != nil {
		return Result{}, err
	}
	return d.runInference(inT)
}

// runInference runs the engine on a built input tensor and decodes the
// detect/beta heads into a Result.
func (d *Detector) runInference(inT *tensor.Tensor) (Result, error) {
	out, err := d.eng.Run(map[string]*tensor.Tensor{d.inputName: inT})
	if err != nil {
		return Result{}, fmt.Errorf("gate: engine.Run: %w", err)
	}
	logits := out["logits_detect"]
	beta := out["beta_raw"]
	if logits == nil || beta == nil {
		return Result{}, ErrModelOutput
	}
	logitsData := logits.Data()
	if len(logitsData) < 2 {
		return Result{}, fmt.Errorf("%w: logits_detect length %d < 2", ErrModelOutput, len(logitsData))
	}
	betaData := beta.Data()
	if len(betaData) < 1 {
		return Result{}, fmt.Errorf("%w: beta_raw is empty", ErrModelOutput)
	}
	p := softmaxStego(logitsData[0], logitsData[1])
	b := betaFromRaw(betaData[0])
	return Result{
		PStego:    p,
		BetaEst:   b,
		IsStego:   p >= d.threshold,
		Threshold: d.threshold,
	}, nil
}

// buildInputTensor formats the int16 coefficient grid into the wire tensor
// shape the loaded graph expects: the legacy flat (1, 65536) fp32 wire, the
// v5nd pre-encoded one-hot (1, 64*(2T+1), 32, 32) wire, or the v44 multi-stream
// (1, C, 32, 32) wire. The one-hot / stream encodings are done Go-side because
// the in-house engine does not implement OneHot / Round / AvgPool.
func (d *Detector) buildInputTensor(coeffs []int16) (*tensor.Tensor, error) {
	if d.onehotT == 0 {
		// Legacy flat-int16 wire.
		in := make([]float32, len(coeffs))
		for i, v := range coeffs {
			in[i] = float32(v)
		}
		t, err := tensor.FromSlice(in, 1, len(coeffs))
		if err != nil {
			return nil, fmt.Errorf("gate: build flat input tensor: %w", err)
		}
		return t, nil
	}

	if d.streamMask != 0 {
		return d.buildF5StreamTensor(coeffs)
	}

	// One-hot wire: (1, 64*nBins, 32, 32).
	//nolint:gosec // onehotT is parsed and validated (>=1) from the model wire name; T is a small clip range (≈4).
	T := int16(d.onehotT)
	nBins := 2*d.onehotT + 1
	const hBlocks, wBlocks, nFreq = 32, 32, 64
	plane := hBlocks * wBlocks
	out := make([]float32, d.onehotChannels*plane)
	for blockIdx := 0; blockIdx < plane; blockIdx++ {
		base := blockIdx * nFreq
		for f := 0; f < nFreq; f++ {
			v := coeffs[base+f]
			if v > T {
				v = T
			} else if v < -T {
				v = -T
			}
			bin := int(v) + d.onehotT
			out[(f*nBins+bin)*plane+blockIdx] = 1
		}
	}
	t, err := tensor.FromSlice(out, 1, d.onehotChannels, hBlocks, wBlocks)
	if err != nil {
		return nil, fmt.Errorf("gate: build onehot input tensor: %w", err)
	}
	return t, nil
}

// softmaxStego reduces the two-class detection logits to P(stego) using the
// numerically-stable sigmoid form.
func softmaxStego(cover, stego float32) float32 {
	d := float64(stego - cover)
	if d >= 0 {
		return float32(1.0 / (1.0 + math.Exp(-d)))
	}
	ed := math.Exp(d)
	return float32(ed / (1.0 + ed))
}

// betaFromRaw inverts the trainer's log_to_beta compression:
//
//	beta = (exp(beta_raw) - 1) / 100, clamped to [0, 1].
func betaFromRaw(betaRaw float32) float32 {
	v := math.Expm1(float64(betaRaw)) / 100.0
	switch {
	case v < 0:
		return 0
	case v > 1:
		return 1
	default:
		return float32(v)
	}
}
