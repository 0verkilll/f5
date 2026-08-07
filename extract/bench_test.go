// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"math/rand"
	"testing"

	"github.com/0verkilll/f5prng"
	"github.com/0verkilll/sha1"
)

// BenchmarkExtractMessage_Hot measures the inner extraction loop throughput.
// This is the bruteforce-critical hot path: for a given candidate key, the
// extractor shuffles coefficients, runs matrix-encoding decode, and XORs with
// a PRNG byte stream sized to the alleged fileSize. This benchmark exercises
// the last stage (matrix decode + XOR) on a 4096-coefficient window.
func BenchmarkExtractMessage_Hot(b *testing.B) {
	coefficients := make([]int16, 4096)
	for i := range coefficients {
		if i%64 == 0 {
			continue // DC coefficients
		}
		// Alternating sign/parity so GetStegoBit covers all four cases.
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
	permutation := make([]int, len(coefficients))
	for i := range permutation {
		permutation[i] = i
	}

	factory := f5prng.NewDefaultFactory()
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		prng := factory.NewPRNG()
		_ = prng.Seed([]byte("benchmark"))                 //nolint:errcheck // seeding SHA1PRNG cannot fail for a fixed seed
		into, _ := prng.(f5prng.RandomSourceWithBytesInto) //nolint:errcheck // default PRNG always implements the fast path
		b.StartTimer()

		// k=3 (n=7) and a fileSize of 32 bytes. Exercises matrix decode for
		// 256 bits of output under realistic branching density.
		_, _ = extractor.extractMessage(coefficients, permutation, 0, 3, 32, prng, into) //nolint:errcheck // benchmark ignores result and error by design
	}
}

// BenchmarkNextSignedByte_Fallback measures the slow (allocating) path through
// nextSignedByte when the PRNG only exposes the non-zero-alloc NextBytes API.
func BenchmarkNextSignedByte_Fallback(b *testing.B) {
	prng := &testRandomSource{bytes: make([]byte, 1<<20)}
	extractor := NewExtractor(&testHasher{}, &testPermutator{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = extractor.nextSignedByte(prng)
	}
}

// BenchmarkNextSignedByte_Into measures the zero-allocation fast path, which
// the extractor uses when the PRNG implements f5prng.RandomSourceWithBytesInto
// (true for the default factory).
func BenchmarkNextSignedByte_Into(b *testing.B) {
	factory := f5prng.NewDefaultFactory()
	prng := factory.NewPRNG()
	_ = prng.Seed([]byte("benchmark"))              //nolint:errcheck // seeding SHA1PRNG cannot fail for a fixed seed
	into := prng.(f5prng.RandomSourceWithBytesInto) //nolint:errcheck // default PRNG always implements the fast path
	extractor := NewExtractor(&testHasher{}, &testPermutator{})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = extractor.nextSignedByteInto(into)
	}
}

// BenchmarkExtract_FullPath_Fail measures the end-to-end Extract cost when the
// header parse rejects the candidate (the common case for wrong-key bruteforce
// attempts). This is the representative "reject a bad key" hot path.
func BenchmarkExtract_FullPath_Fail(b *testing.B) {
	coefficients := make([]int16, 8192)
	for i := range coefficients {
		if i%64 == 0 {
			continue
		}
		coefficients[i] = int16((i%7)+1) * int16(((i/7)%2)*2-1)
	}

	hasher := &sha1HasherWrapper{hasher: sha1.NewSHA1(sha1.NewBigEndian())}
	extractor := NewExtractor(hasher, &testPermutator{})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = extractor.Extract(coefficients, "wrong-password") //nolint:errcheck // benchmark measures the reject path; result is intentionally discarded
	}
}

