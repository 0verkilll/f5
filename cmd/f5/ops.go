// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"fmt"
	"image"

	// Register the standard image decoders so opEncode accepts PNG/JPEG/GIF.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/0verkilll/f5prng"
	"github.com/0verkilll/fisheryates"
	"github.com/0verkilll/jpeg"
	"github.com/0verkilll/sha1"

	"github.com/0verkilll/f5/detect"
	"github.com/0verkilll/f5/embed"
	"github.com/0verkilll/f5/encode"
	"github.com/0verkilll/f5/extract"
)

// sha1Adapter bridges the upstream sha1 package to extract.Hasher. It never
// panics: sha1.Sum only errors for inputs larger than 2^61 bytes, which the F5
// seeding path never approaches; on that unreachable error it returns a zero
// digest so extraction fails with a descriptive error instead of crashing.
type sha1Adapter struct{ h sha1.Hasher }

func (s sha1Adapter) Sum(data []byte) []byte {
	sum, err := s.h.Sum(data)
	if err != nil {
		return make([]byte, 20)
	}
	return sum
}

// fyPermutator bridges fisheryates to extract.Permutator, forwarding the
// RandomSource unchanged so optional capability interfaces are preserved. It
// uses the same Fisher-Yates construction embed uses internally, so the
// extraction permutation matches embedding.
type fyPermutator struct{ inner fisheryates.Permutator }

func (p fyPermutator) Generate(size int, r f5prng.RandomSource) ([]int, error) {
	return p.inner.Generate(size, r)
}

func (p fyPermutator) GenerateInto(buf []int, size int, r f5prng.RandomSource) ([]int, error) {
	return p.inner.GenerateInto(buf, size, r)
}

func newExtractor() *extract.F5Extractor {
	return extract.NewExtractor(
		sha1Adapter{h: sha1.NewSHA1(sha1.NewBigEndian())},
		fyPermutator{inner: fisheryates.NewFisherYates()},
		extract.WithPRNGFactory(f5prng.NewDefaultFactory()),
	)
}

// clampToInt16 narrows a decoded DCT coefficient to int16. Quantized JPEG AC/DC
// coefficients fall well within this range; the clamp only guards pathological
// 12-bit inputs.
func clampToInt16(v int) int16 {
	switch {
	case v > 32767:
		return 32767
	case v < -32768:
		return -32768
	default:
		return int16(v)
	}
}

// loadCoeffs decodes JPEG bytes into int16 DCT coefficients, returning the
// decoder so the caller can re-encode with identical image metadata.
func loadCoeffs(jpegBytes []byte) (*jpeg.StandardDecoder, []int16, error) {
	dec := jpeg.NewStandardDecoder()
	raw, err := dec.ExtractCoefficients(jpegBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("decode JPEG coefficients: %w", err)
	}
	coeffs := make([]int16, len(raw))
	for i, v := range raw {
		coeffs[i] = clampToInt16(v)
	}
	return dec, coeffs, nil
}

// encodeCoeffs re-encodes modified coefficients into a JPEG using the decoder
// that produced them (so dimensions and quantization tables match).
func encodeCoeffs(dec *jpeg.StandardDecoder, coeffs []int16) ([]byte, error) {
	ints := make([]int, len(coeffs))
	for i, c := range coeffs {
		ints[i] = int(c)
	}
	out, err := dec.EncodeCoefficients(ints)
	if err != nil {
		return nil, fmt.Errorf("re-encode JPEG coefficients: %w", err)
	}
	return out, nil
}

// detectJSON is the stable, extensible wire format emitted by `f5 detect -json`.
// It separates the statistical attack from the structural fingerprint and folds
// every check — the Fridrich histogram attack plus each structural signature —
// into one uniform Signatures array. New signatures slot into that array with
// the same schema, so consumers never need to learn new top-level keys.
type detectJSON struct {
	File        string          `json:"file,omitempty"`
	Verdict     string          `json:"verdict"`
	Assessment  string          `json:"assessment"`
	Signatures  []signatureJSON `json:"signatures"`
	Neural      *neuralJSON     `json:"neural,omitempty"`
	Overall     combinedJSON    `json:"overall"`
	Fingerprint fingerprintJSON `json:"fingerprint"`
	Statistical statisticalJSON `json:"statistical"`
	Detected    bool            `json:"detected"`
}

// signatureJSON is one check in the unified Signatures array. category is
// "statistical" or "structural"; result is "match", "no_match", or
// "inconclusive". weight is the signature's contribution to the structural
// fingerprint score — it is present only for structural signatures and omitted
// for the statistical attack, which is the PRIMARY detector reported as β/verdict
// (and in overall) rather than as a weighted fingerprint contribution.
type signatureJSON struct {
	Weight      *float64 `json:"weight,omitempty"`
	Name        string   `json:"name"`
	Category    string   `json:"category"`
	Result      string   `json:"result"`
	Detail      string   `json:"detail"`
	Description string   `json:"description,omitempty"`
}

