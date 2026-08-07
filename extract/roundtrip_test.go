// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"bytes"
	"errors"
	"testing"

	"github.com/0verkilll/f5prng"
	"github.com/0verkilll/fisheryates"
	"github.com/0verkilll/sha1"

	"github.com/0verkilll/f5/embed"
)

// rtBuildCoefficients returns a coefficient slice large enough to embed a
// small message at any k in [1..8]. DC positions (every 64th index) are
// populated with large values so they'll be skipped; remaining slots cycle
// through a fixed pattern of signs and magnitudes. Magnitude-1 coefficients
// are deliberately avoided so shrinkage doesn't confound round-trip
// correctness for the basic cases.
func rtBuildCoefficients(size int) []int16 {
	coefficients := make([]int16, size)
	for i := range coefficients {
		if i%64 == 0 {
			coefficients[i] = 100
			continue
		}
		switch i % 8 {
		case 0:
			coefficients[i] = 5
		case 1:
			coefficients[i] = -4
		case 2:
			coefficients[i] = 3
		case 3:
			coefficients[i] = -6
		case 4:
			coefficients[i] = 7
		case 5:
			coefficients[i] = -2
		case 6:
			coefficients[i] = 8
		case 7:
			coefficients[i] = -3
		}
	}
	return coefficients
}

// rtBuildShrinkageCoefficients returns a coefficient slice saturated with
// ±1 values (which trigger F5 shrinkage on embed) interleaved with larger
// magnitudes so matrix encoding still has room to maneuver. Roughly half of
// the usable (non-DC, non-zero) slots are ±1. This exercises the shrinkage
// re-embedding path in embed and its mirror on the extract side.
func rtBuildShrinkageCoefficients(size int) []int16 {
	coefficients := make([]int16, size)
	for i := range coefficients {
		if i%64 == 0 {
			// DC positions — skipped by F5.
			coefficients[i] = 100
			continue
		}
		// Alternate between magnitude-1 slots (shrinkage-prone) and a
		// cycling pattern of larger magnitudes (safe slots).
		if i%2 == 0 {
			if i%4 == 0 {
				coefficients[i] = 1
			} else {
				coefficients[i] = -1
			}
			continue
		}
		switch (i / 2) % 6 {
		case 0:
			coefficients[i] = 3
		case 1:
			coefficients[i] = -4
		case 2:
			coefficients[i] = 5
		case 3:
			coefficients[i] = -6
		case 4:
			coefficients[i] = 7
		case 5:
			coefficients[i] = -10
		}
	}
	return coefficients
}

// rtPassthroughPermutator is a Permutator adapter that forwards the
// extract.RandomSource (= f5prng.RandomSource) straight to the
// underlying fisheryates.Permutator without re-wrapping it.
//
// Historically this was load-bearing: fisheryates used to over-read PRNG
// state on the final batch refill, so wrappers that didn't forward
// NextBytesInto put the extract side on a different shuffle path than the
// embed side and the two ended up with different PRNG state after the
// permutation. That over-read is now fixed in fisheryates (each refill is
// sized to min(batchBytes, maxRandom*4), byte-for-byte equivalent to the
// serial NextInt() sequence), so in theory any adapter would work here —
// but we keep the passthrough wrapper so this test stays isolated from
// future adapter changes in extractor_test.go.
type rtPassthroughPermutator struct {
	inner fisheryates.Permutator
}

func (p *rtPassthroughPermutator) Generate(size int, random RandomSource) ([]int, error) {
	// RandomSource is a type alias for f5prng.RandomSource — passing it along
	// preserves any optional capability interfaces the concrete type satisfies.
	return p.inner.Generate(size, random)
}

func (p *rtPassthroughPermutator) GenerateInto(buf []int, size int, random RandomSource) ([]int, error) {
	return p.inner.GenerateInto(buf, size, random)
}