// BenchmarkExtract_Large_256K measures Extract over a 256K-coefficient slice,
// representative of a real JPEG rather than the 4K/8K micro-fixtures.
// Coefficients are generated deterministically so runs are reproducible.
//
// The permutator used here is the identity testPermutator, which keeps the
// benchmark focused on header/message decode cost rather than Fisher-Yates
// shuffle time (that has its own benchmark in the fisheryates package).
func BenchmarkExtract_Large_256K(b *testing.B) {
	const size = 256 * 1024
	r := rand.New(rand.NewSource(1)) //nolint:gosec // G404: deterministic bench fixture, not crypto
	coefficients := make([]int16, size)
	for i := range coefficients {
		if i%64 == 0 {
			continue // leave DC coefficients at zero
		}
		// Bias toward non-zero small coefficients (the typical F5-usable pool).
		v := int16(r.Intn(128) - 64)
		if v == 0 {
			v = 1
		}
		coefficients[i] = v
	}

	hasher := &sha1HasherWrapper{hasher: sha1.NewSHA1(sha1.NewBigEndian())}
	extractor := NewExtractor(hasher, &testPermutator{})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Wrong-password reject is the dominant real-world cost shape —
		// decrypt attempts almost all end in a header-validation failure.
		_, _ = extractor.Extract(coefficients, "wrong-password") //nolint:errcheck // benchmark measures the reject path; result is intentionally discarded
	}
}

// reusingTestPermutator is a buffer-honoring identity permutator. Unlike
// testPermutator (which allocates a fresh slice on every GenerateInto call
// and so defeats any caller-side pooling), this version extends the caller's
// buffer to the requested size in-place and writes the identity permutation
// into it. It is used by the pool benchmarks below so the WithPermutationPool
// benefit is not masked by a downstream permutator that can't reuse buffers.
type reusingTestPermutator struct{}

func (p *reusingTestPermutator) Generate(size int, _ RandomSource) ([]int, error) {
	result := make([]int, size)
	for i := 0; i < size; i++ {
		result[i] = i
	}
	return result, nil
}

func (p *reusingTestPermutator) GenerateInto(buf []int, size int, _ RandomSource) ([]int, error) {
	if cap(buf) < size {
		buf = make([]int, size)
	} else {
		buf = buf[:size]
	}
	for i := 0; i < size; i++ {
		buf[i] = i
	}
	return buf, nil
}

// BenchmarkExtract_Large_256K_WithPool measures Extract_Large_256K's shape
// with WithPermutationPool enabled. In a bruteforce loop the 2 MB permutation
// allocation dominates the per-attempt cost; the pool reuses it across calls
// so the steady-state allocation count drops dramatically.
//
// Uses reusingTestPermutator so the buffer handed in by the extractor is
// actually honored — this is how real fisheryates.GenerateInto behaves.
func BenchmarkExtract_Large_256K_WithPool(b *testing.B) {
	const size = 256 * 1024
	r := rand.New(rand.NewSource(1)) //nolint:gosec // G404: deterministic bench fixture, not crypto
	coefficients := make([]int16, size)
	for i := range coefficients {
		if i%64 == 0 {
			continue
		}
		v := int16(r.Intn(128) - 64)
		if v == 0 {
			v = 1
		}
		coefficients[i] = v
	}

	hasher := &sha1HasherWrapper{hasher: sha1.NewSHA1(sha1.NewBigEndian())}
	extractor := NewExtractor(hasher, &reusingTestPermutator{}, WithPermutationPool())

	// Warm the pool so the first iteration doesn't skew the steady-state
	// numbers (the permutation buffer is 2 MB on first allocation).
	_, _ = extractor.Extract(coefficients, "wrong-password") //nolint:errcheck // benchmark measures the reject path; result is intentionally discarded

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = extractor.Extract(coefficients, "wrong-password") //nolint:errcheck // benchmark measures the reject path; result is intentionally discarded
	}
}

// BenchmarkExtract_Large_256K_NoPool is the control benchmark paired with
// BenchmarkExtract_Large_256K_WithPool: same permutator, same fixture, but
// WithPermutationPool is not enabled. The delta between the two is the
// steady-state benefit of pool-backed permutation buffers.
func BenchmarkExtract_Large_256K_NoPool(b *testing.B) {
	const size = 256 * 1024
	r := rand.New(rand.NewSource(1)) //nolint:gosec // G404: deterministic bench fixture, not crypto
	coefficients := make([]int16, size)
	for i := range coefficients {
		if i%64 == 0 {
			continue
		}
		v := int16(r.Intn(128) - 64)
		if v == 0 {
			v = 1
		}
		coefficients[i] = v
	}

	hasher := &sha1HasherWrapper{hasher: sha1.NewSHA1(sha1.NewBigEndian())}
	extractor := NewExtractor(hasher, &reusingTestPermutator{})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = extractor.Extract(coefficients, "wrong-password") //nolint:errcheck // benchmark measures the reject path; result is intentionally discarded
	}
}
