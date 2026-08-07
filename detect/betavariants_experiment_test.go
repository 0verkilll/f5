// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

// betavariants_experiment_test.go is a BOUNDED research experiment (not a unit
// test). It compares three β-estimator formulas on the SAME crop-and-recompress
// cover-histogram estimate, so the only thing that varies is the formula:
//
//	1. Fridrich Eq.3 least-squares, mean over valid low-freq modes (production).
//	2. Simple H(0)-depletion ratio (H0-h0)/h1, mean over modes.
//	3. Confidence-weighted Eq.3: per-mode Eq.3 β weighted by the LSQ
//	   denominator (h1^2+(h2-h1)^2), which is large where the histogram has
//	   strong |c|=1 mass and the estimate is most trustworthy.
//
// Ground truth β = (coefficients F5 changed) / (usable non-DC non-zero coeffs),
// measured by diffing pre/post embed — not estimated. Run with:
//
//	env -u GOROOT GOTOOLCHAIN=local ~/sdk/go1.26.1/bin/go test -run TestExp_BetaVariants \
//	    -v -timeout 30m -args -exp.covers /path/to/covers -exp.n 60
//
// Positive control: an UNTOUCHED (β=0) cover re-encoded the same way is scored
// by all three estimators; a sane estimator must report near-zero there.

import (
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/0verkilll/jpeg"

	"github.com/0verkilll/f5/detect/internal/estimator"
	"github.com/0verkilll/f5/embed"
)

var (
	expCovers = flag.String("exp.covers", "", "dir of cover JPEGs for beta-variant experiment")
	expN      = flag.Int("exp.n", 40, "covers to use")
	expSeed   = flag.Uint64("exp.seed", 20260602, "PRNG seed")
)

// betaVariants holds the three estimates for one stego image.
type betaVariants struct {
	lsq      float64 // Fridrich Eq.3 mean over valid modes (clamped >=0)
	simple   float64 // (H0-h0)/h1 mean over modes (clamped >=0)
	weighted float64 // Eq.3 per-mode, confidence-weighted
}

// estimateVariants runs the crop-and-recompress pipeline ONCE and applies all
// three formulas to the identical stego/cover histogram pair.
func estimateVariants(t *testing.T, stegoJPEG []byte) (betaVariants, bool) {
	t.Helper()
	codecJ := NewJPEGCodec()
	imgProc := NewImageProcessor()
	coeffExt := NewCoefficientExtractor()
	hest := estimator.NewHistogramEstimator(
		codecJ, imgProc, &estimatorCoeffExtractorAdapter{inner: coeffExt},
	)
	stegoHists, coverHists, _, _, _, err := hest.EstimateCoverHistogram(stegoJPEG)
	if err != nil {
		return betaVariants{}, false
	}
	n := len(stegoHists)
	if len(coverHists) < n {
		n = len(coverHists)
	}

	be := estimator.NewBetaEstimator()

	var lsqSum, lsqCnt float64
	var simSum, simCnt float64
	var wSum, wWeight float64
	for i := 0; i < n; i++ {
		// Eq.3 (clamped) + confidence (= LSQ denominator).
		b, conf, e := be.EstimateBetaForMode(stegoHists[i], coverHists[i])
		if e == nil && b > 0 {
			lsqSum += b
			lsqCnt++
		}
		if e == nil && conf > 0 && b >= 0 {
			wSum += b * conf
			wWeight += conf
		}
		// Simple depletion ratio.
		s := estimator.EstimateSimpleBeta(stegoHists[i], coverHists[i])
		if s > 0 {
			simSum += s
			simCnt++
		}
	}
	v := betaVariants{}
	if lsqCnt > 0 {
		v.lsq = lsqSum / lsqCnt
	}
	if simCnt > 0 {
		v.simple = simSum / simCnt
	}
	if wWeight > 0 {
		v.weighted = wSum / wWeight
	}
	return v, true
}

