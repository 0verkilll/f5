// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"sync"

	"github.com/0verkilll/f5core"
	"github.com/0verkilll/f5prng"
	"github.com/0verkilll/securerandom"

	coef "github.com/0verkilll/f5/internal/coefficient"
)

// F5Extractor implements the F5 steganographic extraction algorithm.
//
// This implementation follows the SOLID Adapter pattern, using dependency
// injection for all cryptographic and algorithmic components. The extractor
// coordinates the F5 algorithm's steps:
//
//  1. Convert password to seed and initialize PRNG
//  2. Generate Fisher-Yates permutation of coefficients
//  3. Extract 32-bit header (k parameter and file size)
//  4. XOR header with PRNG bytes
//  5. Extract message using matrix encoding
//  6. XOR message bytes with PRNG stream
//
// The algorithm matches the Java F5 implementation exactly, including:
//   - Signed arithmetic for PRNG and XOR operations
//   - DC coefficient skipping (multiples of 64)
//   - De-zigzag transformation for JPEG blocks
//   - Matrix encoding with Hamming codes
//
// Dependencies are injected to enable testing and portability to other
// languages (TypeScript, Rust, JavaScript, WebAssembly).
//
// Thread Safety: Each extraction creates a fresh PRNG instance, eliminating
// shared mutable state and making the extractor fully thread-safe. When
// WithPermutationPool is enabled, the shared sync.Pool is the only
// cross-call mutable state and it is safe for concurrent use by design.
type F5Extractor struct {
	hasher      Hasher
	permutator  Permutator
	prngFactory PRNGFactory

	// cachedHasherAdapter holds a single stateless *hasherAdapter wrapping
	// the configured Hasher. hasherAdapter carries no state between calls
	// (Sum is a pure function of its input), so one instance is safely
	// shared across every Extract call on this extractor — including across
	// goroutines. Caching it avoids a heap allocation per Extract on the
	// backward-compatible no-PRNGFactory path.
	cachedHasherAdapter *hasherAdapter

	// permPool is an optional sync.Pool of []int permutation buffers. It is
	// nil by default (each Extract allocates its own permutation). When
	// WithPermutationPool is enabled, buffers are reused across calls —
	// critical for bruteforce workloads that hammer Extract with the same
	// coefficient count thousands of times per second.
	//
	// The pool stores *[]int rather than []int so that Put doesn't box the
	// slice header on every release (sync.Pool.Put takes interface{}).
	permPool *sync.Pool

	// maxFileSize caps the extracted file size advertised by the header,
	// guarding against memory-exhaustion from crafted headers.
	maxFileSize int
}

// Option is a functional option for configuring F5Extractor.
type Option func(*F5Extractor)

// WithMaxFileSize sets the maximum allowed file size for extraction.
// If the extracted file size exceeds this limit, Extract returns ErrInvalidFileSize.
//
// Default: MaxFileSize (10MB)
//
// Example:
//
//	extractor := extract.NewExtractor(hasher, permutator,
//	    extract.WithMaxFileSize(5 * 1024 * 1024)) // 5MB limit
func WithMaxFileSize(size int) Option {
	return func(e *F5Extractor) {
		if size > 0 {
			e.maxFileSize = size
		}
	}
}

// WithPRNGFactory sets a factory for creating PRNG instances during extraction.
// When a PRNGFactory is provided, the Extract method will use factory-created
// PRNGs instead of the internal securerandom implementation.
//
// The factory parameter accepts f5prng.PRNGFactory (or the type alias PRNGFactory)
// to enable seamless integration with the unified f5prng package.
//
// This enables:
//   - Custom PRNG implementations for testing with mock PRNGs
//   - Consistent PRNG behavior across embed/extract operations
//   - Dependency injection from higher-level packages (e.g., f5stegokit)
//
// If no PRNGFactory is provided (or nil is passed), the extractor falls back
// to creating securerandom.SecureRandom instances internally for backward
// compatibility.
//
// The factory-created PRNG will be seeded with the password bytes during
// extraction. The factory should return fresh, uninitialized PRNG instances.
//
// Example with f5prng:
//
//	factory := f5prng.NewDefaultFactory()
//	extractor := extract.NewExtractor(hasher, permutator,
//	    extract.WithPRNGFactory(factory))
//	result, err := extractor.Extract(coefficients, password)
func WithPRNGFactory(factory PRNGFactory) Option {
	return func(e *F5Extractor) {
		e.prngFactory = factory
	}
}

