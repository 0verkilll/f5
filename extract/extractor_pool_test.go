// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"bytes"
	"sync"
	"testing"

	"github.com/0verkilll/f5prng"
	"github.com/0verkilll/fisheryates"
	"github.com/0verkilll/sha1"
)

// TestWithPermutationPool_Correctness verifies that enabling WithPermutationPool
// does NOT change the extraction result — pooling is strictly an allocation
// optimization and the byte-for-byte output, k, and fileSize must be identical
// to the non-pooled path for the same (coefficients, password) pair.
//
// This is regression-guarding the pool's buffer-reset contract: if
// fisheryates.GenerateInto were to leak stale indices from a pooled buffer
// into the fresh permutation it writes, extraction would silently produce
// different output. We run the same inputs through a pooled and non-pooled
// extractor and compare every field of the ExtractionResult.
func TestWithPermutationPool_Correctness(t *testing.T) {
	sha1Hasher := sha1.NewSHA1(sha1.NewBigEndian())
	hasher := &sha1HasherWrapper{hasher: sha1Hasher}
	fyPermutator := fisheryates.NewFisherYates()
	permutator := &fisheryatesWrapper{permutator: fyPermutator}

	// Use a coefficient fixture shaped like a real JPEG (many non-zero AC
	// coefficients, zero DC slots). 8192 coefficients is enough to carry a
	// non-trivial extraction without the fixture being slow.
	coefficients := make([]int16, 8192)
	for i := range coefficients {
		if i%64 == 0 {
			continue
		}
		// Mixed sign/parity so the stego-bit decoder covers all four cases.
		switch i % 4 {
		case 0:
			coefficients[i] = int16(1 + (i % 99))
		case 1:
			coefficients[i] = int16(-(1 + (i % 99)))
		case 2:
			coefficients[i] = int16(2 + (i%99)*2)
		case 3:
			coefficients[i] = int16(-(2 + (i%99)*2))
		}
	}

	// Two extractors: one pooled, one unpooled. Same hasher and permutator.
	unpooled := NewExtractor(hasher, permutator)
	pooled := NewExtractor(hasher, permutator, WithPermutationPool())

	// A few passwords. Some will likely fail header validation — that's
	// fine, the contract is that BOTH extractors agree on the outcome.
	passwords := []string{"alpha", "bravo", "charlie", "delta", "echo"}

	for _, pwd := range passwords {
		t.Run(pwd, func(t *testing.T) {
			// Run the pooled extractor multiple times to exercise the
			// buffer-reuse path. If pooling mutated the permutation output,
			// the second call would produce a different result from the
			// first — so we verify the pooled extractor is self-consistent
			// AND agrees with the unpooled extractor.
			unpooledResult, unpooledErr := unpooled.Extract(coefficients, pwd)
			pooledResult1, pooledErr1 := pooled.Extract(coefficients, pwd)
			pooledResult2, pooledErr2 := pooled.Extract(coefficients, pwd)

			// Error shape must match.
			if (unpooledErr == nil) != (pooledErr1 == nil) {
				t.Fatalf("unpooled err=%v but pooled err=%v (call 1)", unpooledErr, pooledErr1)
			}
			if (pooledErr1 == nil) != (pooledErr2 == nil) {
				t.Fatalf("pooled results diverge across calls: err1=%v err2=%v", pooledErr1, pooledErr2)
			}

			if unpooledErr != nil {
				// Both failed — compare error strings to verify same code path.
				if unpooledErr.Error() != pooledErr1.Error() {
					t.Errorf("error messages differ: unpooled=%q pooled=%q",
						unpooledErr.Error(), pooledErr1.Error())
				}
				return
			}

			// Success — compare every field of the result.
			if unpooledResult.K != pooledResult1.K {
				t.Errorf("K mismatch: unpooled=%d pooled=%d", unpooledResult.K, pooledResult1.K)
			}
			if unpooledResult.FileSize != pooledResult1.FileSize {
				t.Errorf("FileSize mismatch: unpooled=%d pooled=%d",
					unpooledResult.FileSize, pooledResult1.FileSize)
			}
			if !bytes.Equal(unpooledResult.Data, pooledResult1.Data) {
				t.Errorf("Data mismatch: unpooled=%x pooled=%x",
					unpooledResult.Data, pooledResult1.Data)
			}
			if !bytes.Equal(pooledResult1.Data, pooledResult2.Data) {
				t.Errorf("Pooled results differ across calls: first=%x second=%x",
					pooledResult1.Data, pooledResult2.Data)
			}
		})
	}
}

