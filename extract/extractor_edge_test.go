// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"errors"
	"testing"
)

// ========================================
// Header Decode Edge Case Tests
// ========================================

// craftedPRNG is a deterministic stub used by TestExtractor_HeaderDecodeEdgeCases.
// It lets the test pre-populate the exact 4 XOR bytes returned after the
// permutation step, which in turn lets us synthesize any (k, fileSize) we
// want in the decoded header.
//
// The permutation step is driven by the identity testPermutator, so the PRNG
// is not consulted during permutation generation in these tests — every
// NextBytes(n) / NextBytesInto(buf) call comes from the header-XOR stage.
type craftedPRNG struct {
	// xorBytes is the sequence of bytes returned to the extractor. Extraction
	// pulls 4 bytes for the header; extra bytes (for matrix decode XOR) are
	// drawn from beyond index 4 if extraction proceeds past header validation.
	xorBytes []byte
	pos      int
}

func (c *craftedPRNG) Seed(_ []byte) error { c.pos = 0; return nil }
func (c *craftedPRNG) NextBytes(n int) []byte {
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		if c.pos < len(c.xorBytes) {
			out[i] = c.xorBytes[c.pos]
			c.pos++
		}
	}
	return out
}
func (c *craftedPRNG) NextInt() int32 { return 0 }
func (c *craftedPRNG) Clear()         { c.xorBytes = nil; c.pos = 0 }

// craftedFactory returns a preconfigured craftedPRNG each time NewPRNG is called.
type craftedFactory struct{ bytes []byte }

func (f *craftedFactory) NewPRNG() RandomSource {
	return &craftedPRNG{xorBytes: append([]byte(nil), f.bytes...)}
}

// allZeroBitCoefficients produces n coefficients with every non-DC slot set
// to 2 (even positive = stego bit 0). Under the identity permutator this
// means every usable coefficient contributes a 0-bit to the header, yielding
// pre-XOR headerBits = 0x00000000 — which makes the post-XOR headerBits equal
// to the XOR contribution itself. That in turn lets the test use plain
// little-endian byte packing (as long as each byte is <= 0x7F, so int8 sign
// extension is a no-op).
func allZeroBitCoefficients(n int) []int16 {
	out := make([]int16, n)
	for i := range out {
		if i%64 != 0 {
			out[i] = 2
		}
	}
	return out
}