// WithPermutationPool enables a sync.Pool of permutation buffers shared by
// this extractor. This eliminates the per-call []int allocation for the
// Fisher-Yates permutation, which for a 256K-coefficient image is a 2 MB
// allocation PER Extract call.
//
// Recommended for:
//   - Bruteforce / dictionary-attack workloads that call Extract in a tight
//     loop against the same image (same coefficient count).
//   - Any batch extraction scenario where the same *F5Extractor processes
//     many images of similar size.
//
// Not recommended for one-shot extractions: the pool's bookkeeping overhead
// does not pay off if only a handful of calls are made.
//
// The pool is safe for concurrent use. Each Extract call Gets a buffer,
// passes it to the permutator (which may reuse or grow it), and Puts the
// resulting buffer back on return. Buffers of different sizes may end up in
// the pool; GenerateInto handles growing as needed.
//
// Example:
//
//	extractor := extract.NewExtractor(hasher, permutator,
//	    extract.WithPermutationPool())
//	for _, candidate := range candidates {
//	    result, err := extractor.Extract(coefficients, candidate)
//	    // ...
//	}
func WithPermutationPool() Option {
	return func(e *F5Extractor) {
		e.permPool = &sync.Pool{
			New: func() any {
				// Store *[]int so Put doesn't box the slice header. The
				// initial New returns an empty slice; it will be grown by
				// fisheryates.GenerateInto on first use.
				buf := make([]int, 0)
				return &buf
			},
		}
	}
}

// NewExtractor creates a new F5 message extractor with injected dependencies.
//
// Parameters:
//   - hasher: SHA1 hasher for PRNG seeding (used when no PRNGFactory is provided)
//   - permutator: Fisher-Yates permutation generator
//   - opts: Optional configuration options (e.g., WithMaxFileSize, WithPRNGFactory)
//
// Returns an *F5Extractor that implements the Extractor interface.
//
// Note: This extractor is fully thread-safe. Each password test creates a fresh
// PRNG instance, eliminating shared mutable state.
//
// Example:
//
//	extractor := extract.NewExtractor(sha1Hasher, fisherYates)
//	result, err := extractor.Extract(coefficients, "password")
//
//	// With PRNGFactory for dependency injection (recommended):
//	factory := f5prng.NewDefaultFactory()
//	extractor := extract.NewExtractor(sha1Hasher, fisherYates,
//	    extract.WithPRNGFactory(factory))
func NewExtractor(hasher Hasher, permutator Permutator, opts ...Option) *F5Extractor {
	e := &F5Extractor{
		hasher:      hasher,
		permutator:  permutator,
		maxFileSize: MaxFileSize,
	}

	// Pre-build the stateless hasher adapter once. Every Extract call on the
	// no-PRNGFactory path would otherwise allocate a fresh &hasherAdapter
	// (16 bytes, but escape-to-heap on each call); sharing one instance is
	// safe because hasherAdapter.Sum is purely a function of its input.
	if hasher != nil {
		e.cachedHasherAdapter = &hasherAdapter{hasher: hasher}
	}

	for _, opt := range opts {
		opt(e)
	}

	return e
}