// rtNewExtractor builds an Extractor wired with real SHA-1 + Fisher-Yates
// implementations that mirror the PRNG-consumption behaviour of
// f5messageembed's default path. We also install the f5prng DefaultFactory so
// the extractor uses an f5prng.RandomSource identical to the one the embed
// side runs with.
func rtNewExtractor() *F5Extractor {
	hasher := &sha1HasherWrapper{hasher: sha1.NewSHA1(sha1.NewBigEndian())}
	permutator := &rtPassthroughPermutator{inner: fisheryates.NewFisherYates()}
	return NewExtractor(hasher, permutator,
		WithMaxFileSize(MaxFileSize),
		WithPRNGFactory(f5prng.NewDefaultFactory()),
	)
}

// TestRoundTrip_EmbedExtract_AllK drives an embed + extract cycle for every
// supported k in [1..8], forcing k via embed.EmbedOptions.ForceK so
// the test doesn't depend on the auto-selection heuristic. The coefficient
// buffer is sized to comfortably clear the extract-side DoS ceiling even at
// k=8 (n=255), which requires roughly 8*n*len(message) slots — for an
// 11-byte "hello world" at k=8 that's ~22 KiB of coefficients, so we use
// 512 KiB to have headroom.
func TestRoundTrip_EmbedExtract_AllK(t *testing.T) {
	message := []byte("hello world")
	password := "roundtrip-pw-all-k"

	for k := 1; k <= 8; k++ {
		t.Run("k="+itoaRT(k), func(t *testing.T) {
			coefficients := rtBuildCoefficients(512 * 1024)

			result, err := embed.EmbedWithOptions(
				coefficients,
				password,
				message,
				embed.EmbedOptions{ForceK: k},
			)
			if err != nil {
				t.Fatalf("embed failed for k=%d: %v", k, err)
			}
			if result.KParameter != k {
				t.Fatalf("embed: KParameter=%d, want %d", result.KParameter, k)
			}

			extracted, err := rtNewExtractor().Extract(coefficients, password)
			if err != nil {
				t.Fatalf("extract failed for k=%d: %v", k, err)
			}
			if extracted.K != k {
				t.Errorf("extract: K=%d, want %d", extracted.K, k)
			}
			if extracted.FileSize != len(message) {
				t.Errorf("extract: FileSize=%d, want %d", extracted.FileSize, len(message))
			}
			if !bytes.Equal(extracted.Data, message) {
				t.Errorf("extract: Data=%q, want %q", extracted.Data, message)
			}
		})
	}
}

// TestRoundTrip_EmbedExtract_VariousSizes covers a range of message sizes.
// We force k=1 for this table to keep extract's DoS ceiling generous
// (capacity ≈ len(coefs)/8 bytes at k=1, n=1). The embed package's
// auto-selection picks higher k values for small messages in a large buffer
// (because efficiency grows with k), but extract's current DoS ceiling is
// computed as len(coefs)/(8*n) — off by a factor of k relative to true
// matrix-encoding capacity — and rejects what the embedder accepts.
// Forcing k=1 sidesteps that guard so we can exercise the data-path round
// trip without entangling this test with the ceiling bug.
func TestRoundTrip_EmbedExtract_VariousSizes(t *testing.T) {
	sizes := []int{1, 16, 256, 1024}

	for _, size := range sizes {
		t.Run("size="+itoaRT(size), func(t *testing.T) {
			// At k=1 each message byte needs ~8 coefficients plus DC/zero
			// skips, so 256 KiB (~260K slots) clears the 1024-byte case with
			// room to spare.
			coefficients := rtBuildCoefficients(256 * 1024)

			// Deterministic, non-trivial message bytes so bit errors surface.
			message := make([]byte, size)
			for i := range message {
				message[i] = byte((i*31 + 7) & 0xFF)
			}

			password := "roundtrip-pw-size"

			result, err := embed.EmbedWithOptions(
				coefficients,
				password,
				message,
				embed.EmbedOptions{ForceK: 1},
			)
			if err != nil {
				t.Fatalf("embed failed for size=%d: %v", size, err)
			}
			if result.BytesEmbedded != size {
				t.Fatalf("embed: BytesEmbedded=%d, want %d", result.BytesEmbedded, size)
			}

			extracted, err := rtNewExtractor().Extract(coefficients, password)
			if err != nil {
				t.Fatalf("extract failed for size=%d: %v", size, err)
			}
			if extracted.FileSize != size {
				t.Errorf("extract: FileSize=%d, want %d", extracted.FileSize, size)
			}
			if !bytes.Equal(extracted.Data, message) {
				t.Errorf("extract: Data mismatch for size=%d\ngot:  %x\nwant: %x",
					size, extracted.Data, message)
			}
		})
	}
}

