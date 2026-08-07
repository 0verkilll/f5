// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"sort"
	"strings"

	"github.com/0verkilll/jpeg"
)

// encoderProfile names a re-encode configuration that mimics a real JPEG
// encoder's output STRUCTURE (Huffman tables, scan layout, markers) while
// preserving the exact quantized DCT coefficients it is fed. Because F5 lives in
// those coefficient values, the payload survives the re-encode and the result
// lacks the f5.jar/PixelKnot encoder fingerprint — so a carrier produced here
// exercises the cross-encoder (non-f5.jar) detection path: low structural score,
// neural/β unchanged. Used by `f5 embed-x` to generate non-standard-encoder F5
// test data.
//
// Only coefficient-PRESERVING encoder features are mimicked. Trellis
// quantization and any re-quantization (mozjpeg's signature optimizations) would
// alter coefficient values and destroy the payload, so they are deliberately not
// applied — the profiles reproduce structure, not rate-distortion optimization.
type encoderProfile struct {
	opts jpeg.EncoderOptions
	desc string
}

// encoderProfiles is the registry of named re-encode profiles. The cover's own
// quantization tables are preserved (so the image stays valid and the F5
// coefficients are untouched); only the encoder STRUCTURE varies. Trellis
// quantization / deringing — mozjpeg's coefficient-ALTERING optimizations — are
// never applied, so the payload always survives (the generators self-verify).
var encoderProfiles = map[string]encoderProfile{
	"libjpeg": {
		desc: "libjpeg/-turbo baseline, optimized Huffman, no JFIF comment",
		opts: jpeg.EncoderOptions{OptimizeHuffman: true, DisableComment: true},
	},
	"baseline": {
		desc: "plain baseline, standard Annex-K Huffman, no comment",
		opts: jpeg.EncoderOptions{DisableComment: true},
	},
	"baseline-restart": {
		desc: "baseline with restart markers (camera/scanner style), optimized Huffman",
		opts: jpeg.EncoderOptions{OptimizeHuffman: true, DisableComment: true, RestartInterval: 1},
	},
	"mozjpeg": {
		desc: "mozjpeg-style PROGRESSIVE (SOF2), optimized Huffman, no comment (trellis/deringing skipped — coefficient-preserving)",
		opts: jpeg.EncoderOptions{Progressive: true, OptimizeHuffman: true, DisableComment: true},
	},
	"progressive": {
		desc: "generic progressive (SOF2), optimized Huffman, no comment",
		opts: jpeg.EncoderOptions{Progressive: true, OptimizeHuffman: true, DisableComment: true},
	},
}

// profileNames returns the sorted profile names for help/error text.
func profileNames() string {
	names := make([]string, 0, len(encoderProfiles))
	for n := range encoderProfiles {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, " | ")
}