// statisticalJSON is the Fridrich (2002) histogram attack detail.
type statisticalJSON struct {
	RawBeta            *float64 `json:"raw_beta,omitempty"` // present only when calibration moved β
	Method             string   `json:"method"`
	Reliability        string   `json:"reliability"`
	InconclusiveReason string   `json:"inconclusive_reason,omitempty"`
	Beta               float64  `json:"beta"`
	Threshold          float64  `json:"threshold"`
	Confidence         float64  `json:"confidence"`
	Quality            int      `json:"quality"`
	BestPrimaryQuality int      `json:"best_primary_quality,omitempty"`
	EstimatedBytes     int      `json:"estimated_message_bytes,omitempty"`
	Saturated          bool     `json:"saturated"`
	DoubleCompressed   bool     `json:"double_compressed"`
}

// fingerprintJSON is the structural-signature summary.
type fingerprintJSON struct {
	Subsampling     string  `json:"subsampling"`
	Score           float64 `json:"score"`
	StandardQuality int     `json:"standard_quality"`
	CarrierViable   bool    `json:"carrier_viable"`
}

// DetectResult is the combined outcome of an F5 detection: the Fridrich (2002)
// statistical attack and the structural signature fingerprint. It is the
// internal carrier the text renderer reads; the JSON wire format is detectJSON.
type DetectResult struct {
	Signatures         *detect.SignatureReport `json:"signatures,omitempty"`
	Verdict            string                  `json:"verdict"`
	InconclusiveReason string                  `json:"inconclusive_reason,omitempty"`
	Reliability        string                  `json:"reliability"`
	Warnings           []string                `json:"warnings,omitempty"`
	Beta               float64                 `json:"beta"`
	RawBeta            float64                 `json:"raw_beta"`
	Threshold          float64                 `json:"threshold"`
	Confidence         float64                 `json:"confidence"`
	Quality            int                     `json:"quality"`
	EstimatedBytes     int                     `json:"estimated_message_bytes,omitempty"`
	BestQuality        int                     `json:"best_primary_quality,omitempty"`
	Detected           bool                    `json:"detected"`
	Saturated          bool                    `json:"saturated"`
	DoubleCompressed   bool                    `json:"double_compressed"`
}

func opDetect(jpegBytes []byte, threshold float64) (DetectResult, error) {
	effThreshold := threshold
	// Run the §4 double-compression calibration by default so a single detect
	// surfaces the whole Fridrich check (any F5 stego made from a JPEG cover is
	// double-compressed). These are candidate first-compression qualities.
	opts := []detect.Option{detect.WithQualityFactors([]int{60, 70, 75, 80, 85, 90, 95})}
	if threshold > 0 {
		opts = append(opts, detect.WithThreshold(threshold))
	} else {
		effThreshold = detect.DefaultBetaThreshold
	}
	res, err := detect.Analyze(jpegBytes, opts...)
	if err != nil {
		return DetectResult{}, fmt.Errorf("analyze: %w", err)
	}

	out := DetectResult{
		Verdict:            string(res.Verdict),
		InconclusiveReason: res.InconclusiveReason,
		Reliability:        string(res.QualityReliability),
		Beta:               res.Beta,
		RawBeta:            res.RawBeta,
		Threshold:          effThreshold,
		Confidence:         res.Confidence,
		Quality:            res.Quality,
		Detected:           res.Verdict == detect.VerdictStego,
		Saturated:          res.Saturated,
		Signatures:         res.Signatures,
	}
	for _, w := range res.Warnings {
		out.Warnings = append(out.Warnings, w.Message)
	}
	if res.MessageLength != nil && out.Detected {
		out.EstimatedBytes = res.MessageLength.PayloadBytes
	}
	if res.Calibration != nil {
		out.DoubleCompressed = res.Calibration.IsDoubleCompressed
		out.BestQuality = res.Calibration.BestQuality
	}
	return out, nil
}

// EmbedResult is the outcome of an F5 embed.
type EmbedResult struct {
	Output         []byte
	BytesEmbedded  int
	KParameter     int
	ShrinkageCount int
}

func opEmbed(coverJPEG []byte, password string, message []byte) (EmbedResult, error) {
	dec, coeffs, err := loadCoeffs(coverJPEG)
	if err != nil {
		return EmbedResult{}, err
	}
	res, err := embed.Embed(coeffs, password, message)
	if err != nil {
		return EmbedResult{}, fmt.Errorf("embed: %w", err)
	}
	out, err := encodeCoeffs(dec, coeffs)
	if err != nil {
		return EmbedResult{}, err
	}
	return EmbedResult{
		Output:         out,
		BytesEmbedded:  res.BytesEmbedded,
		KParameter:     res.KParameter,
		ShrinkageCount: res.ShrinkageCount,
	}, nil
}