// Extract extracts a hidden message from JPEG DCT coefficients using F5 steganography.
//
// The method performs the complete F5 extraction algorithm:
//  1. Seeds PRNG with password
//  2. Generates coefficient permutation
//  3. Extracts and decodes 32-bit header
//  4. Extracts message using matrix encoding
//  5. XORs message with PRNG stream
//
// PRNG Source:
// If a PRNGFactory was provided via WithPRNGFactory, the factory-created PRNG
// is used. Otherwise, an internal securerandom.SecureRandom is created using
// the hasher for backward compatibility.
//
// Parameters:
//   - coefficients: Quantized DCT coefficients from JPEG
//   - password: Password used for extraction (matches embedding password)
//
// Returns:
//   - *ExtractionResult: Contains extracted data, k parameter, and file size
//   - error: Any extraction errors (invalid header, insufficient coefficients, etc.)
//
// Errors:
//   - ErrNoCoefficients: coefficients slice is empty
//   - ErrEmptyPassword: password string is empty
//   - ErrInsufficientCoefficients: not enough coefficients for extraction
//   - ErrInvalidKParameter: k parameter outside valid range (1-8)
//   - ErrInvalidFileSize: file size is invalid (zero, negative, or too large)
//   - ErrIncompleteExtraction: extraction did not complete successfully
func (f *F5Extractor) Extract(coefficients []int16, password string) (*ExtractionResult, error) {
	// Validate inputs
	if len(coefficients) == 0 {
		return nil, ErrNoCoefficients
	}
	if password == "" {
		return nil, ErrEmptyPassword
	}

	log().Debug("Starting F5 extraction",
		"coefficients", len(coefficients),
		"password_length", len(password))

	// Step 1: Create fresh PRNG for this password (thread-safe - no shared state)
	// Use factory-created PRNG if available, otherwise fall back to internal securerandom.
	// Seed errors are surfaced — an ignored error here could mask a miscomputed key
	// and produce garbage extraction output.
	//
	// Seed with the RAW password bytes. The original Westfeld f5.jar (the real
	// reference) constructs its PRNG as `new SecureRandom(password.getBytes())`;
	// Java's SHA1PRNG engineSetSeed then derives state = SHA-1(password). Our
	// securerandom.Seed applies that same internal SHA-1, so passing the raw
	// password bytes yields state = SHA-1(password) — byte-parity with f5.jar.
	//
	// Do NOT pre-hash here (e.g. sha1.Sum(password)): that produces
	// state = SHA-1(SHA-1(password)), a double hash that matches neither real
	// f5.jar nor any image embedded by it, and derives the wrong permutation.
	var random f5prng.RandomSource
	if f.prngFactory != nil {
		random = f.prngFactory.NewPRNG()
		if err := random.Seed([]byte(password)); err != nil {
			return nil, NewValidationErrorWithSentinel(ErrKeySeedingFailed, ErrSeedingFailed, err)
		}
	} else {
		// Backward compatible path: use internal securerandom with the cached
		// (stateless) hasher adapter. Reusing f.cachedHasherAdapter avoids a
		// per-call heap allocation without compromising thread safety — every
		// goroutine calling Extract concurrently reads through the same
		// adapter, which delegates to f.hasher.Sum (also stateless).
		sr := securerandom.NewSecureRandom(f.cachedHasherAdapter)
		if err := sr.Seed([]byte(password)); err != nil {
			return nil, NewValidationErrorWithSentinel(ErrKeySeedingFailed, ErrSeedingFailed, err)
		}
		// Cache the zero-alloc NextBytesInto fast-path assertion once. The
		// concrete return from NewSecureRandom always satisfies this interface;
		// the type-assert is defensive (no fallback cost if it ever stops).
		bi, _ := sr.(securerandom.RandomSourceWithBytesInto) //nolint:errcheck // optional fast-path interface; nil ok means fall back to NextBytes
		random = &secureRandomAdapter{sr: sr, bytesInto: bi}
	}

	// Hoist the type-assertion for the zero-alloc NextBytesInto path out of any
	// hot inner loop. bytesInto is nil for custom PRNGs that implement only
	// NextBytes; downstream callees branch once on this pointer rather than
	// performing the interface-to-interface assertion per byte.
	bytesInto, _ := random.(f5prng.RandomSourceWithBytesInto) //nolint:errcheck // optional fast-path interface; nil ok means fall back to NextBytes

	// Step 2: Generate permutation using Fisher-Yates.
	// The PRNG is consumed during permutation generation.
	//
	// When WithPermutationPool is enabled, we draw the starting buffer from
	// the pool so repeated Extract calls on the same image size reuse a
	// single []int allocation. fisheryates.GenerateInto resizes the buffer
	// if needed; the returned slice is what we Put back on return.
	var permBufPtr *[]int
	var startBuf []int
	if f.permPool != nil {
		permBufPtr = f.permPool.Get().(*[]int) //nolint:errcheck // pool only ever holds *[]int
		startBuf = *permBufPtr
	}

	permutation, err := f.permutator.GenerateInto(startBuf, len(coefficients), random)
	if err != nil {
		// On error we still want to release the starter buffer back to the
		// pool so the allocation isn't thrown away.
		if permBufPtr != nil {
			*permBufPtr = startBuf
			f.permPool.Put(permBufPtr)
		}
		return nil, NewValidationErrorWithSentinel(ErrKeyPermutationFailed, ErrInsufficientCoefficients, err)
	}

	// Defer returning the permutation buffer to the pool. This runs on every
	// exit path (success or validation failure below), so bruteforce rejects
	// get the pool benefit too.
	if f.permPool != nil {
		defer func() {
			*permBufPtr = permutation
			f.permPool.Put(permBufPtr)
		}()
	}

	// Step 3: Extract header bits from coefficients BEFORE getting XOR bytes
	// This is important because the header bits must be extracted first
	headerBits, coefficientIndex, err := f.extractHeader(coefficients, permutation)
	if err != nil {
		return nil, err
	}

	// Step 4: Get 4 XOR bytes from PRNG in one call (AFTER header extraction).
	// Bulk generation avoids four slice-allocation interface dispatches. The
	// PRNG state continues from permutation generation — consuming 4 bytes
	// bulk produces the same byte stream as 4 single NextBytes(1) calls.
	var headerXor [4]byte
	if bytesInto != nil {
		//nolint:errcheck // NextBytesInto fills a fixed-size local buffer and cannot fail here
		_ = bytesInto.NextBytesInto(headerXor[:])
	} else {
		copy(headerXor[:], random.NextBytes(4))
	}

	// Step 5: XOR header with PRNG bytes (little-endian accumulation).
	// This must happen AFTER extracting header bits. The byte->int8
	// reinterpretation is the intended Java-parity sign extension.
	headerBits ^= int(int8(headerXor[0]))       //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity
	headerBits ^= int(int8(headerXor[1])) << 8  //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity
	headerBits ^= int(int8(headerXor[2])) << 16 //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity
	headerBits ^= int(int8(headerXor[3])) << 24 //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity

	// Step 6: Extract k parameter and file size.
	// Do NOT mask with % 32 — doing so silently aliases k values 32..255 down
	// into [0,31], which would sneak past the validity check below. Take the
	// raw unsigned byte so the MinKParameter/MaxKParameter gate rejects
	// out-of-range k explicitly (and fails bruteforce attempts faster).
	k := (headerBits >> 24) & 0xFF
	fileSize := headerBits & 0x7FFFFF

	// Debug log intentionally does not include k / fileSize / xor bytes — those
	// are password-derived intermediates and leaking them into logs during a
	// bruteforce attempt turns the log sink into an oracle.
	log().Debug("Header decoded")

	// Step 7a: Validate k BEFORE any work that depends on k (allocations,
	// matrix-encoding setup). For the bruteforce-rejection hot path this
	// short-circuits ~every wrong candidate on the cheapest check available.
	if k < MinKParameter || k > MaxKParameter {
		return nil, NewValidationErrorWithSentinel(ErrKeyInvalidKParameter, ErrInvalidKParameter, k, MinKParameter, MaxKParameter)
	}

	// Step 7b: Validate fileSize sign and configured ceiling.
	if fileSize <= 0 {
		return nil, NewValidationErrorWithSentinel(ErrKeyInvalidFileSize, ErrInvalidFileSize, fileSize, f.maxFileSize)
	}
	if fileSize > f.maxFileSize {
		return nil, NewValidationErrorWithSentinel(ErrKeyFileSizeExceedsMax, ErrInvalidFileSize, fileSize, f.maxFileSize)
	}

	// Step 7c: DoS guard. A crafted header can claim fileSize up to 2^23-1
	// (~8MB) regardless of how many coefficients we actually have. If the
	// image cannot possibly encode that many bytes under the advertised k,
	// reject BEFORE allocating xorStream = make([]byte, fileSize) and the
	// extractedData buffer. This is the corrupt-header / attacker-header
	// path; legitimate embeds always satisfy the inequality.
	//
	// Upper bound: under F5 matrix encoding, n=2^k-1 coefficient slots
	// embed k bits (not 1 bit — the prior formula here was off by a factor
	// of k and rejected legitimate extractions, notably every k>=2 message
	// that isn't tiny). So bits_capacity = len(coefs) * k / n, and the byte
	// capacity is that divided by 8. Zeros and DC slots are skipped which
	// only tightens the bound, making this a safe conservative ceiling.
	// Anything larger is impossible by construction.
	n := (1 << k) - 1
	maxBytesFromCoefs := (len(coefficients) * k) / (8 * n)
	if fileSize > maxBytesFromCoefs+1 {
		return nil, NewValidationErrorWithSentinel(ErrKeyFileSizeExceedsMax, ErrInvalidFileSize, fileSize, maxBytesFromCoefs+1)
	}

	// Step 8: Extract message using matrix encoding
	message, err := f.extractMessage(coefficients, permutation, coefficientIndex, k, fileSize, random, bytesInto)
	if err != nil {
		return nil, err
	}

	log().Debug("Extraction complete",
		"extracted_bytes", len(message),
		"expected_bytes", fileSize)

	return &ExtractionResult{
		Data:     message,
		K:        k,
		FileSize: fileSize,
	}, nil
}