// TestRoundTrip_EmbedExtract_WrongPasswordFails embeds with password A and
// extracts with password B; extract MUST NOT return the original message.
// The extractor's header-validity gate (k range + fileSize ceiling) should
// normally reject the garbage header outright; if it happens to produce a
// "valid-shaped" payload, we still require that payload to differ from the
// original. A matching payload would mean the password has no effect on the
// ciphertext — an outright protocol break.
func TestRoundTrip_EmbedExtract_WrongPasswordFails(t *testing.T) {
	coefficients := rtBuildCoefficients(16 * 1024)
	message := []byte("hello world")

	_, err := embed.Embed(coefficients, "correct-password", message)
	if err != nil {
		t.Fatalf("embed failed: %v", err)
	}

	result, err := rtNewExtractor().Extract(coefficients, "wrong-password")
	if err != nil {
		// Expected path: header validation rejects the garbage k / fileSize.
		return
	}

	if bytes.Equal(result.Data, message) {
		t.Fatalf("wrong password returned correct plaintext — password is not protecting the payload")
	}
	t.Logf("wrong password produced non-matching garbage payload (len=%d, k=%d, fileSize=%d) — no error was surfaced",
		len(result.Data), result.K, result.FileSize)
}

// TestRoundTrip_EmbedExtract_Shrinkage exercises F5's shrinkage path. When
// the coefficient selected for modification has absolute value 1 and the
// algorithm needs to decrement it, the result (0) is indistinguishable from
// an originally-zero coefficient, so the encoder must re-embed the bit using
// the next available slot. If embed's shrinkage bookkeeping ever drifts out
// of sync with extract's implicit re-scan, the plaintext will come back
// corrupted here — a very specific class of regression the other tests miss
// because they use a magnitude-1-free coefficient buffer.
//
// We run across multiple k values because shrinkage interacts with matrix
// encoding at each k (different n = 2^k - 1 means different bit-change
// strategies). A failure at one k but not others would localize the bug.
func TestRoundTrip_EmbedExtract_Shrinkage(t *testing.T) {
	message := make([]byte, 128)
	for i := range message {
		message[i] = byte((i*37 + 11) & 0xFF)
	}
	password := "shrinkage-roundtrip-pw"

	for _, k := range []int{1, 3, 5, 7} {
		t.Run("k="+itoaRT(k), func(t *testing.T) {
			// Sized generously: at k=7, n=127, 128 bytes = 1024 bits needs
			// 1024/7 ≈ 147 codewords, each needing n=127 slots = ~18.6K slots
			// before shrinkage. Shrinkage burns ~50% of slots (half are ±1),
			// so budget double for safety: 1 MiB clears it comfortably even
			// after DC / zero / shrinkage skips.
			coefficients := rtBuildShrinkageCoefficients(1024 * 1024)

			result, err := embed.EmbedWithOptions(
				coefficients,
				password,
				message,
				embed.EmbedOptions{ForceK: k},
			)
			if err != nil {
				t.Fatalf("embed failed for k=%d with shrinkage-rich coefs: %v", k, err)
			}
			if result.ShrinkageCount == 0 {
				t.Errorf("expected shrinkage events for k=%d with ±1-rich coefs, got 0 — test is not exercising the intended path", k)
			}

			extracted, err := rtNewExtractor().Extract(coefficients, password)
			if err != nil {
				t.Fatalf("extract failed for k=%d (shrinkageCount=%d): %v",
					k, result.ShrinkageCount, err)
			}
			if extracted.K != k {
				t.Errorf("extract: K=%d, want %d", extracted.K, k)
			}
			if extracted.FileSize != len(message) {
				t.Errorf("extract: FileSize=%d, want %d", extracted.FileSize, len(message))
			}
			if !bytes.Equal(extracted.Data, message) {
				t.Errorf("extract: Data mismatch after shrinkage round-trip for k=%d (shrinkageCount=%d)\ngot:  %x\nwant: %x",
					k, result.ShrinkageCount, extracted.Data, message)
			}
		})
	}
}

