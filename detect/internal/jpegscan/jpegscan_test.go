// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package jpegscan

import (
	"errors"
	"testing"
)

// mustParse parses data, failing the test on error.
func mustParse(t *testing.T, data []byte) *Scan {
	t.Helper()
	s, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return s
}

// jamesWeeksComment is the exact COM payload the James R. Weeks / f5.jar encoder
// writes (with its 2-byte length-field truncation already applied).
const jamesWeeksComment = "JPEG Encoder Copyright 1998, James R. Weeks and BioElectroMech."

// app0James is the APP0/JFIF segment f5.jar writes: version 1.00, units 0,
// density 1x1, no thumbnail.
var app0James = seg(0xE0, []byte{
	'J', 'F', 'I', 'F', 0x00,
	0x01, 0x00, // version 1.00 (as the real f5.jar writes it)
	0x00,       // units: none
	0x00, 0x01, // X density 1
	0x00, 0x01, // Y density 1
	0x00, 0x00, // no thumbnail
})

// seg builds a length-prefixed marker segment: FF <marker> <len hi> <len lo> payload.
func seg(marker byte, payload []byte) []byte {
	n := len(payload) + 2
	out := []byte{0xFF, marker, byte(n >> 8), byte(n)}
	return append(out, payload...)
}

// sof builds an SOFn frame header with the given components (id,h,v,qid each).
func sof(marker byte, w, h int, comps [][4]int) []byte {
	p := []byte{8, byte(h >> 8), byte(h), byte(w >> 8), byte(w), byte(len(comps))}
	for _, c := range comps {
		p = append(p, byte(c[0]), byte(c[1]<<4|c[2]), byte(c[3]))
	}
	return seg(marker, p)
}

func dqt(id int, vals []int) []byte {
	p := []byte{byte(id)}
	for _, v := range vals {
		p = append(p, byte(v))
	}
	return seg(0xDB, p)
}

func zeros64() []int { return make([]int, 64) }

// jamesJPEG assembles a minimal James/f5.jar-style header stream.
func jamesJPEG() []byte {
	out := []byte{0xFF, 0xD8} // SOI
	out = append(out, app0James...)
	out = append(out, seg(0xFE, []byte(jamesWeeksComment))...) // COM
	out = append(out, dqt(0, zeros64())...)
	out = append(out, sof(0xC0, 64, 48, [][4]int{{1, 2, 2, 0}, {2, 1, 1, 1}, {3, 1, 1, 1}})...) // baseline 4:2:0
	out = append(out, 0xFF, 0xDA, 0x00, 0x02)                                                   // SOS (stops the scan)
	return out
}

func TestParseJamesHeader(t *testing.T) {
	s, err := Parse(jamesJPEG())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !s.IsBaseline() {
		t.Fatalf("expected baseline, SOF=0x%02X", s.SOFMarker)
	}
	if !s.Is420() || s.SubsamplingLabel() != "4:2:0" {
		t.Fatalf("expected 4:2:0, got %s", s.SubsamplingLabel())
	}
	if s.APP0 == nil || s.APP0.VersionMajor != 1 || s.APP0.VersionMinor != 0 ||
		s.APP0.Units != 0 || s.APP0.XDensity != 1 || s.APP0.YDensity != 1 {
		t.Fatalf("APP0 mismatch: %+v", s.APP0)
	}
	if len(s.Comments) != 1 || string(s.Comments[0]) != jamesWeeksComment {
		t.Fatalf("COM mismatch: %q", s.Comments)
	}
	if s.Width != 64 || s.Height != 48 {
		t.Fatalf("dimensions: %dx%d", s.Width, s.Height)
	}
}

func TestParseNonJamesHeader(t *testing.T) {
	// No APP0, no COM, 4:4:4 baseline (stdlib-like).
	out := []byte{0xFF, 0xD8}
	out = append(out, dqt(0, zeros64())...)
	out = append(out, sof(0xC0, 32, 32, [][4]int{{1, 1, 1, 0}, {2, 1, 1, 1}, {3, 1, 1, 1}})...)
	out = append(out, 0xFF, 0xDA, 0x00, 0x02)

	s, err := Parse(out)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if s.APP0 != nil {
		t.Fatal("expected no APP0")
	}
	if len(s.Comments) != 0 {
		t.Fatal("expected no comments")
	}
	if s.Is420() || s.SubsamplingLabel() != "4:4:4" {
		t.Fatalf("expected 4:4:4, got %s", s.SubsamplingLabel())
	}
}

func TestParseProgressiveAndLossless(t *testing.T) {
	prog := []byte{0xFF, 0xD8}
	prog = append(prog, sof(0xC2, 16, 16, [][4]int{{1, 1, 1, 0}})...)
	prog = append(prog, 0xFF, 0xDA, 0x00, 0x02)
	s := mustParse(t, prog)
	if !s.IsProgressive() || s.IsBaseline() {
		t.Fatalf("expected progressive, SOF=0x%02X", s.SOFMarker)
	}

	loss := []byte{0xFF, 0xD8}
	loss = append(loss, sof(0xC3, 16, 16, [][4]int{{1, 1, 1, 0}})...)
	loss = append(loss, 0xFF, 0xDA, 0x00, 0x02)
	s = mustParse(t, loss)
	if !s.IsLossless() || s.IsBaseline() {
		t.Fatalf("expected lossless, SOF=0x%02X", s.SOFMarker)
	}
}

func TestParseQuantTables(t *testing.T) {
	vals := make([]int, 64)
	for i := range vals {
		vals[i] = i + 1
	}
	out := []byte{0xFF, 0xD8}
	out = append(out, dqt(0, vals)...)
	out = append(out, 0xFF, 0xDA, 0x00, 0x02)
	s := mustParse(t, out)
	if len(s.QuantTables) != 1 || len(s.QuantTables[0].Values) != 64 || s.QuantTables[0].Values[0] != 1 {
		t.Fatalf("DQT parse failed: %+v", s.QuantTables)
	}
}

func TestParseRejectsNonJPEG(t *testing.T) {
	if _, err := Parse([]byte("not a jpeg")); !errors.Is(err, errNotJPEG) {
		t.Fatalf("expected errNotJPEG, got %v", err)
	}
	if _, err := Parse(nil); !errors.Is(err, errNotJPEG) {
		t.Fatalf("expected errNotJPEG for nil, got %v", err)
	}
}

func TestParseTruncatedSegment(t *testing.T) {
	// SOI + a segment claiming length 100 but with no payload.
	out := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x64}
	s, err := Parse(out)
	if !errors.Is(err, errTruncatedSegment) {
		t.Fatalf("expected errTruncatedSegment, got %v", err)
	}
	if s == nil {
		t.Fatal("expected partial scan, got nil")
	}
}
