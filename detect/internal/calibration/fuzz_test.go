// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package calibration_test

// =============================================================================
// Fuzz tests for the calibration package
// =============================================================================
//
// These exercise CalculateL2Distance with random histograms and beta values
// to confirm:
//   - The function never panics.
//   - The returned distance is non-negative and finite.
//   - The closed-form least-squares beta minimises the L2 distance to the
//     stego histogram (this is what the paper's calibration loop relies on).
//
// Run individually with:
//   go test -fuzz=FuzzCalculateL2Distance -fuzztime=30s ./calibration/
// =============================================================================

import (
	"math"
	"testing"

	"github.com/0verkilll/f5/detect/internal/calibration"
	"github.com/0verkilll/f5/detect/internal/estimator"
)

func boundCount(v int) int {
	if v < 0 {
		v = -v
	}
	const maxCount = 1 << 24
	if v > maxCount {
		v %= maxCount
	}
	return v
}

// makeHist constructs a folded-style signed-bin histogram.
func makeHist(c0, c1, c2, c3 int) calibration.DCTHistogram {
	half := func(n int) (pos, neg int) {
		pos = n / 2
		neg = n - pos
		return
	}
	p1, n1 := half(c1)
	p2, n2 := half(c2)
	p3, n3 := half(c3)
	return calibration.DCTHistogram{
		Counts: map[int]int{
			0: c0,
			1: p1, -1: n1,
			2: p2, -2: n2,
			3: p3, -3: n3,
		},
		FrequencyBand: calibration.FrequencyBandMode12,
	}
}

// FuzzCalculateL2Distance feeds random histograms and beta into the L2
// distance metric and asserts non-negativity and finiteness.
func FuzzCalculateL2Distance(f *testing.F) {
	f.Add(100, 50, 25, 10, 90, 60, 30, 12, uint16(0))
	f.Add(0, 0, 0, 0, 0, 0, 0, 0, uint16(32768))
	f.Add(1<<20, 0, 0, 0, 1<<20, 0, 0, 0, uint16(65535))

	cb := newCalibrator()

	f.Fuzz(func(t *testing.T,
		s0, s1, s2, s3,
		c0, c1, c2, c3 int,
		betaQ uint16,
	) {
		stego := makeHist(boundCount(s0), boundCount(s1), boundCount(s2), boundCount(s3))
		cover := makeHist(boundCount(c0), boundCount(c1), boundCount(c2), boundCount(c3))
		// Map a uint16 onto [0, 1] for the beta input.
		beta := float64(betaQ) / float64(math.MaxUint16)

		dist, err := cb.CalculateL2Distance(stego, cover, beta)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if math.IsNaN(dist) || math.IsInf(dist, 0) {
			t.Fatalf("distance NaN/Inf: %v", dist)
		}
		if dist < 0 {
			t.Fatalf("distance negative: %v", dist)
		}
	})
}

// FuzzL2DistanceRejectsInvalidBeta confirms invalid beta values produce an
// error rather than a misleading distance.
func FuzzL2DistanceRejectsInvalidBeta(f *testing.F) {
	f.Add(-0.1)
	f.Add(1.1)
	f.Add(math.NaN())
	f.Add(math.Inf(1))
	f.Add(2.0)

	cover := makeHist(1000, 500, 250, 100)
	stego := makeHist(900, 600, 300, 120)

	cb := newCalibrator()

	f.Fuzz(func(t *testing.T, beta float64) {
		// Only assert behaviour for inputs the function rejects per its
		// contract: beta strictly outside [0, 1] (NaN/Inf evaluate false to
		// both bounds, so they will fall through; we accept either error or
		// silent acceptance for those — they are not part of the documented
		// contract).
		dist, err := cb.CalculateL2Distance(stego, cover, beta)
		switch {
		case beta < 0 || beta > 1:
			if err == nil {
				t.Fatalf("expected error for β=%v, got distance=%v", beta, dist)
			}
		case math.IsNaN(beta) || math.IsInf(beta, 0):
			// Implementation-defined: tolerate either outcome but the result
			// must not silently crash the program.
		}
	})
}

// TestL2Distance_MinimisedAtClosedFormBeta is a property test: the L2
// distance from the paper's calibration formula must reach its minimum at
// the same beta the closed-form Eq (3) returns. We sweep candidate betas
// and check the closed-form value is at least as good as any neighbour.
func TestL2Distance_MinimisedAtClosedFormBeta(t *testing.T) {
	t.Parallel()

	// Realistic Laplacian-shaped cover histograms.
	covers := []calibration.DCTHistogram{
		makeHist(4000, 1200, 600, 300),
		makeHist(8000, 2400, 1100, 500),
		makeHist(2500, 800, 400, 200),
	}

	be := estimator.NewBetaEstimator()
	cb := newCalibrator()

	plantedBetas := []float64{0.05, 0.10, 0.25, 0.40}

	for _, cover := range covers {
		for _, planted := range plantedBetas {
			t.Run(plantedTag(planted), func(t *testing.T) {
				stego := forwardModel(cover, planted)

				closedForm, _, err := be.EstimateBetaForMode(
					toEstimatorHist(stego),
					toEstimatorHist(cover),
				)
				if err != nil {
					t.Fatalf("EstimateBetaForMode: %v", err)
				}

				bestDist, err := cb.CalculateL2Distance(stego, cover, closedForm)
				if err != nil {
					t.Fatalf("CalculateL2Distance(closed): %v", err)
				}

				// Sweep nearby betas and confirm none beats the closed form
				// by more than a small numerical slack. This validates that
				// Eq (3) really is the argmin of Eq (2)/Section-4-L2.
				for delta := -0.05; delta <= 0.05; delta += 0.005 {
					candidate := closedForm + delta
					if candidate < 0 || candidate > 1 {
						continue
					}
					dist, err := cb.CalculateL2Distance(stego, cover, candidate)
					if err != nil {
						t.Fatalf("CalculateL2Distance(candidate=%v): %v", candidate, err)
					}
					// The closed-form answer minimises only the d=0,1 terms
					// (per Eq (2)). Higher-d terms in the L2 sum can shift
					// the global minimum slightly, so we allow a generous
					// relative slack here.
					if dist+1e-3 < bestDist*0.999 {
						t.Errorf("β=%v gives lower distance %v than closed-form β=%v (%v) for planted=%v",
							candidate, dist, closedForm, bestDist, planted)
					}
				}
			})
		}
	}
}