// ExtractBytes is a convenience method that extracts only the message bytes.
// This is useful for simple use cases where only the extracted data is needed.
//
// Parameters:
//   - coefficients: Quantized DCT coefficients from JPEG
//   - password: Password used for extraction
//
// Returns:
//   - []byte: The extracted message bytes
//   - error: Any extraction errors
//
// Example:
//
//	data, err := extractor.ExtractBytes(coefficients, "password")
//	if err != nil {
//	    log.Fatal(err)
//	}
//	fmt.Println(string(data))
func (f *F5Extractor) ExtractBytes(coefficients []int16, password string) ([]byte, error) {
	result, err := f.Extract(coefficients, password)
	if err != nil {
		return nil, err
	}
	return result.Data, nil
}

// extractHeader extracts the 32-bit header from the first 32 usable coefficients.
//
// The header contains:
//   - Bits 0-22 (23 bits): File size in bytes
//   - Bits 24-31 (8 bits): k parameter for matrix encoding
//
// Returns the header as an integer, the coefficient index after extraction, and any error.
func (f *F5Extractor) extractHeader(coefficients []int16, permutation []int) (headerBits, nextCoeffIndex int, err error) {
	headerBits = 0
	coefficientIndex := 0
	bitsExtracted := 0

	for bitsExtracted < 32 && coefficientIndex < len(permutation) {
		// Get permuted index
		shuffled := permutation[coefficientIndex]
		coefficientIndex++

		// Skip DC coefficients (first coefficient of each 8x8 block)
		if shuffled%64 == 0 {
			continue
		}

		// Apply de-zigzag transformation using f5core.DeZigZag directly
		zigzag := shuffled - shuffled%64 + f5core.DeZigZag[shuffled%64]

		if zigzag >= len(coefficients) {
			continue
		}

		coefficient := coefficients[zigzag]
		if coefficient == 0 {
			continue // Skip zero coefficients
		}

		// Extract bit using the shared GetStegoBit function from coefficient.go
		// which delegates to f5coefficient.GetStegoBit
		bit := coef.GetStegoBit(coefficient)

		// Add bit to header
		headerBits |= bit << bitsExtracted
		bitsExtracted++
	}

	if bitsExtracted < 32 {
		return 0, 0, NewValidationErrorWithSentinel(ErrKeyInsufficientCoeffs, ErrInsufficientCoefficients, 32, bitsExtracted)
	}

	return headerBits, coefficientIndex, nil
}