// TestExp_BetaVariants is the experiment entry point.
func TestExp_BetaVariants(t *testing.T) {
	if *expCovers == "" {
		t.Skip("set -exp.covers to run the beta-variant experiment")
	}
	covers, err := listExpJPEGs(*expCovers)
	if err != nil {
		t.Fatalf("covers: %v", err)
	}
	if len(covers) == 0 {
		t.Fatalf("no cover JPEGs in %s", *expCovers)
	}
	if len(covers) > *expN {
		covers = covers[:*expN]
	}

	// Target betas spanning the chart bands so the MAE is not dominated by one
	// regime. Each cover is embedded at each target it can hold.
	targets := []float64{0.003, 0.012, 0.035, 0.075, 0.15, 0.30}

	type sample struct {
		truth float64
		v     betaVariants
	}
	var samples []sample
	var controlAbsErr struct{ lsq, sim, weighted float64 }
	var controlN int

	dec := jpeg.NewStandardDecoder()
	rng := rand.New(rand.NewPCG(*expSeed, *expSeed^0x9e3779b9))

	for ci, cp := range covers {
		coverData, rerr := os.ReadFile(cp)
		if rerr != nil {
			continue
		}
		coverCoeffsInt, eerr := dec.ExtractCoefficients(coverData)
		if eerr != nil {
			continue
		}
		coverCoeffs := make([]int16, len(coverCoeffsInt))
		usable := 0
		for i, c := range coverCoeffsInt {
			coverCoeffs[i] = int16(c)
			if i%64 != 0 && c != 0 {
				usable++
			}
		}
		if usable == 0 {
			continue
		}

		// --- positive control: untouched cover re-encoded the same way ---
		coverInts := make([]int, len(coverCoeffsInt))
		copy(coverInts, coverCoeffsInt)
		if reenc, encErr := dec.EncodeCoefficients(coverInts); encErr == nil {
			if cv, ok := estimateVariants(t, reenc); ok {
				controlAbsErr.lsq += math.Abs(cv.lsq)
				controlAbsErr.sim += math.Abs(cv.simple)
				controlAbsErr.weighted += math.Abs(cv.weighted)
				controlN++
			}
		}

		// --- stego at each target beta ---
		for _, tb := range targets {
			stego, truth, ok := embedTargetedExp(dec, coverCoeffs, usable, tb, rng)
			if !ok {
				continue
			}
			v, vok := estimateVariants(t, stego)
			if !vok {
				continue
			}
			samples = append(samples, sample{truth: truth, v: v})
		}
		if (ci+1)%10 == 0 {
			t.Logf("processed %d/%d covers, %d stego samples", ci+1, len(covers), len(samples))
		}
	}

	if len(samples) == 0 {
		t.Fatalf("no scorable stego samples produced")
	}

	// --- aggregate MAE (and MAE within low-beta band <=0.05) ---
	var maeL, maeS, maeW float64
	var lowL, lowS, lowW float64
	var lowN int
	// signed bias to show direction of error
	var biasL, biasS, biasW float64
	for _, s := range samples {
		eL := math.Abs(s.v.lsq - s.truth)
		eS := math.Abs(s.v.simple - s.truth)
		eW := math.Abs(s.v.weighted - s.truth)
		maeL += eL
		maeS += eS
		maeW += eW
		biasL += s.v.lsq - s.truth
		biasS += s.v.simple - s.truth
		biasW += s.v.weighted - s.truth
		if s.truth <= 0.05 {
			lowL += eL
			lowS += eS
			lowW += eW
			lowN++
		}
	}
	nf := float64(len(samples))
	maeL /= nf
	maeS /= nf
	maeW /= nf
	biasL /= nf
	biasS /= nf
	biasW /= nf

	t.Logf("=== beta-estimator-variants: %d stego samples, %d control covers ===", len(samples), controlN)
	t.Logf("ALL betas  MAE   | LSQ(Eq.3)=%.5f  Simple=%.5f  Weighted=%.5f", maeL, maeS, maeW)
	t.Logf("ALL betas  bias  | LSQ(Eq.3)=%+.5f Simple=%+.5f Weighted=%+.5f  (signed est-truth)", biasL, biasS, biasW)
	if lowN > 0 {
		t.Logf("low<=0.05  MAE   | LSQ(Eq.3)=%.5f  Simple=%.5f  Weighted=%.5f  (n=%d)",
			lowL/float64(lowN), lowS/float64(lowN), lowW/float64(lowN), lowN)
	}
	if controlN > 0 {
		t.Logf("CONTROL cover (truth beta=0) mean|est| | LSQ=%.5f Simple=%.5f Weighted=%.5f",
			controlAbsErr.lsq/float64(controlN), controlAbsErr.sim/float64(controlN), controlAbsErr.weighted/float64(controlN))
	}

	winner, best := "LSQ(Eq.3)", maeL
	if maeS < best {
		winner, best = "Simple", maeS
	}
	if maeW < best {
		winner, best = "Weighted", maeW
	}
	t.Logf("LOWEST MAE estimator: %s (MAE=%.5f)", winner, best)
}

// embedTargetedExp embeds an F5 message sized to land near targetBeta via
// binary search and returns the re-encoded stego plus the GROUND-TRUTH beta
// (changes/usable measured by diff).
func embedTargetedExp(dec *jpeg.StandardDecoder, coverCoeffs []int16, usable int, targetBeta float64, rng *rand.Rand) (stego []byte, truth float64, ok bool) {
	lo, hi := 1, usable
	var bestStego []byte
	bestBeta := 0.0
	bestErr := 1e9
	for iter := 0; iter < 8; iter++ {
		var msgBits int
		if iter == 0 {
			msgBits = int(targetBeta * float64(usable))
		} else {
			msgBits = (lo + hi) / 2
		}
		msgBytes := msgBits / 8
		if msgBytes < 1 {
			msgBytes = 1
		}
		msg := make([]byte, msgBytes)
		for i := range msg {
			msg[i] = byte(rng.IntN(256))
		}
		work := make([]int16, len(coverCoeffs))
		copy(work, coverCoeffs)
		emb, eerr := embed.Embed(work, fmt.Sprintf("pw-%d", rng.Uint64()), msg)
		if eerr != nil {
			hi = msgBytes * 8
			continue
		}
		changes := 0
		for i := range emb.Coefficients {
			if emb.Coefficients[i] != coverCoeffs[i] {
				changes++
			}
		}
		beta := float64(changes) / float64(usable)
		if e := math.Abs(beta - targetBeta); e < bestErr {
			modInts := make([]int, len(emb.Coefficients))
			for i, c := range emb.Coefficients {
				modInts[i] = int(c)
			}
			if enc, encErr := dec.EncodeCoefficients(modInts); encErr == nil {
				bestErr = e
				bestStego = enc
				bestBeta = beta
			}
		}
		if beta < targetBeta {
			lo = msgBytes * 8
		} else {
			hi = msgBytes * 8
		}
		if math.Abs(beta-targetBeta) <= targetBeta*0.20 {
			break
		}
	}
	if bestStego == nil {
		return nil, 0, false
	}
	return bestStego, bestBeta, true
}

func listExpJPEGs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		switch filepath.Ext(e.Name()) {
		case ".jpg", ".jpeg", ".JPG", ".JPEG":
			abs, err := filepath.Abs(filepath.Join(dir, e.Name()))
			if err != nil {
				return nil, err
			}
			out = append(out, abs)
		}
	}
	sort.Strings(out)
	return out, nil
}