// TestRoundTrip_EmbedExtract_LargeMessage scales the round-trip up to a size
// where buffer-boundary edge cases, header-vs-body XOR boundaries, and
// permutation wraparound become more likely to surface. 1 MiB of coefficients
// + 32 KiB of message data exercises the bulk NextBytesInto fast path and
// pushes the PRNG through enough state that any off-by-one in byte accounting
// between embed and extract is very likely to flip at least one byte in the
// extracted payload.
//
// Uses default (auto-selected) k so this test also validates that extract
// can decode whichever k embed chose under realistic conditions.
func TestRoundTrip_EmbedExtract_LargeMessage(t *testing.T) {
	const coefCount = 1024 * 1024 // 1 MiB of int16 slots = 2 MiB raw
	const messageSize = 32 * 1024 // 32 KiB

	coefficients := rtBuildCoefficients(coefCount)

	message := make([]byte, messageSize)
	for i := range message {
		// Deterministic but pseudo-random-looking pattern; any single-bit
		// flip in the round-trip will diverge from this with high probability.
		message[i] = byte((i*2654435761)>>16) ^ byte(i)
	}

	password := "large-roundtrip-pw"

	result, err := embed.Embed(coefficients, password, message)
	if err != nil {
		t.Fatalf("embed failed for large message: %v", err)
	}
	if result.BytesEmbedded != messageSize {
		t.Fatalf("embed: BytesEmbedded=%d, want %d", result.BytesEmbedded, messageSize)
	}

	extracted, err := rtNewExtractor().Extract(coefficients, password)
	if err != nil {
		t.Fatalf("extract failed for large message (auto-selected k=%d): %v",
			result.KParameter, err)
	}
	if extracted.FileSize != messageSize {
		t.Errorf("extract: FileSize=%d, want %d", extracted.FileSize, messageSize)
	}
	if extracted.K != result.KParameter {
		t.Errorf("extract: K=%d, want %d (embed's auto-selected value)",
			extracted.K, result.KParameter)
	}
	if !bytes.Equal(extracted.Data, message) {
		// Report first divergence index to help localize off-by-one bugs.
		diff := -1
		for i := range message {
			if i >= len(extracted.Data) || extracted.Data[i] != message[i] {
				diff = i
				break
			}
		}
		t.Errorf("extract: Data mismatch for large message (k=%d), first diff at byte %d",
			result.KParameter, diff)
	}
}