// TestWithPermutationPool_ConcurrentSafety verifies that the pool itself is
// safe to share across goroutines. We use the f5prng.NewDefaultFactory path
// rather than a shared hasher because the factory creates a fresh PRNG (with
// its own hasher state) per goroutine — isolating this test from the known
// fact that the underlying sha1 hasher is stateful and not goroutine-safe.
//
// The test's contract: if two goroutines drive Extract against the same
// extractor concurrently, each must receive the result that matches a
// serial baseline. A divergence would indicate pooling introduced a race
// or stale-buffer bug.
func TestWithPermutationPool_ConcurrentSafety(t *testing.T) {
	// Use a PRNGFactory so each Extract call gets its own PRNG with its own
	// hasher — no cross-goroutine state on the hasher. This isolates the
	// test from the pre-existing (and documented) constraint that a single
	// sha1.SHA1 instance is stateful.
	factory := f5prng.NewDefaultFactory()
	fyPermutator := fisheryates.NewFisherYates()
	permutator := &fisheryatesWrapper{permutator: fyPermutator}

	coefficients := make([]int16, 4096)
	for i := range coefficients {
		if i%64 == 0 {
			continue
		}
		coefficients[i] = int16((i%7)+1) * int16(((i/7)%2)*2-1)
	}

	// Pass a harmless non-nil hasher to satisfy NewExtractor's contract;
	// it will not be invoked because WithPRNGFactory routes around the
	// securerandom/hasher path entirely.
	hasher := &testHasher{}
	extractor := NewExtractor(hasher, permutator,
		WithPRNGFactory(factory),
		WithPermutationPool())
	const password = "concurrent-test"

	// Single-threaded baseline.
	baseline, baselineErr := extractor.Extract(coefficients, password)

	// Run many concurrent extractions. Each must match the baseline exactly.
	var wg sync.WaitGroup
	const workers = 8
	const iterations = 50
	errCh := make(chan error, workers*iterations)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				result, err := extractor.Extract(coefficients, password)
				if (err == nil) != (baselineErr == nil) {
					errCh <- errShapeDivergence(baselineErr, err)
					return
				}
				if err != nil {
					continue
				}
				if result.K != baseline.K ||
					result.FileSize != baseline.FileSize ||
					!bytes.Equal(result.Data, baseline.Data) {
					errCh <- errResultDivergence(baseline, result)
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}
}

// errShapeDivergence and errResultDivergence are tiny helpers to keep the
// concurrent-test loop body free of fmt.Errorf calls (which would bloat the
// tight goroutine body with heap allocations on every iteration and blur the
// stack trace on failure). They are named functions so go vet's error-wrapping
// heuristics don't flag the call sites.
func errShapeDivergence(want, got error) error {
	return &poolTestError{msg: "error shape diverges", want: want, got: got}
}

func errResultDivergence(want, got *ExtractionResult) error {
	return &poolTestError{msg: "result diverges from baseline", wantR: want, gotR: got}
}

type poolTestError struct {
	want, got error
	wantR     *ExtractionResult
	gotR      *ExtractionResult
	msg       string
}

func (e *poolTestError) Error() string {
	if e.wantR != nil || e.gotR != nil {
		return e.msg
	}
	return e.msg + ": want=" + safeErrString(e.want) + " got=" + safeErrString(e.got)
}

func safeErrString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
