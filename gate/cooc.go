// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	stdjpeg "image/jpeg"
	"math"

	"github.com/0verkilll/jpeg"
	"github.com/0verkilll/onnx/engine"
	"github.com/0verkilll/onnx/tensor"

	"github.com/0verkilll/f5/encode"
)

// coocModes is MODES=range(1,17) from cooc_model.py — the low-frequency AC modes
// (skipping DC) where the F5 ±1 modification concentrates.
const coocModes = 16

// coocGateModel is the histogram recompression-gate MLP (m_recompdet_sharp): the
// co-occurrence feature of the stego luma vs its crop-4 cover estimate, fed to a
// small MLP. mu/sd standardize the feature; the engine runs the MLP; softmax is
// applied here.
type coocModel struct {
	eng *engine.Engine
	mu  []float32
	sd  []float32
	thr float32
	t   int
}

// coocMeta is the sidecar written by scripts/export_cooc_mlp.py.
type coocMeta struct {
	Variant string    `json:"variant"`
	Mu      []float32 `json:"mu"`
	Sd      []float32 `json:"sd"`
	T       int       `json:"T"`
	Din     int       `json:"din"`
}

// newCoocModel builds a cooc-histogram MLP from the ONNX bytes + its mu/sd/T
// sidecar JSON bytes. Used for both the recompression-gate cooc model
// (m_recompdet_sharp) and the detection cooc member (m_cooc_big) — the
// computation is identical; only the trained meaning of the output and the
// threshold differ. Taking bytes lets it load from a directory or from the
// binary-embedded bundle.
func newCoocModel(onnxBytes, metaBytes []byte, thr float32) (*coocModel, error) {
	var meta coocMeta
	if jerr := json.Unmarshal(metaBytes, &meta); jerr != nil {
		return nil, fmt.Errorf("parse meta: %w", jerr)
	}
	if meta.Variant != "diff+cal" {
		return nil, fmt.Errorf("unsupported cooc variant %q (only diff+cal)", meta.Variant)
	}
	want := 2 * coocModes * 2 * coocBins(meta.T) * coocBins(meta.T)
	if len(meta.Mu) != want || len(meta.Sd) != want || meta.Din != want {
		return nil, fmt.Errorf("cooc meta din=%d/mu=%d/sd=%d, expected %d for T=%d",
			meta.Din, len(meta.Mu), len(meta.Sd), want, meta.T)
	}
	eng, err := engine.NewFromBytes(onnxBytes)
	if err != nil {
		return nil, fmt.Errorf("engine.NewFromBytes: %w", err)
	}
	return &coocModel{eng: eng, mu: meta.Mu, sd: meta.Sd, t: meta.T, thr: thr}, nil
}

func (c *coocModel) close() error { return c.eng.Close() }

// score builds the diff+cal cooc feature from the stego coeffs and a precomputed
// crop-4 cover estimate, standardizes it, and returns the MLP's softmax[:,1].
func (c *coocModel) score(stego, cover []int16) (float64, error) {
	hs := cooc(stego, c.t)
	hc := cooc(cover, c.t)
	// diff+cal: X = concat(cooc(stego)-cooc(cover), cooc(cover)).
	half := len(hs)
	feat := make([]float32, 2*half)
	for i := 0; i < half; i++ {
		feat[i] = (hs[i] - hc[i] - c.mu[i]) / c.sd[i]
		feat[half+i] = (hc[i] - c.mu[half+i]) / c.sd[half+i]
	}
	in, err := tensor.FromSlice(feat, 1, len(feat))
	if err != nil {
		return 0, err
	}
	out, err := c.eng.Run(map[string]*tensor.Tensor{"feat": in})
	if err != nil {
		return 0, fmt.Errorf("engine.Run: %w", err)
	}
	logits := out["logits"]
	if logits == nil || len(logits.Data()) < 2 {
		return 0, fmt.Errorf("%w: cooc MLP logits", ErrModelOutput)
	}
	d := logits.Data()
	return float64(softmaxStego(d[0], d[1])), nil
}

func coocBins(t int) int { return 2*t + 1 }