// TestRoundTrip_EmbedExtract_EmptyMessage locks in the contract for 0-byte
// messages. The current behaviour is:
//
//   - Embed accepts a 0-byte message (no explicit rejection in ValidateMessage)
//     and writes a header with fileSize=0, consuming only the header-XOR PRNG
//     bytes.
//   - Extract rejects fileSize<=0 with ErrInvalidFileSize, because a
//     zero-length extraction is ambiguous with a malformed header.
//
// If this asymmetry is ever resolved (either embed rejects empty, or extract
// accepts fileSize=0 and returns an empty payload), this test is the
// trip-wire: whichever direction the fix goes, the test needs to be updated
// deliberately, not silently.
func TestRoundTrip_EmbedExtract_EmptyMessage(t *testing.T) {
	coefficients := rtBuildCoefficients(16 * 1024)
	password := "empty-msg-pw"

	_, embedErr := embed.Embed(coefficients, password, []byte{})
	if embedErr != nil {
		// Alternate contract: embed rejects empty. Document which it is and
		// stop — no round-trip possible.
		t.Logf("embed rejected empty message with: %v (this is the current contract)", embedErr)
		return
	}

	extracted, err := rtNewExtractor().Extract(coefficients, password)
	if err == nil {
		// If extract ever starts accepting empty, require Data to actually be empty.
		if len(extracted.Data) != 0 {
			t.Fatalf("extract accepted empty-message header but returned %d bytes of data", len(extracted.Data))
		}
		t.Logf("extract now accepts empty messages (FileSize=%d) — update this test if the contract is intentional",
			extracted.FileSize)
		return
	}
	// Current expected path: extract returns ErrInvalidFileSize because
	// fileSize<=0 is rejected.
	if !errors.Is(err, ErrInvalidFileSize) {
		t.Fatalf("expected ErrInvalidFileSize for empty-message extract, got: %v", err)
	}
}

// TestRoundTrip_EmbedExtract_BinaryPayload embeds a 256-byte message whose
// bytes cover every possible value 0..255. This catches any code path that
// might treat a particular byte value specially — most obviously treating
// 0x00 as end-of-string, but also e.g. sign-extending a high byte somewhere.
// The extracted payload must match byte-for-byte over the full range.
func TestRoundTrip_EmbedExtract_BinaryPayload(t *testing.T) {
	coefficients := rtBuildCoefficients(64 * 1024)
	message := make([]byte, 256)
	for i := 0; i < 256; i++ {
		message[i] = byte(i)
	}
	password := "binary-payload-pw"

	// Force k=1 to stay well inside the extract ceiling for this coef count.
	_, err := embed.EmbedWithOptions(
		coefficients,
		password,
		message,
		embed.EmbedOptions{ForceK: 1},
	)
	if err != nil {
		t.Fatalf("embed failed for binary payload: %v", err)
	}

	extracted, err := rtNewExtractor().Extract(coefficients, password)
	if err != nil {
		t.Fatalf("extract failed for binary payload: %v", err)
	}
	if extracted.FileSize != len(message) {
		t.Errorf("extract: FileSize=%d, want %d", extracted.FileSize, len(message))
	}
	if !bytes.Equal(extracted.Data, message) {
		for i := range message {
			if i >= len(extracted.Data) {
				t.Fatalf("extract: truncated at byte %d (got len=%d, want len=%d)",
					i, len(extracted.Data), len(message))
			}
			if extracted.Data[i] != message[i] {
				t.Fatalf("extract: binary payload diverges at byte %d: got 0x%02X, want 0x%02X",
					i, extracted.Data[i], message[i])
			}
		}
	}
}

// rtNoBytesIntoRandomSource wraps an f5prng.RandomSource but deliberately
// does NOT implement f5prng.RandomSourceWithBytesInto. Consumers that
// type-assert for NextBytesInto will fall back to NextBytes on this wrapper.
//
// Used by TestRoundTrip_EmbedExtract_DifferentPermutators_SamePRNG to verify
// that the underlying PRNG byte stream is identical whether NextBytesInto is
// available or not — the invariant established by the "bulk XOR PRNG stream"
// fix in fisheryates and the matching fix in f5prng.SecureRandom.
type rtNoBytesIntoRandomSource struct {
	inner f5prng.RandomSource
}

