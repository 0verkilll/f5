// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package embedded_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	stdjpeg "image/jpeg"

	"github.com/0verkilll/f5/gate"
	"github.com/0verkilll/f5/gate/embedded"
)

// closeDet closes a detector and fails the test if Close errors.
func closeDet(t *testing.T, d *gate.Detector) {
	t.Helper()
	if err := d.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func TestAvailableAndThreshold(t *testing.T) {
	if !embedded.Available() {
		t.Skip("no model embedded at build time")
	}
	if len(embedded.ModelBytes()) == 0 {
		t.Fatal("Available true but ModelBytes empty")
	}
	d, err := embedded.NewDetector()
	if err != nil {
		t.Fatalf("NewDetector: %v", err)
	}
	t.Cleanup(func() { closeDet(t, d) })
	// The embedded m_student_m detector defaults to its calibrated F5T point.
	r, err := d.DetectCoeffs(make([]int16, gate.NCoeffs))
	if err != nil {
		t.Fatalf("DetectCoeffs: %v", err)
	}
	if math.Abs(float64(r.Threshold)-gate.F5T) > 1e-6 {
		t.Fatalf("threshold = %v, want %v", r.Threshold, gate.F5T)
	}
}

// TestSkipOnTooSmall is the B8 SKIP sanity case: a sub-256px image yields
// ErrInvalidInput (wrapping ErrTooFewCoefficients), which the CLI maps to SKIP.
func TestSkipOnTooSmall(t *testing.T) {
	if !embedded.Available() {
		t.Skip("no model embedded")
	}
	d, err := embedded.NewDetector()
	if err != nil {
		t.Fatalf("NewDetector: %v", err)
	}
	t.Cleanup(func() { closeDet(t, d) })

	small := makeJPEG(t, 64, 64)
	if _, err := d.DetectJPEG(small); !errors.Is(err, gate.ErrInvalidInput) {
		t.Fatalf("64x64 image: want ErrInvalidInput, got %v", err)
	}
}

// TestDetectCleanIsClean is the B8 CLEAN sanity case: a generated clean image
// must score below threshold.
func TestDetectCleanIsClean(t *testing.T) {
	if !embedded.Available() {
		t.Skip("no model embedded")
	}
	d, err := embedded.NewDetector()
	if err != nil {
		t.Fatalf("NewDetector: %v", err)
	}
	t.Cleanup(func() { closeDet(t, d) })

	clean := makeJPEG(t, 320, 320)
	r, err := d.DetectJPEG(clean)
	if err != nil {
		t.Fatalf("DetectJPEG: %v", err)
	}
	if r.IsStego {
		t.Fatalf("clean image flagged stego (p_stego=%.3f, thr=%.2f)", r.PStego, r.Threshold)
	}
	if r.Verdict() != gate.VerdictClean {
		t.Fatalf("verdict = %q, want CLEAN", r.Verdict())
	}
}

// makeJPEG renders a deterministic noisy gradient and returns it as baseline
// JPEG bytes — a single-compressed, non-degenerate clean image.
func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := func(a, b float64) uint8 {
				return uint8(int(128+80*math.Sin(a*0.13)+60*math.Cos(b*0.21)) & 0xff)
			}
			img.Set(x, y, color.RGBA{
				v(float64(x), float64(y)),
				v(float64(y), float64(x)),
				v(float64(x+y), float64(x-y)),
				255,
			})
		}
	}
	var buf bytes.Buffer
	if err := stdjpeg.Encode(&buf, img, &stdjpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

// TestEmbeddedBundle verifies the binary-embedded 2-stage pipeline (detector +
// gate) loads and runs entirely from go:embed with no external files.
func TestEmbeddedBundle(t *testing.T) {
	if !embedded.Available() {
		t.Skip("no model embedded")
	}
	b, err := embedded.NewBundle()
	if err != nil {
		t.Fatalf("NewBundle: %v", err)
	}
	t.Cleanup(func() {
		if cerr := b.Close(); cerr != nil {
			t.Errorf("Close: %v", cerr)
		}
	})
	if b.NumGateModels() == 0 {
		t.Fatal("embedded bundle has no gate models")
	}
	// A generated clean image must scan without error to a real verdict.
	r, err := b.Scan(makeJPEG(t, 320, 320))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	switch r.Verdict {
	case gate.VerdictClean, gate.VerdictF5Detected, gate.VerdictArtifact, gate.VerdictSkip:
	default:
		t.Fatalf("unexpected verdict %q", r.Verdict)
	}
	t.Logf("embedded bundle: %d detect + %d gate models; clean image -> %s", b.NumDetectModels(), b.NumGateModels(), r.Verdict)
}

// TestEmbeddedTier2Bundle verifies the embedded 4-member m_enc5 Tier-2 ensemble
// loads and scans entirely from the binary.
func TestEmbeddedTier2Bundle(t *testing.T) {
	if !embedded.Available() {
		t.Skip("no model embedded")
	}
	b, err := embedded.NewTier2Bundle()
	if err != nil {
		t.Fatalf("NewTier2Bundle: %v", err)
	}
	t.Cleanup(func() {
		if cerr := b.Close(); cerr != nil {
			t.Errorf("Close: %v", cerr)
		}
	})
	if b.NumDetectModels() != 4 {
		t.Fatalf("Tier-2 has %d detect models, want 4 (m_enc5 a..d)", b.NumDetectModels())
	}
	r, err := b.Scan(makeJPEG(t, 320, 320))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	t.Logf("embedded Tier-2: %d detect + %d gate; clean -> %s (p=%.3f)",
		b.NumDetectModels(), b.NumGateModels(), r.Verdict, r.PStego)
}

// TestDetectRealJPEG exercises the full decode→infer path on pk-luke if present.
func TestDetectRealJPEG(t *testing.T) {
	if !embedded.Available() {
		t.Skip("no model embedded")
	}
	data, err := os.ReadFile("../../pk-luke.jpg")
	if err != nil {
		t.Skip("pk-luke.jpg not present")
	}
	d, err := embedded.NewDetector()
	if err != nil {
		t.Fatalf("NewDetector: %v", err)
	}
	t.Cleanup(func() { closeDet(t, d) })
	r, err := d.DetectJPEG(data)
	if err != nil {
		t.Fatalf("DetectJPEG: %v", err)
	}
	if r.PStego < 0 || r.PStego > 1 {
		t.Fatalf("p_stego out of range: %v", r.PStego)
	}
	t.Logf("pk-luke p_stego=%.4f beta=%.4f verdict=%s", r.PStego, r.BetaEst, r.Verdict())
}