// encodeCoeffsWithOptions re-encodes coefficients with an explicit encoder
// profile (optimized Huffman, restart markers, …) instead of the standard
// encoder, mimicking a non-f5.jar encoder's output structure. The coefficient
// VALUES are written unchanged, so an embedded F5 payload survives.
func encodeCoeffsWithOptions(dec *jpeg.StandardDecoder, coeffs []int16, opts jpeg.EncoderOptions) ([]byte, error) {
	ints := make([]int, len(coeffs))
	for i, c := range coeffs {
		ints[i] = int(c)
	}
	o := opts
	out, err := dec.EncodeCoefficientsWithOptions(ints, &o)
	if err != nil {
		return nil, fmt.Errorf("re-encode JPEG coefficients: %w", err)
	}
	return out, nil
}

// opEmbedEncoder embeds a message into a JPEG cover's existing coefficients and
// re-encodes them through a non-f5.jar encoder profile (see encoderProfiles). It
// self-verifies by extracting the message back from the produced bytes, so it
// never emits a carrier whose payload didn't survive the chosen encoder.
func opEmbedEncoder(coverJPEG []byte, password string, message []byte, opts jpeg.EncoderOptions) (EmbedResult, error) {
	dec, coeffs, err := loadCoeffs(coverJPEG)
	if err != nil {
		return EmbedResult{}, err
	}
	res, err := embed.Embed(coeffs, password, message)
	if err != nil {
		return EmbedResult{}, fmt.Errorf("embed: %w", err)
	}
	out, err := encodeCoeffsWithOptions(dec, coeffs, opts)
	if err != nil {
		return EmbedResult{}, err
	}
	got, err := opExtract(out, password)
	if err != nil {
		return EmbedResult{}, fmt.Errorf("self-verify: re-extract failed (payload did not survive the encoder): %w", err)
	}
	if !bytes.Equal(got, message) {
		return EmbedResult{}, fmt.Errorf("self-verify: re-extracted message differs from original (payload corrupted by encoder)")
	}
	return EmbedResult{
		Output:         out,
		BytesEmbedded:  res.BytesEmbedded,
		KParameter:     res.KParameter,
		ShrinkageCount: res.ShrinkageCount,
	}, nil
}

// opReencode re-encodes a JPEG through a non-f5.jar encoder profile WITHOUT
// changing any coefficient value — so any F5 payload already present survives,
// while the f5.jar/PixelKnot encoder fingerprint is replaced by the profile's.
// It is the coefficient-preserving transform used to turn genuine f5.jar stego
// into a non-standard-encoder carrier for testing the cross-encoder gate.
func opReencode(jpegBytes []byte, opts jpeg.EncoderOptions) ([]byte, error) {
	dec, coeffs, err := loadCoeffs(jpegBytes)
	if err != nil {
		return nil, err
	}
	return encodeCoeffsWithOptions(dec, coeffs, opts)
}

func opExtract(stegoJPEG []byte, password string) ([]byte, error) {
	_, coeffs, err := loadCoeffs(stegoJPEG)
	if err != nil {
		return nil, err
	}
	msg, err := newExtractor().ExtractBytes(coeffs, password)
	if err != nil {
		return nil, fmt.Errorf("extract: %w", err)
	}
	return msg, nil
}

// opEmbedJar embeds a message into an image and re-encodes it to a JPEG that is
// byte-identical to the reference f5.jar (same pixels, message, password, and
// quality). The input may be any image Go can decode (PNG/JPEG/GIF). Unlike
// opEmbed (which re-encodes existing coefficients with the standard encoder),
// this reproduces f5.jar's exact james encode + F5 embed.
func opEmbedJar(imageBytes []byte, quality int, password string, message []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(imageBytes))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	out, err := encode.EmbedJPEGIdentical(img, quality, password, message)
	if err != nil {
		return nil, fmt.Errorf("embed (f5.jar-identical): %w", err)
	}
	return out, nil
}

// EncodeResult is the outcome of encoding an image to an f5.jar-style JPEG.
type EncodeResult struct {
	Output []byte
	Width  int
	Height int
}

func opEncode(imageBytes []byte, quality int) (EncodeResult, error) {
	img, _, err := image.Decode(bytes.NewReader(imageBytes))
	if err != nil {
		return EncodeResult{}, fmt.Errorf("decode image: %w", err)
	}
	out, err := encode.WeeksEncodeToBytes(img, quality)
	if err != nil {
		return EncodeResult{}, fmt.Errorf("encode: %w", err)
	}
	b := img.Bounds()
	return EncodeResult{Output: out, Width: b.Dx(), Height: b.Dy()}, nil
}