// singleByteScratchPool supplies *[1]byte scratch arrays for the single-byte
// NextBytesInto call path. The pooled allocation keeps the buffer on the
// heap (unavoidable since it is passed through an interface method, which
// forces escape analysis to assume the callee retains a reference), but
// reusing one buffer across calls drops the steady-state alloc count to
// zero in the fast path.
var singleByteScratchPool = sync.Pool{
	New: func() any { return new([1]byte) },
}

// nextSignedByte gets the next byte from the PRNG as a signed integer.
//
// This matches Java's behavior where bytes are signed (-128 to 127).
// The returned value is sign-extended to int for XOR operations.
//
// The conversion uses int(int8(bytes[0])) to properly handle sign extension:
//   - Byte 0x00 -> int 0
//   - Byte 0x7F -> int 127
//   - Byte 0x80 -> int -128
//   - Byte 0xFF -> int -1
//
// Callers on a hot path should prefer nextSignedByteInto (below) after hoisting
// the type assertion out of the loop; this fallback path retains the slower
// allocate-and-return contract for mock PRNGs that implement only NextBytes.
func (f *F5Extractor) nextSignedByte(random f5prng.RandomSource) int {
	if into, ok := random.(f5prng.RandomSourceWithBytesInto); ok {
		// Reuse a pooled *[1]byte scratch buffer. See singleByteScratchPool
		// docstring for why heap allocation is unavoidable through the
		// interface dispatch — pooling is what reclaims the alloc.
		buf := singleByteScratchPool.Get().(*[1]byte) //nolint:errcheck // pool only ever holds *[1]byte
		//nolint:errcheck // NextBytesInto fills a 1-byte buffer and cannot fail here
		_ = into.NextBytesInto(buf[:])
		v := int(int8(buf[0])) //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity
		singleByteScratchPool.Put(buf)
		return v
	}
	bytes := random.NextBytes(1)
	return int(int8(bytes[0])) //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity
}

