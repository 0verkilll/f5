// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package jpegscan is a lightweight, allocation-frugal JPEG marker scanner used
// by the detection-signature layer. It reads the structural metadata of a JPEG
// (the APP0/JFIF segment, COM comments, DQT quantization tables, and the SOF
// frame header with its component sampling factors) WITHOUT performing a full
// entropy decode.
//
// It is deliberately defensive: every read is bounds-checked and malformed input
// yields a partial [Scan] and/or an error rather than a panic, because the input
// is untrusted.
package jpegscan

import "errors"

// errNotJPEG is returned when the input does not begin with the SOI marker.
var errNotJPEG = errors.New("jpegscan: not a JPEG (missing SOI marker)")

// errTruncatedSegment is returned when a length-prefixed segment runs past the
// end of the input. A best-effort partial Scan accompanies it.
var errTruncatedSegment = errors.New("jpegscan: truncated marker segment")

// Marker bytes (the second byte of an 0xFF-prefixed marker).
const (
	markerPrefix = 0xFF
	markerSOI    = 0xD8
	markerEOI    = 0xD9
	markerAPP0   = 0xE0
	markerCOM    = 0xFE
	markerDQT    = 0xDB
	markerSOS    = 0xDA
	markerDRI    = 0xDD
	// SOF range. 0xC0..0xCF are SOF/JPG/DHT/DAC; the SOF subset is everything
	// except DHT (0xC4), JPG (0xC8) and DAC (0xCC).
	markerSOFLo = 0xC0
	markerSOFHi = 0xCF
	markerDHT   = 0xC4
	markerJPG   = 0xC8
	markerDAC   = 0xCC
)

// APP0 is a parsed JFIF APP0 segment.
type APP0 struct {
	// Identifier is the 5-byte segment identifier, normally "JFIF\x00".
	Identifier   string
	VersionMajor int
	VersionMinor int
	// Units is the density unit: 0 = none (aspect ratio only), 1 = dots/inch,
	// 2 = dots/cm.
	Units    int
	XDensity int
	YDensity int
	ThumbW   int
	ThumbH   int
}

// Component is one frame component's sampling description from the SOF header.
type Component struct {
	ID           int
	HSampling    int
	VSampling    int
	QuantTableID int
}

// ScanComponent is one component's entropy-table selection from the SOS header.
type ScanComponent struct {
	ID        int
	DCTableID int
	ACTableID int
}

// QuantTable is one DQT entry. Values are in JPEG zigzag order, exactly as
// stored in the file.
type QuantTable struct {
	Values    []int
	ID        int
	Precision int // 0 = 8-bit, 1 = 16-bit
}

// Scan holds the structural metadata extracted from a JPEG byte stream.
type Scan struct {
	APP0        *APP0
	Comments    [][]byte
	QuantTables []QuantTable
	Components  []Component
	// DHTSegments holds the raw payload (the bytes after the 2-byte length
	// field) of every DHT marker seen, in file order. f5.jar emits exactly one
	// DHT segment carrying all four standard tables; most encoders split them.
	DHTSegments [][]byte
	// MarkerOrder is the sequence of length-prefixed segment markers seen before
	// the scan, terminated by the SOS marker (e.g. APP0, COM, DQT, SOF0, DHT,
	// SOS). It captures the encoder's header layout independent of segment
	// contents.
	MarkerOrder []int
	// ScanComponents holds the SOS header's per-component entropy-table
	// selections. Empty until an SOS header is parsed.
	ScanComponents []ScanComponent
	// DQTSegmentCount is the number of distinct DQT marker segments (not tables);
	// f5.jar packs both quantization tables into a single segment.
	DQTSegmentCount int
	// EntropyOffset is the byte offset of the first entropy-coded byte (just past
	// the SOS header), or 0 if no SOS was found.
	EntropyOffset int
	// SOFMarker is the second byte of the SOF marker that was found (e.g. 0xC0
	// for baseline). Zero if no SOF was seen before SOS/EOI.
	SOFMarker int
	Width     int
	Height    int
}

// HasDRI reports whether a define-restart-interval (DRI) segment preceded the
// scan. f5.jar never emits restart markers.
func (s *Scan) HasDRI() bool {
	for _, m := range s.MarkerOrder {
		if m == markerDRI {
			return true
		}
	}
	return false
}

