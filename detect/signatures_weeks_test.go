// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"bytes"
	"image/jpeg"
	"testing"

	"github.com/0verkilll/f5/detect/internal/jpegscan"
	"github.com/0verkilll/f5/encode"
)

// TestWeeksStructuralSignatures exercises the structural fingerprints added for
// the James/f5.jar encoder against real Weeks-encoded output.
func TestWeeksStructuralSignatures(t *testing.T) {
	b, err := encode.WeeksEncodeToBytes(gradientImage(128, 128), 80)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	r, err := Signatures(b)
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	for _, name := range []string{
		"weeks_dht", "weeks_combined_dqt", "weeks_marker_order", "weeks_app0", "zero_bit_pad",
	} {
		s := sigByName(r, name)
		if !s.Matched {
			t.Errorf("signature %q should match on Weeks output (detail: %q)", name, s.Detail)
		}
	}
}

// TestWeeksStandardDHTBodyMatchesEncoder pins the canonical DHT-body constant to
// what the encoder actually writes, so a drift in either is caught.
func TestWeeksStandardDHTBodyMatchesEncoder(t *testing.T) {
	if weeksStandardDHTBody == nil {
		t.Fatal("weeksStandardDHTBody failed to build from jpeg standard specs")
	}
	b, err := encode.WeeksEncodeToBytes(gradientImage(64, 64), 75)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	scan, err := jpegscan.Parse(b)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(scan.DHTSegments) != 1 {
		t.Fatalf("expected 1 DHT segment, got %d", len(scan.DHTSegments))
	}
	if !bytes.Equal(scan.DHTSegments[0], weeksStandardDHTBody) {
		t.Errorf("weeksStandardDHTBody (%d bytes) != encoder DHT body (%d bytes)",
			len(weeksStandardDHTBody), len(scan.DHTSegments[0]))
	}
	if len(weeksStandardDHTBody) != 416 {
		t.Errorf("DHT body length = %d, want 416", len(weeksStandardDHTBody))
	}
}

// TestPixelKnotLayoutSignature exercises the PixelKnot fingerprint. PixelKnot's
// F5 engine (guardianproject/F5Android) is f5.jar's encoder with the JFIF APP0
// and the COM comment writes commented out, so its output is byte-for-byte the
// Weeks output minus those two segments. We reproduce that faithfully by stripping
// APP0/COM from real Weeks output.
func TestPixelKnotLayoutSignature(t *testing.T) {
	weeks, err := encode.WeeksEncodeToBytes(gradientImage(128, 128), 80)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	pk := stripAPP0AndCOM(weeks)

	r, err := Signatures(pk)
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	// The PixelKnot-specific signature must fire.
	if s := sigByName(r, "pixelknot_layout"); !s.Matched {
		t.Errorf("pixelknot_layout should match APP0/COM-stripped Weeks output (detail: %q)", s.Detail)
	}
	// The APP0/COM-dependent signatures must NOT fire (PixelKnot removed them).
	for _, name := range []string{"weeks_app0", "weeks_com", "weeks_marker_order"} {
		if s := sigByName(r, name); s.Matched {
			t.Errorf("signature %q must not match PixelKnot output (detail: %q)", name, s.Detail)
		}
	}
	// The shared f5.jar-lineage signatures still fire (only the headers changed).
	for _, name := range []string{"weeks_dht", "weeks_combined_dqt", "zero_bit_pad"} {
		if s := sigByName(r, name); !s.Matched {
			t.Errorf("shared signature %q should still match PixelKnot output (detail: %q)", name, s.Detail)
		}
	}

	// Real f5.jar/Weeks output must NOT trigger the PixelKnot signature (it has
	// APP0+COM), and stdlib output must not either (it 1-bit pads).
	rw, err := Signatures(weeks)
	if err != nil {
		t.Fatalf("Signatures(weeks): %v", err)
	}
	if s := sigByName(rw, "pixelknot_layout"); s.Matched {
		t.Errorf("pixelknot_layout must not match real f5.jar output (detail: %q)", s.Detail)
	}
	var stdlib bytes.Buffer
	if encErr := jpeg.Encode(&stdlib, gradientImage(96, 96), &jpeg.Options{Quality: 80}); encErr != nil {
		t.Fatalf("stdlib encode: %v", encErr)
	}
	rs, err := Signatures(stdlib.Bytes())
	if err != nil {
		t.Fatalf("Signatures(stdlib): %v", err)
	}
	if s := sigByName(rs, "pixelknot_layout"); s.Matched {
		t.Errorf("pixelknot_layout must not match stdlib JPEG (detail: %q)", s.Detail)
	}
}

// stripAPP0AndCOM removes the APP0 (0xFFE0) and COM (0xFFFE) segments from a JPEG
// stream, reproducing what PixelKnot's F5 engine does by commenting out the JFIF
// and comment writes in JpegEncoder.WriteHeaders. Everything else — DQT, SOF0,
// DHT and the entropy-coded scan (including its 0-bit padding) — is copied
// verbatim.
func stripAPP0AndCOM(b []byte) []byte {
	out := make([]byte, 0, len(b))
	i := 0
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xD8 { // SOI
		out = append(out, b[0], b[1])
		i = 2
	}
	for i+1 < len(b) {
		if b[i] != 0xFF {
			out = append(out, b[i])
			i++
			continue
		}
		marker := b[i+1]
		// Standalone markers carry no length: fill bytes, SOI, EOI, RSTn.
		if marker == 0xFF || marker == 0xD8 || marker == 0xD9 || (marker >= 0xD0 && marker <= 0xD7) {
			out = append(out, b[i], b[i+1])
			i += 2
			continue
		}
		if i+3 >= len(b) {
			out = append(out, b[i:]...)
			break
		}
		segLen := int(b[i+2])<<8 | int(b[i+3])
		end := i + 2 + segLen
		if end > len(b) {
			end = len(b)
		}
		if marker == 0xE0 || marker == 0xFE { // APP0 or COM: drop the whole segment
			i = end
			continue
		}
		out = append(out, b[i:end]...)
		i = end
		if marker == 0xDA { // SOS: copy the remaining entropy data verbatim
			out = append(out, b[end:]...)
			break
		}
	}
	return out
}

// TestStdlibStructuralSignatures documents which structural signatures Go's
// image/jpeg shares with f5.jar (corroborating, low-weight) and which it does
// not (the discriminating ones).
func TestStdlibStructuralSignatures(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, gradientImage(96, 96), &jpeg.Options{Quality: 75}); err != nil {
		t.Fatalf("encode: %v", err)
	}
	r, err := Signatures(buf.Bytes())
	if err != nil {
		t.Fatalf("Signatures: %v", err)
	}
	// Discriminating signatures must NOT fire: stdlib writes no APP0/COM and
	// lays its header out differently, and pads with 1-bits.
	for _, name := range []string{"weeks_app0", "weeks_marker_order", "zero_bit_pad"} {
		if s := sigByName(r, name); s.Matched {
			t.Errorf("signature %q must not match stdlib JPEG (detail: %q)", name, s.Detail)
		}
	}
	// The standard-table signatures are shared and may match — that is expected;
	// they carry low weight precisely because they are not discriminating.
}