// nextSignedByteInto is the zero-allocation fast path for PRNGs that already
// satisfy f5prng.RandomSourceWithBytesInto. Callers should hoist the type
// assertion outside their tight loop and call this directly.
//
// In steady state this function allocates zero bytes: the *[1]byte scratch
// buffer is reused from a package-level sync.Pool. The first call per pool
// slot pays for one heap allocation; subsequent calls reuse it.
func (f *F5Extractor) nextSignedByteInto(into f5prng.RandomSourceWithBytesInto) int {
	buf := singleByteScratchPool.Get().(*[1]byte) //nolint:errcheck // pool only ever holds *[1]byte
	//nolint:errcheck // NextBytesInto fills a 1-byte buffer and cannot fail here
	_ = into.NextBytesInto(buf[:])
	v := int(int8(buf[0])) //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity
	singleByteScratchPool.Put(buf)
	return v
}

// extractMessage extracts the hidden message using F5 matrix encoding.
//
// F5 uses matrix encoding with parameter k to embed k bits in n=2^k-1 coefficients.
// This provides better efficiency than simple LSB embedding.
//
// Parameters:
//   - coefficients: DCT coefficients
//   - permutation: Fisher-Yates permutation
//   - startIndex: Coefficient index to start from (after header)
//   - k: Matrix encoding parameter (1-8)
//   - fileSize: Expected message size in bytes
//   - random: PRNG for XOR stream
//   - bytesInto: hoisted fast-path reference (may be nil); when non-nil the
//     zero-allocation NextBytesInto API is used for the XOR stream.
//
// Returns the extracted message bytes or an error.
func (f *F5Extractor) extractMessage(
	coefficients []int16,
	permutation []int,
	startIndex int,
	k int,
	fileSize int,
	random f5prng.RandomSource,
	bytesInto f5prng.RandomSourceWithBytesInto,
) ([]byte, error) {
	n := (1 << k) - 1 // n = 2^k - 1

	// Pre-generate the PRNG XOR byte stream in bulk, and allocate backing
	// storage for the returned message in a single make() call. Extraction
	// always consumes exactly fileSize bytes for XOR and produces exactly
	// fileSize bytes of output; fusing both into one 2*fileSize allocation
	// drops the extractMessage allocation count from 2 to 1.
	//
	// The caller already applied the fileSize DoS ceiling in Extract(), so
	// this allocation is bounded.
	//
	// Fall back to two separate allocations on the rare mock-PRNG path that
	// doesn't implement RandomSourceWithBytesInto — in that case NextBytes
	// owns its own allocation and can't be pointed at a caller buffer.
	var xorStream []byte
	var extractedData []byte
	if bytesInto != nil {
		combined := make([]byte, fileSize*2)
		// xorStream uses [0:fileSize] with cap=fileSize to prevent any
		// accidental append from clobbering extractedData's region.
		xorStream = combined[:fileSize:fileSize]
		// extractedData starts empty (len=0) but has cap=fileSize in the
		// [fileSize:2*fileSize] region. Appends fill it without reallocating.
		extractedData = combined[fileSize : fileSize : fileSize*2]
		//nolint:errcheck // NextBytesInto fills the bounded xorStream and cannot fail here
		_ = bytesInto.NextBytesInto(xorStream)
	} else {
		xorStream = random.NextBytes(fileSize)
		extractedData = make([]byte, 0, fileSize)
	}

	// Initialize extraction state
	currentByte := 0
	bitsInByte := 0
	coefficientIndex := startIndex

	// Matrix encoding mode (k > 0, which is always true since k >= 1)
	for len(extractedData) < fileSize && coefficientIndex < len(permutation) {
		// Collect n coefficients for matrix decoding
		// The hash is computed using Hamming code positions (1-indexed)
		hash := 0
		collectedCount := 0

		for collectedCount < n && coefficientIndex < len(permutation) {
			shuffled := permutation[coefficientIndex]
			coefficientIndex++

			// Skip DC coefficients
			if shuffled%64 == 0 {
				continue
			}

			// Apply de-zigzag using f5core.DeZigZag directly
			zigzag := shuffled - shuffled%64 + f5core.DeZigZag[shuffled%64]

			if zigzag >= len(coefficients) {
				continue
			}

			coefficient := coefficients[zigzag]
			if coefficient == 0 {
				continue
			}

			// We have a valid coefficient - increment count first (1-indexed position)
			collectedCount++

			// Use the shared GetStegoBit function from coefficient.go
			// which delegates to f5coefficient.GetStegoBit
			bit := coef.GetStegoBit(coefficient)

			// XOR with position in code word (1-indexed)
			if bit == 1 {
				hash ^= collectedCount
			}
		}

		// Extract k bits from hash
		for bitPos := 0; bitPos < k && len(extractedData) < fileSize; bitPos++ {
			bit := (hash >> bitPos) & 1
			currentByte |= bit << bitsInByte
			bitsInByte++

			if bitsInByte == 8 {
				// XOR with the next pre-generated PRNG byte (Java parity:
				// bytes are sign-extended as int8 before XOR).
				xorByte := int(int8(xorStream[len(extractedData)]))              //nolint:gosec // G115: intentional signed byte reinterpretation for Java parity
				extractedData = append(extractedData, byte(currentByte^xorByte)) //nolint:gosec // G115: low 8 bits form the output byte by construction
				currentByte = 0
				bitsInByte = 0
			}
		}
	}

	// Validate extraction completeness
	if len(extractedData) < fileSize {
		return nil, NewValidationErrorWithSentinel(ErrKeyIncompleteExtraction, ErrIncompleteExtraction, len(extractedData), fileSize)
	}

	return extractedData, nil
}

