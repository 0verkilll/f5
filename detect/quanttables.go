// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import "github.com/0verkilll/jpeg"

// matchIJGQuality returns the IJG quality factor in [1,100] whose standard
// quantization table, scaled by the libjpeg/IJG formula, exactly equals the
// supplied table, or 0 if none matches.
//
// zigzagTable holds the quantization values in JPEG zigzag order, exactly as
// stored in a DQT segment. base is one of the natural-order standard tables
// ([jpeg.StandardLuminanceQuantTable] or [jpeg.StandardChrominanceQuantTable]).
// The James R. Weeks / f5.jar encoder uses these standard tables with IJG
// scaling, so a match places the image's quality on that quantization curve.
func matchIJGQuality(zigzagTable []int, base *[64]int) int {
	if len(zigzagTable) != 64 {
		return 0
	}
	for q := 1; q <= 100; q++ {
		if quantMatchesQuality(zigzagTable, base, q) {
			return q
		}
	}
	return 0
}

// quantMatchesQuality reports whether a zigzag-order DQT equals the standard
// natural-order base table scaled to a specific IJG quality.
func quantMatchesQuality(zigzagTable []int, base *[64]int, q int) bool {
	if len(zigzagTable) != 64 || q < 1 || q > 100 {
		return false
	}
	scaled := jpeg.ScaleQuantTable(*base, q) // natural (row-major) order
	return zigzagEqualsNatural(zigzagTable, &scaled)
}

// zigzagEqualsNatural reports whether a zigzag-order table equals a natural-order
// table, comparing position by position through the zigzag mapping.
func zigzagEqualsNatural(zigzagTable []int, natural *[64]int) bool {
	for i := 0; i < 64; i++ {
		if zigzagTable[i] != natural[jpeg.ZigzagOrder[i]] {
			return false
		}
	}
	return true
}