func (r *rtNoBytesIntoRandomSource) Seed(seed []byte) error { return r.inner.Seed(seed) }
func (r *rtNoBytesIntoRandomSource) NextBytes(n int) []byte { return r.inner.NextBytes(n) }
func (r *rtNoBytesIntoRandomSource) NextInt() int32         { return r.inner.NextInt() }
func (r *rtNoBytesIntoRandomSource) Clear()                 { r.inner.Clear() }

// rtNoBytesIntoFactory returns rtNoBytesIntoRandomSource instances, so the
// extractor's type-assertion for RandomSourceWithBytesInto fails and it falls
// back to the NextBytes allocate-and-copy path.
type rtNoBytesIntoFactory struct{}

func (f *rtNoBytesIntoFactory) NewPRNG() f5prng.RandomSource {
	return &rtNoBytesIntoRandomSource{inner: f5prng.NewDefaultFactory().NewPRNG()}
}

// rtNewExtractorNoBytesInto builds an extractor whose injected PRNG does not
// expose NextBytesInto. If the extractor incorrectly depends on that
// zero-alloc fast path for byte-stream parity with embed, this extractor will
// fail to round-trip messages embedded via the standard f5prng DefaultFactory.
func rtNewExtractorNoBytesInto() *F5Extractor {
	hasher := &sha1HasherWrapper{hasher: sha1.NewSHA1(sha1.NewBigEndian())}
	permutator := &rtPassthroughPermutator{inner: fisheryates.NewFisherYates()}
	return NewExtractor(hasher, permutator,
		WithMaxFileSize(MaxFileSize),
		WithPRNGFactory(&rtNoBytesIntoFactory{}),
	)
}

// TestRoundTrip_EmbedExtract_DifferentPermutators_SamePRNG locks in the
// invariant that the NextBytesInto fast path produces a byte-for-byte
// identical PRNG stream to the NextBytes fallback. F5 depends on this
// equivalence in three places: permutation generation (fisheryates), header
// XOR (4 bytes), and body XOR (len(message) bytes). If any consumer decides
// independently whether to use NextBytesInto and they land on different
// branches, the two sides see different PRNG states and the message comes
// back corrupted — or extract rejects the header outright.
//
// We test four combinations of "has NextBytesInto" on embed and extract:
//
//	embed=default / extract=default        (both fast path — the happy path already covered by AllK)
//	embed=default / extract=NoBytesInto    (extract forced onto fallback)
//	embed=NoBytesInto / extract=default    (embed forced onto fallback)
//	embed=NoBytesInto / extract=NoBytesInto (both fallback)
//
// All four must succeed. A failure in any non-happy-path cell exposes a
// regression in the byte-stream-equivalence guarantee.
func TestRoundTrip_EmbedExtract_DifferentPermutators_SamePRNG(t *testing.T) {
	message := []byte("stream-equivalence-across-bytesinto-capability")
	password := "bytesinto-equivalence-pw"

	newDefaultPRNG := func() f5prng.RandomSource { return f5prng.NewDefaultFactory().NewPRNG() }
	newNoIntoPRNG := func() f5prng.RandomSource {
		return &rtNoBytesIntoRandomSource{inner: f5prng.NewDefaultFactory().NewPRNG()}
	}

	cases := []struct {
		makeEmbedPRNG func() f5prng.RandomSource
		makeExtractor func() *F5Extractor
		name          string
	}{
		{name: "embed=default,extract=default", makeEmbedPRNG: newDefaultPRNG, makeExtractor: rtNewExtractor},
		{name: "embed=default,extract=noBytesInto", makeEmbedPRNG: newDefaultPRNG, makeExtractor: rtNewExtractorNoBytesInto},
		{name: "embed=noBytesInto,extract=default", makeEmbedPRNG: newNoIntoPRNG, makeExtractor: rtNewExtractor},
		{name: "embed=noBytesInto,extract=noBytesInto", makeEmbedPRNG: newNoIntoPRNG, makeExtractor: rtNewExtractorNoBytesInto},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			coefficients := rtBuildCoefficients(64 * 1024)

			// Seed the embed PRNG with the RAW password bytes, exactly as Extract
			// does internally (real Westfeld f5.jar parity: SecureRandom.Seed
			// applies SHA-1, giving state = SHA-1(password)), so the embed and
			// extract permutations line up.
			prng := tc.makeEmbedPRNG()
			if err := prng.Seed([]byte(password)); err != nil {
				t.Fatalf("seed failed: %v", err)
			}
			defer prng.Clear()

			_, err := embed.EmbedWithRandomSource(
				coefficients,
				prng,
				message,
				embed.EmbedOptions{ForceK: 1},
			)
			if err != nil {
				t.Fatalf("embed failed: %v", err)
			}

			extracted, err := tc.makeExtractor().Extract(coefficients, password)
			if err != nil {
				t.Fatalf("extract failed: %v", err)
			}
			if !bytes.Equal(extracted.Data, message) {
				t.Fatalf("round-trip mismatch\ngot:  %q\nwant: %q", extracted.Data, message)
			}
		})
	}
}