// hasherAdapter wraps extract.Hasher to implement securerandom.Hasher.
//
// hasherAdapter carries no state across method calls: Sum is a pure function
// of its input (it delegates to the injected Hasher), and Reset/BlockSize/Size
// return constants. The F5Extractor caches a single instance per extractor and
// shares it across all Extract calls (and goroutines) — see F5Extractor.cachedHasherAdapter.
type hasherAdapter struct {
	hasher Hasher
}

// Sum computes the hash of the input data.
func (h *hasherAdapter) Sum(data []byte) ([]byte, error) {
	return h.hasher.Sum(data), nil
}

// Reset is a no-op since extract.Hasher doesn't have Reset.
func (h *hasherAdapter) Reset() {
	// No-op - included for interface compliance
	_ = h.hasher
}

// BlockSize returns the SHA-1 block size (64 bytes).
func (h *hasherAdapter) BlockSize() int {
	return 64
}

// Size returns the SHA-1 output size (20 bytes).
func (h *hasherAdapter) Size() int {
	return 20
}

// secureRandomAdapter wraps securerandom.RandomSource to implement f5prng.RandomSource.
// This adapter is used for backward compatibility when no PRNGFactory is provided.
//
// bytesInto caches the optional securerandom.RandomSourceWithBytesInto fast-path
// assertion, resolved once at construction in Extract(). Exposing NextBytesInto
// at the adapter level lets the extractor's inner loops hit the zero-allocation
// PRNG path without re-asserting per call, and prevents the default (no
// PRNGFactory) path from silently falling back to per-call []byte allocations.
// A nil bytesInto indicates the underlying source is a custom mock that only
// implements NextBytes (rare).
type secureRandomAdapter struct {
	sr        securerandom.RandomSource
	bytesInto securerandom.RandomSourceWithBytesInto
}

