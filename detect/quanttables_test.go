// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"testing"

	"github.com/0verkilll/jpeg"
)

// naturalToZigzag reorders a natural-order table into JPEG zigzag order, the way
// a DQT segment stores it.
func naturalToZigzag(natural []int) []int {
	z := make([]int, 64)
	for i := 0; i < 64; i++ {
		z[i] = natural[jpeg.ZigzagOrder[i]]
	}
	return z
}

// scaledZigzag scales a standard table by quality and returns it in zigzag order.
func scaledZigzag(base *[64]int, q int) []int {
	scaled := jpeg.ScaleQuantTable(*base, q)
	return naturalToZigzag(scaled[:])
}

func TestMatchIJGQualityRoundTrip(t *testing.T) {
	for _, q := range []int{1, 25, 50, 75, 80, 90, 100} {
		zz := scaledZigzag(&jpeg.StandardLuminanceQuantTable, q)
		if got := matchIJGQuality(zz, &jpeg.StandardLuminanceQuantTable); got != q {
			t.Errorf("matchIJGQuality for q=%d returned %d", q, got)
		}
	}
}

func TestMatchIJGQualityChrominance(t *testing.T) {
	zz := scaledZigzag(&jpeg.StandardChrominanceQuantTable, 70)
	if got := matchIJGQuality(zz, &jpeg.StandardChrominanceQuantTable); got != 70 {
		t.Errorf("chrominance q=70 returned %d", got)
	}
}

func TestMatchIJGQualityCustomTable(t *testing.T) {
	custom := make([]int, 64)
	for i := range custom {
		custom[i] = 3 // a flat custom table is not on the IJG curve
	}
	if got := matchIJGQuality(custom, &jpeg.StandardLuminanceQuantTable); got != 0 {
		t.Errorf("custom table should not match any IJG quality, got %d", got)
	}
}

func TestMatchIJGQualityWrongLength(t *testing.T) {
	if got := matchIJGQuality([]int{1, 2, 3}, &jpeg.StandardLuminanceQuantTable); got != 0 {
		t.Errorf("short table should return 0, got %d", got)
	}
}