// IsBaseline reports whether the frame is baseline sequential DCT (SOF0), the
// only mode F5 embeds into and the only mode it can be extracted from.
func (s *Scan) IsBaseline() bool { return s.SOFMarker == markerSOFLo }

// IsProgressive reports whether the frame is progressive DCT (SOF2).
func (s *Scan) IsProgressive() bool { return s.SOFMarker == 0xC2 }

// IsLossless reports whether the frame is lossless (SOF3 or SOF11).
func (s *Scan) IsLossless() bool { return s.SOFMarker == 0xC3 || s.SOFMarker == 0xCB }

// Is420 reports whether the frame uses 4:2:0 chroma subsampling: a luminance
// component sampled 2x2 and two chroma components sampled 1x1. This is the
// James R. Weeks / f5.jar encoder's fixed mode.
func (s *Scan) Is420() bool {
	if len(s.Components) != 3 {
		return false
	}
	y, cb, cr := s.Components[0], s.Components[1], s.Components[2]
	return y.HSampling == 2 && y.VSampling == 2 &&
		cb.HSampling == 1 && cb.VSampling == 1 &&
		cr.HSampling == 1 && cr.VSampling == 1
}

// SubsamplingLabel returns a short human-readable subsampling label derived from
// the component sampling factors, or "unknown" when it cannot be classified.
func (s *Scan) SubsamplingLabel() string {
	if len(s.Components) == 1 {
		return "grayscale"
	}
	if len(s.Components) != 3 {
		return "unknown"
	}
	y, cb, cr := s.Components[0], s.Components[1], s.Components[2]
	// The named 4:x:x labels all assume both chroma planes are sampled 1x1 (the
	// universal case). If they are not, the Y-only classification would be
	// misleading, so report "unknown". This also keeps the label consistent with
	// Is420() — which checks chroma — so a frame can never read as "4:2:0" here
	// while Is420() returns false. "unknown" is deliberately NOT in the
	// disqualifying-subsampling rule-out set, so an unusual frame falls through to
	// the full detector rather than being wrongly ruled clean.
	if cb.HSampling != 1 || cb.VSampling != 1 || cr.HSampling != 1 || cr.VSampling != 1 {
		return "unknown"
	}
	switch {
	case y.HSampling == 2 && y.VSampling == 2:
		return "4:2:0"
	case y.HSampling == 2 && y.VSampling == 1:
		return "4:2:2"
	case y.HSampling == 1 && y.VSampling == 1:
		return "4:4:4"
	case y.HSampling == 1 && y.VSampling == 2:
		return "4:4:0"
	default:
		return "unknown"
	}
}

// Parse scans the marker structure of a JPEG. It stops at the first SOS (start
// of scan) marker, since the structural metadata of interest all precedes the
// entropy-coded data. A nil Scan is returned only when the input is not a JPEG;
// otherwise a best-effort partial Scan is returned alongside any error.
func Parse(data []byte) (*Scan, error) {
	if len(data) < 2 || data[0] != markerPrefix || data[1] != markerSOI {
		return nil, errNotJPEG
	}
	scan := &Scan{}
	offset := 2
	for offset+1 < len(data) {
		// Resynchronize to the next marker prefix, skipping fill bytes.
		if data[offset] != markerPrefix {
			offset++
			continue
		}
		// Collapse runs of 0xFF fill bytes.
		for offset+1 < len(data) && data[offset+1] == markerPrefix {
			offset++
		}
		if offset+1 >= len(data) {
			break
		}
		marker := data[offset+1]
		offset += 2

		switch {
		case marker == markerSOI || marker == markerEOI || marker == 0x01 ||
			(marker >= 0xD0 && marker <= 0xD7):
			// Standalone markers carry no length.
			continue
		case marker == markerSOS:
			// Entropy-coded data follows; structural metadata is complete. Record
			// the scan header (table selectors, entropy start) before stopping.
			scan.MarkerOrder = append(scan.MarkerOrder, markerSOS)
			if offset+1 < len(data) {
				segLen := int(data[offset])<<8 | int(data[offset+1])
				if segLen >= 2 && offset+segLen <= len(data) {
					scan.parseSOS(data[offset+2 : offset+segLen])
					scan.EntropyOffset = offset + segLen
				}
			}
			return scan, nil
		}

		// All remaining markers are length-prefixed segments.
		if offset+1 >= len(data) {
			break
		}
		segLen := int(data[offset])<<8 | int(data[offset+1])
		if segLen < 2 || offset+segLen > len(data) {
			// Truncated or nonsensical length: stop, return what we have.
			return scan, errTruncatedSegment
		}
		payload := data[offset+2 : offset+segLen]
		scan.MarkerOrder = append(scan.MarkerOrder, int(marker))

		switch {
		case marker == markerAPP0:
			scan.parseAPP0(payload)
		case marker == markerCOM:
			c := make([]byte, len(payload))
			copy(c, payload)
			scan.Comments = append(scan.Comments, c)
		case marker == markerDQT:
			scan.DQTSegmentCount++
			scan.parseDQT(payload)
		case marker == markerDHT:
			b := make([]byte, len(payload))
			copy(b, payload)
			scan.DHTSegments = append(scan.DHTSegments, b)
		case marker >= markerSOFLo && marker <= markerSOFHi &&
			marker != markerDHT && marker != markerJPG && marker != markerDAC:
			scan.parseSOF(int(marker), payload)
		}

		offset += segLen
	}
	return scan, nil
}