// TestExtractor_HeaderDecodeEdgeCases covers the boundary behavior of k /
// fileSize validation after the fixes in this change.
//
// The PRNG is a crafted stub returning the 4 header-XOR bytes we specify.
// Pre-XOR headerBits is 0x00000000 (all-zero-bit coefficients). After XOR
// with the 4 bytes we land on the target header the subtests advertise.
//
// Constraint: each header byte must be <= 0x7F so that int(int8(b)) == b
// (no sign extension surprises). k <= 127 and fileSize upper byte <= 0x7F
// both satisfy this; we only craft headers that respect it.
func TestExtractor_HeaderDecodeEdgeCases(t *testing.T) {
	// xorFor computes the 4-byte xor quartet that, XORed against 0x00000000,
	// yields the desired headerBits value. Since pre-XOR is 0, we just
	// little-endian-pack the target. All targets below keep each byte in
	// [0, 0x7F] so int8 sign extension doesn't kick in.
	xorFor := func(target uint32) []byte {
		return []byte{
			byte(target & 0xFF),
			byte((target >> 8) & 0xFF),
			byte((target >> 16) & 0xFF),
			byte((target >> 24) & 0xFF),
		}
	}

	// Pack (k, fileSize) into the 32-bit header layout. k occupies bits 24-31
	// (as an unsigned byte), fileSize occupies bits 0-22. Bit 23 is left zero
	// so fileSize decoded via & 0x7FFFFF equals our argument.
	pack := func(k int, fileSize uint32) uint32 {
		return (uint32(k&0xFF) << 24) | (fileSize & 0x7FFFFF)
	}

	coeffs := allZeroBitCoefficients(2048) // enough for 32 header bits

	t.Run("k=0 is rejected (previously aliased to 0 via %32)", func(t *testing.T) {
		// Before the fix, k values could also arrive here via the % 32 mask
		// (e.g. raw byte 32 would alias to 0). Now we pass k=0 directly and
		// expect ErrInvalidKParameter.
		header := pack(0, 10)
		factory := &craftedFactory{bytes: xorFor(header)}
		extractor := NewExtractor(&testHasher{}, &testPermutator{}, WithPRNGFactory(factory))

		_, err := extractor.Extract(coeffs, "password")
		if !errors.Is(err, ErrInvalidKParameter) {
			t.Fatalf("expected ErrInvalidKParameter for k=0, got %v", err)
		}
	})

	t.Run("k=9 is rejected (just outside max valid range)", func(t *testing.T) {
		// k=9 is one past the MaxKParameter ceiling. The validator rejects it
		// cleanly now that % 32 doesn't alias anything else into 9.
		header := pack(9, 10)
		factory := &craftedFactory{bytes: xorFor(header)}
		extractor := NewExtractor(&testHasher{}, &testPermutator{}, WithPRNGFactory(factory))

		_, err := extractor.Extract(coeffs, "password")
		if !errors.Is(err, ErrInvalidKParameter) {
			t.Fatalf("expected ErrInvalidKParameter for k=9, got %v", err)
		}
	})

	t.Run("raw k=33 no longer aliases to 1 via %32", func(t *testing.T) {
		// Pre-fix: k = (byte & 0xFF) % 32 meant raw 33 -> 1 (IN RANGE) and
		// extraction would proceed with the wrong k parameter, corrupting
		// the matrix decode. Post-fix: raw 33 stays 33 and is rejected as
		// out-of-range.
		header := pack(33, 10) // raw 33, would alias to 1 under old code
		factory := &craftedFactory{bytes: xorFor(header)}
		extractor := NewExtractor(&testHasher{}, &testPermutator{}, WithPRNGFactory(factory))

		_, err := extractor.Extract(coeffs, "password")
		if !errors.Is(err, ErrInvalidKParameter) {
			t.Fatalf("expected ErrInvalidKParameter for raw k=33 (was silently aliased to 1), got %v", err)
		}
	})

	t.Run("fileSize at 23-bit max boundary triggers DoS ceiling", func(t *testing.T) {
		// fileSize = 2^23 - 1 = 8,388,607. With only 2048 coefficients and
		// k=1 (n=1), the maxBytesFromCoefs ceiling is 2048/8 = 256 bytes.
		// fileSize >> 256, so Extract must reject BEFORE allocating a
		// ~8MB xorStream or extractedData slice.
		const maxFileSize23 = (1 << 23) - 1
		header := pack(1, uint32(maxFileSize23))
		factory := &craftedFactory{bytes: xorFor(header)}
		extractor := NewExtractor(&testHasher{}, &testPermutator{},
			WithPRNGFactory(factory),
			WithMaxFileSize(MaxFileSize)) // default 10MB — allows fileSize

		_, err := extractor.Extract(coeffs, "password")
		if !errors.Is(err, ErrInvalidFileSize) {
			t.Fatalf("expected ErrInvalidFileSize at 23-bit max with insufficient coefficients, got %v", err)
		}
	})

	t.Run("crafted giant fileSize must not allocate", func(t *testing.T) {
		// An attacker can only fit 23 bits of fileSize into the header, so the
		// maximum on-wire value is 2^23-1 ~ 8MB — but even that is a DoS if
		// the image can't possibly encode it. Here we simulate the crafted-
		// header attack: claim fileSize at the 23-bit ceiling on a tiny image.
		// We set maxFileSize to 1GB so the configured-cap check doesn't fire;
		// the DoS ceiling (derived from coefficient count) is what must reject.
		header := pack(1, (1<<23)-1)
		factory := &craftedFactory{bytes: xorFor(header)}
		extractor := NewExtractor(&testHasher{}, &testPermutator{},
			WithPRNGFactory(factory),
			WithMaxFileSize(1<<30)) // 1GB — deliberately permissive

		_, err := extractor.Extract(coeffs, "password")
		if err == nil {
			t.Fatal("expected error for crafted oversized fileSize, got nil")
		}
		if !errors.Is(err, ErrInvalidFileSize) {
			t.Fatalf("expected ErrInvalidFileSize (DoS ceiling), got %v", err)
		}
	})

	t.Run("small fileSize within allocation cap clears the ceiling", func(t *testing.T) {
		// Positive control: a modest fileSize with enough coefficients to
		// cover it must NOT trip the DoS ceiling. We don't require extraction
		// to succeed end-to-end (the XOR bytes past the header are arbitrary
		// and the matrix decode hash depends on coefficient layout), only
		// that we get past the header checks — meaning neither
		// ErrInvalidKParameter nor ErrInvalidFileSize is returned.
		header := pack(1, 8) // fileSize=8 bytes, k=1, very small
		xor := xorFor(header)
		// Give plenty of xor bytes past the header for extractMessage.
		xor = append(xor, make([]byte, 128)...)
		factory := &craftedFactory{bytes: xor}
		extractor := NewExtractor(&testHasher{}, &testPermutator{},
			WithPRNGFactory(factory))

		_, err := extractor.Extract(coeffs, "password")
		if errors.Is(err, ErrInvalidKParameter) {
			t.Fatalf("header validation erroneously rejected k=1: %v", err)
		}
		if errors.Is(err, ErrInvalidFileSize) {
			t.Fatalf("DoS ceiling erroneously fired on small fileSize: %v", err)
		}
		// Any other outcome (success or ErrIncompleteExtraction) is fine —
		// we've proven the new gates do not false-positive on legitimate input.
	})
}