// cooc reproduces cooc_model.cooc(coeffs, T) for a single image: per low-freq AC
// mode, the inter-block horizontal and vertical co-occurrence histogram of
// neighbouring quantized coefficients clipped to [-T,T], each L1-normalized by
// its pair count (992). The 32x32 block grid is row-major; coeff[block*64+freq].
func cooc(coeffs []int16, t int) []float32 {
	b := coocBins(t)
	b2 := b * b
	out := make([]float32, coocModes*2*b2)
	pos := 0
	clip := func(v int16) int {
		x := int(v)
		if x > t {
			x = t
		} else if x < -t {
			x = -t
		}
		return x + t // shift to [0, 2T]
	}
	for mi := 0; mi < coocModes; mi++ {
		m := mi + 1 // MODES = 1..16
		// horizontal pairs: block (y,x) with (y,x+1).
		h := out[pos : pos+b2]
		for y := 0; y < 32; y++ {
			for x := 0; x < 31; x++ {
				a := clip(coeffs[(y*32+x)*64+m])
				bb := clip(coeffs[(y*32+x+1)*64+m])
				h[a*b+bb]++
			}
		}
		for i := range h {
			h[i] /= 992 // 32*31
		}
		pos += b2
		// vertical pairs: block (y,x) with (y+1,x).
		v := out[pos : pos+b2]
		for y := 0; y < 31; y++ {
			for x := 0; x < 32; x++ {
				a := clip(coeffs[(y*32+x)*64+m])
				bb := clip(coeffs[((y+1)*32+x)*64+m])
				v[a*b+bb]++
			}
		}
		for i := range v {
			v[i] /= 992 // 31*32
		}
		pos += b2
	}
	return out
}

// coverEstimate builds the Fridrich crop-4 cover reference: decode to pixels,
// crop 4 px off every edge (desyncs the 8x8 grid), re-encode as baseline JPEG at
// the SAME quality, and return that re-encode's 65,536 luma DCT coefficients.
// Matches cnn/cmd/calcache (blur OFF).
func coverEstimate(jpegData []byte) ([]int16, error) {
	q, err := jpegQuality(jpegData)
	if err != nil {
		return nil, err
	}
	img, err := stdjpeg.Decode(bytes.NewReader(jpegData))
	if err != nil {
		return nil, fmt.Errorf("decode pixels: %w", err)
	}
	bnds := img.Bounds()
	if bnds.Dx() < 264 || bnds.Dy() < 264 {
		return nil, fmt.Errorf("%w: image %dx%d too small for crop-4 cover", ErrInvalidInput, bnds.Dx(), bnds.Dy())
	}
	sub, ok := img.(interface {
		SubImage(r image.Rectangle) image.Image
	})
	if !ok {
		return nil, fmt.Errorf("decoded image does not support SubImage")
	}
	cropped := sub.SubImage(image.Rect(bnds.Min.X+4, bnds.Min.Y+4, bnds.Max.X-4, bnds.Max.Y-4))
	reenc, err := encode.WeeksEncodeToBytesStandard(cropped, q)
	if err != nil {
		return nil, fmt.Errorf("re-encode: %w", err)
	}
	raw, err := decodeCoeffs(reenc)
	if err != nil {
		return nil, fmt.Errorf("cover decode: %w", err)
	}
	return extractGrid(raw)
}

// jpegQuality recovers the IJG quality factor from the JPEG's luminance
// quantization table by matching it against the standard table scaled across
// q=1..100. Returns an error if no standard match is found.
func jpegQuality(jpegData []byte) (int, error) {
	dec := jpeg.NewStandardDecoder()
	if _, err := dec.ExtractCoefficients(jpegData); err != nil {
		return 0, fmt.Errorf("decode for quant: %w", err)
	}
	tables := dec.GetQuantizationTables()
	luma, ok := tables[0]
	if !ok {
		return 0, fmt.Errorf("no luminance quantization table")
	}
	// Use the NEAREST standard IJG quality (matches the calcache cover-generation
	// process and always succeeds, even on non-standard camera/editor tables).
	return nearestIJGQuality(&luma), nil
}

// nearestIJGQuality returns the IJG quality q (1..100) whose scaled standard
// luminance table is closest (min L1) to luma, trying both natural and zigzag
// orderings per q so the decoder's table layout does not matter. For a standard
// IJG table this returns the exact quality (distance 0).
func nearestIJGQuality(luma *[64]int) int {
	bestQ, bestDist := 75, math.MaxFloat64
	for q := 1; q <= 100; q++ {
		scaled := jpeg.ScaleQuantTable(jpeg.StandardLuminanceQuantTable, q)
		var dN, dZ float64
		for i := 0; i < 64; i++ {
			dN += math.Abs(float64(scaled[i] - luma[i]))
			dZ += math.Abs(float64(scaled[jpeg.ZigzagOrder[i]] - luma[i]))
		}
		d := dN
		if dZ < d {
			d = dZ
		}
		if d < bestDist {
			bestDist, bestQ = d, q
		}
	}
	return bestQ
}