// parseSOS decodes the SOS header payload (the bytes after the 2-byte length):
// numComponents(1) then 2 bytes/component, followed by Ss/Se/Ah-Al.
func (s *Scan) parseSOS(p []byte) {
	if len(p) < 1 {
		return
	}
	ns := int(p[0])
	idx := 1
	for c := 0; c < ns && idx+1 < len(p); c++ {
		s.ScanComponents = append(s.ScanComponents, ScanComponent{
			ID:        int(p[idx]),
			DCTableID: int(p[idx+1]) >> 4,
			ACTableID: int(p[idx+1]) & 0x0F,
		})
		idx += 2
	}
}

// parseAPP0 decodes a JFIF APP0 payload (the bytes after the 2-byte length).
func (s *Scan) parseAPP0(p []byte) {
	if len(p) < 14 {
		return
	}
	s.APP0 = &APP0{
		Identifier:   string(p[0:5]),
		VersionMajor: int(p[5]),
		VersionMinor: int(p[6]),
		Units:        int(p[7]),
		XDensity:     int(p[8])<<8 | int(p[9]),
		YDensity:     int(p[10])<<8 | int(p[11]),
		ThumbW:       int(p[12]),
		ThumbH:       int(p[13]),
	}
}

// parseSOF decodes a SOF frame header payload.
func (s *Scan) parseSOF(marker int, p []byte) {
	// precision(1) height(2) width(2) numComponents(1) then 3 bytes/component.
	if len(p) < 6 {
		return
	}
	s.SOFMarker = marker
	s.Height = int(p[1])<<8 | int(p[2])
	s.Width = int(p[3])<<8 | int(p[4])
	numComp := int(p[5])
	s.Components = s.Components[:0]
	idx := 6
	for c := 0; c < numComp && idx+2 < len(p); c++ {
		s.Components = append(s.Components, Component{
			ID:           int(p[idx]),
			HSampling:    int(p[idx+1]) >> 4,
			VSampling:    int(p[idx+1]) & 0x0F,
			QuantTableID: int(p[idx+2]),
		})
		idx += 3
	}
}

// parseDQT decodes one or more quantization tables from a DQT payload. A single
// DQT segment may chain several tables.
func (s *Scan) parseDQT(p []byte) {
	idx := 0
	for idx < len(p) {
		precision := int(p[idx]) >> 4
		id := int(p[idx]) & 0x0F
		idx++
		entries := 64
		need := entries
		if precision == 1 {
			need = entries * 2
		}
		if idx+need > len(p) {
			return
		}
		vals := make([]int, entries)
		for i := 0; i < entries; i++ {
			if precision == 1 {
				vals[i] = int(p[idx])<<8 | int(p[idx+1])
				idx += 2
			} else {
				vals[i] = int(p[idx])
				idx++
			}
		}
		s.QuantTables = append(s.QuantTables, QuantTable{ID: id, Precision: precision, Values: vals})
	}
}
