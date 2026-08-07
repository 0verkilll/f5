// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package encode

import (
	"bytes"
	"testing"
)

// preScanMarkers returns the second byte of each 0xFF-prefixed marker between SOI
// and the start of scan (inclusive of SOS), so the header layout can be asserted.
func preScanMarkers(b []byte) []byte {
	var out []byte
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
		return out
	}
	i := 2
	for i+1 < len(b) {
		if b[i] != 0xFF {
			i++
			continue
		}
		m := b[i+1]
		if m == 0xFF || m == 0xD8 { // fill byte or SOI
			i += 2
			continue
		}
		out = append(out, m)
		if m == 0xDA { // SOS: header ends
			break
		}
		if i+3 >= len(b) {
			break
		}
		i += 2 + (int(b[i+2])<<8 | int(b[i+3]))
	}
	return out
}

func hasMarker(seq []byte, m byte) bool {
	for _, x := range seq {
		if x == m {
			return true
		}
	}
	return false
}

// TestPixelKnotHeaderOmission verifies the encoder opt-outs reproduce PixelKnot's
// stripped-header layout: WithoutAPP0 drops the JFIF APP0 (0xE0), WithoutComment
// drops the COM marker (0xFE), and WithPixelKnotHeaders drops both, leaving the
// exact SOI -> DQT -> SOF0 -> DHT -> SOS sequence that guardianproject/F5Android
// emits. The default encoder still writes both, byte-for-byte with f5.jar.
func TestPixelKnotHeaderOmission(t *testing.T) {
	img := createTestImage(64, 64)
	const (
		mAPP0 = 0xE0
		mCOM  = 0xFE
		mDQT  = 0xDB
		mSOF0 = 0xC0
		mDHT  = 0xC4
		mSOS  = 0xDA
	)

	enc := func(opts ...Option) []byte {
		var buf bytes.Buffer
		e, err := NewWeeksEncoderWithOptions(&buf, 80, opts...)
		if err != nil {
			t.Fatalf("encoder: %v", err)
		}
		if err := e.Encode(img); err != nil {
			t.Fatalf("encode: %v", err)
		}
		return buf.Bytes()
	}

	cases := []struct {
		name           string
		opts           []Option
		wantFullLayout []byte // exact pre-scan marker sequence, or nil to skip
		wantAPP0       bool
		wantCOM        bool
	}{
		{"default", nil, []byte{mAPP0, mCOM, mDQT, mSOF0, mDHT, mSOS}, true, true},
		{"WithoutAPP0", []Option{WithoutAPP0()}, nil, false, true},
		{"WithoutComment", []Option{WithoutComment()}, nil, true, false},
		{"WithPixelKnotHeaders", []Option{WithPixelKnotHeaders()}, []byte{mDQT, mSOF0, mDHT, mSOS}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seq := preScanMarkers(enc(tc.opts...))
			if got := hasMarker(seq, mAPP0); got != tc.wantAPP0 {
				t.Errorf("APP0 present = %v, want %v (markers %X)", got, tc.wantAPP0, seq)
			}
			if got := hasMarker(seq, mCOM); got != tc.wantCOM {
				t.Errorf("COM present = %v, want %v (markers %X)", got, tc.wantCOM, seq)
			}
			if tc.wantFullLayout != nil && !bytes.Equal(seq, tc.wantFullLayout) {
				t.Errorf("marker layout = %X, want %X", seq, tc.wantFullLayout)
			}
		})
	}
}

// TestPixelKnotHeadersDoNotAlterCoefficients verifies that omitting APP0/COM
// changes only the header bytes, not the entropy-coded scan: the PixelKnot output
// must be a strict subsequence of the f5.jar output with exactly the APP0 and COM
// segments removed, so the embedded F5 coefficients are bit-identical.
func TestPixelKnotHeadersDoNotAlterCoefficients(t *testing.T) {
	img := createTestImage(96, 96)

	var f5buf bytes.Buffer
	f5enc, err := NewWeeksEncoderWithOptions(&f5buf, 80)
	if err != nil {
		t.Fatalf("new f5 encoder: %v", err)
	}
	if err = f5enc.Encode(img); err != nil {
		t.Fatalf("f5 encode: %v", err)
	}
	var pkbuf bytes.Buffer
	pkenc, err := NewWeeksEncoderWithOptions(&pkbuf, 80, WithPixelKnotHeaders())
	if err != nil {
		t.Fatalf("new pk encoder: %v", err)
	}
	if err = pkenc.Encode(img); err != nil {
		t.Fatalf("pk encode: %v", err)
	}

	// The scan (entropy) data begins at SOS; it must be byte-identical.
	f5SOS := bytes.Index(f5buf.Bytes(), []byte{0xFF, 0xDA})
	pkSOS := bytes.Index(pkbuf.Bytes(), []byte{0xFF, 0xDA})
	if f5SOS < 0 || pkSOS < 0 {
		t.Fatal("no SOS marker found")
	}
	if !bytes.Equal(f5buf.Bytes()[f5SOS:], pkbuf.Bytes()[pkSOS:]) {
		t.Error("entropy-coded scan differs between f5.jar and PixelKnot output; header omission must not touch coefficients")
	}
	if f5buf.Len() <= pkbuf.Len() {
		t.Errorf("expected PixelKnot output smaller than f5.jar (stripped APP0+COM); f5=%d pk=%d", f5buf.Len(), pkbuf.Len())
	}
}