// Seed initializes the PRNG with the given seed bytes. Passes through any
// hash-computation error surfaced by the underlying securerandom.Seed.
func (a *secureRandomAdapter) Seed(seed []byte) error {
	return a.sr.Seed(seed)
}

// NextBytes generates and returns n random bytes.
func (a *secureRandomAdapter) NextBytes(n int) []byte {
	return a.sr.NextBytes(n)
}

// NextBytesInto forwards to the underlying securerandom source when it
// implements the zero-allocation NextBytesInto extension. Without this
// method, extractor.go's type-assertion for f5prng.RandomSourceWithBytesInto
// would fail on the adapter itself and the XOR-stream + header-XOR paths
// would silently allocate a []byte per call (at 4 bytes for the header and
// fileSize bytes for the message XOR stream).
//
// When the underlying source does not satisfy RandomSourceWithBytesInto
// (e.g. a test mock), we fall back to copying from a regular NextBytes call
// so the adapter's fast-path contract still holds for callers.
func (a *secureRandomAdapter) NextBytesInto(dst []byte) error {
	if a.bytesInto != nil {
		return a.bytesInto.NextBytesInto(dst)
	}
	// Fallback: preserves the Java-compatible byte stream at the cost of
	// one allocation per call. Only reachable for non-stdlib securerandom
	// sources that predate the NextBytesInto extension.
	copy(dst, a.sr.NextBytes(len(dst)))
	return nil
}

// NextInt generates and returns the next random 32-bit integer.
func (a *secureRandomAdapter) NextInt() int32 {
	return a.sr.NextInt()
}

// Clear securely zeros the internal state.
// This delegates to the underlying securerandom.RandomSource.Clear() if available.
func (a *secureRandomAdapter) Clear() {
	a.sr.Clear()
}