// FuzzRoundTrip fuzzes the embed + extract round-trip. The fuzzer mutates
// both the payload and the password; for any input that embed accepts, the
// extracted plaintext MUST equal the original payload. Embed rejection for
// legitimate reasons (empty password, over-capacity payload) is tolerated
// via t.Skip so the fuzzer can focus on the data path, not input validation.
//
// The coefficient buffer is fixed (not fuzzed) — fuzzing it would mostly
// produce inputs where embed rejects for insufficient capacity or extract
// rejects for garbage headers, which isn't where bugs hide. The interesting
// variance is the payload/password pair feeding the XOR + matrix encoding.
func FuzzRoundTrip(f *testing.F) {
	// Hand-crafted seeds that exercise common pain points.
	f.Add([]byte("hello"), "password")
	f.Add([]byte{0}, "p")
	f.Add([]byte{0xFF, 0x00, 0xFF, 0x00}, "alternating-bytes")
	f.Add([]byte("\x00\x01\x02\x03\xFD\xFE\xFF"), "edges")

	f.Fuzz(func(t *testing.T, message []byte, password string) {
		// Keep runtime per-iteration bounded.
		if len(message) > 256 {
			message = message[:256]
		}
		if password == "" {
			t.Skip("empty password is rejected by embed — not a round-trip case")
		}
		if len(message) == 0 {
			// Empty message: extract rejects fileSize=0 by design, covered
			// by TestRoundTrip_EmbedExtract_EmptyMessage. Skip so the fuzzer
			// doesn't fixate on a known asymmetry.
			t.Skip("empty message is a documented asymmetry, not a round-trip target")
		}

		coefficients := rtBuildCoefficients(64 * 1024)

		result, err := embed.EmbedWithOptions(
			coefficients,
			password,
			message,
			embed.EmbedOptions{ForceK: 1},
		)
		if err != nil {
			// Embed legitimately rejected this input (e.g. capacity, password
			// validation). Not a round-trip failure.
			t.Skip("embed rejected input:", err)
		}

		extracted, err := rtNewExtractor().Extract(coefficients, password)
		if err != nil {
			t.Fatalf("extract failed after successful embed (k=%d, len=%d, shrinkage=%d): %v",
				result.KParameter, len(message), result.ShrinkageCount, err)
		}
		if extracted.FileSize != len(message) {
			t.Fatalf("extract FileSize=%d, want %d (message len)",
				extracted.FileSize, len(message))
		}
		if !bytes.Equal(extracted.Data, message) {
			t.Fatalf("round-trip mismatch (k=%d, shrinkage=%d)\ngot:  %x\nwant: %x",
				result.KParameter, result.ShrinkageCount, extracted.Data, message)
		}
	})
}

// itoaRT is a minimal int→string helper for subtest names. strconv is
// deliberately kept out of this file so the test dependency surface is just
// the packages under test.
func itoaRT(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