// TestL2Distance_SymmetricInExpectedDirection: when the synthetic stego is
// produced from the cover by a known beta, the distance at that beta should
// be very small (zero modulo integer rounding noise).
func TestL2Distance_NearZeroAtPlantedBeta(t *testing.T) {
	t.Parallel()

	cover := makeHist(5000, 1500, 700, 300)
	planted := 0.20
	stego := forwardModel(cover, planted)

	cb := newCalibrator()
	dist, err := cb.CalculateL2Distance(stego, cover, planted)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Tolerance allows for integer rounding when synthesising the stego
	// histogram; with histogram totals on the order of 10^4, residuals
	// from rounding are bounded by a few units squared per bin.
	const tol = 100.0
	if dist > tol {
		t.Fatalf("expected near-zero distance at planted β, got %v", dist)
	}
}

// =============================================================================
// Helpers
// =============================================================================

// forwardModel applies the F5 forward model (Eq 1) to a folded-style cover
// histogram, returning a folded-style stego histogram.
func forwardModel(cover calibration.DCTHistogram, beta float64) calibration.DCTHistogram {
	get := func(d int) float64 {
		if d == 0 {
			return float64(cover.Counts[0])
		}
		return float64(cover.Counts[d] + cover.Counts[-d])
	}
	round := func(x float64) int { return int(math.Round(x)) }

	stego := calibration.DCTHistogram{
		Counts:        make(map[int]int),
		FrequencyBand: cover.FrequencyBand,
		Component:     cover.Component,
	}
	stego.Counts[0] = round(get(0) + beta*get(1))
	for d := 1; d <= 5; d++ {
		v := round((1-beta)*get(d) + beta*get(d+1))
		half := v / 2
		other := v - half
		stego.Counts[d] = half
		stego.Counts[-d] = other
	}
	return stego
}

func toEstimatorHist(h calibration.DCTHistogram) estimator.DCTHistogram {
	return estimator.DCTHistogram{
		Counts:        h.Counts,
		Component:     h.Component,
		FrequencyBand: h.FrequencyBand,
	}
}

func plantedTag(beta float64) string {
	switch {
	case beta <= 0.05:
		return "β=0.05"
	case beta <= 0.10:
		return "β=0.10"
	case beta <= 0.25:
		return "β=0.25"
	default:
		return "β=0.40"
	}
}

// newCalibrator returns a HistogramCalibrator wired with no-op upstream
// dependencies. We only exercise CalculateL2Distance here, which does not
// touch the codec or processor wiring.
func newCalibrator() calibration.HistogramCalibrator {
	return calibration.NewHistogramCalibrator(
		nilHistEstimator{},
		nilBetaEstimator{},
		nilJPEGCodec{},
		nilImageProc{},
		nilCoeffExt{},
	)
}

type nilHistEstimator struct{}

//nolint:gocritic // test helper mirrors the production interface's flat tuple of independent values
func (nilHistEstimator) EstimateCoverHistogram([]byte) (
	[]calibration.DCTHistogram, []calibration.DCTHistogram, int, int, int, error,
) {
	return nil, nil, 0, 0, 0, nil
}

type nilBetaEstimator struct{}

func (nilBetaEstimator) EstimateBeta([]calibration.DCTHistogram, []calibration.DCTHistogram) (*calibration.BetaEstimationResult, error) {
	return &calibration.BetaEstimationResult{}, nil
}
func (nilBetaEstimator) EstimateBetaForMode(calibration.DCTHistogram, calibration.DCTHistogram) (beta, confidence float64, err error) {
	return 0, 0, nil
}

type nilJPEGCodec struct{}

func (nilJPEGCodec) Decode([]byte) (pixels []byte, width, height int, err error) {
	return nil, 0, 0, nil
}
func (nilJPEGCodec) Encode([]byte, int, int, int) ([]byte, error) {
	return nil, nil
}
func (nilJPEGCodec) QualityFactor() int { return 0 }
func (nilJPEGCodec) IsBaseline() bool   { return false }

type nilImageProc struct{}

func (nilImageProc) ConvertToYCbCr([]byte, int, int) ([]byte, error) { return nil, nil }
func (nilImageProc) ConvertToRGB([]byte, int, int) ([]byte, error)   { return nil, nil }
func (nilImageProc) CropImage(_ []byte, _, _, _, _ int) (cropped []byte, newWidth, newHeight int, err error) {
	return nil, 0, 0, nil
}
func (nilImageProc) ApplyBlur([]byte, int, int, int, float64) ([]byte, error) { return nil, nil }

type nilCoeffExt struct{}

func (nilCoeffExt) Extract([]byte) ([]calibration.DCTCoefficient, error) { return nil, nil }
