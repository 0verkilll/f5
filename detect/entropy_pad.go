// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"fmt"

	"github.com/0verkilll/f5/detect/internal/jpegscan"
)

// zeroBitPad is a forensic, weight-0 signature: f5.jar's flushBuffer writes the
// final partial byte of entropy-coded data with its unused low bits set to 0,
// whereas the JPEG recommendation (and libjpeg) pad with 1-bits. Recovering this
// requires entropy-decoding the scan to the last bit, so it is deliberately
// conservative: it only returns a verdict when the decode of a baseline 4:2:0
// frame lands cleanly on the EOI marker. Any deviation yields "not evaluated"
// rather than a possibly-wrong signal.
func zeroBitPad(imageData []byte, scan *jpegscan.Scan) (matched bool, detail string) {
	const ne = "not evaluated"

	// Gate to the exact frame shape we can safely decode.
	if !scan.IsBaseline() {
		return false, ne + ": non-baseline frame"
	}
	if !scan.Is420() || len(scan.Components) != 3 {
		return false, ne + ": not a 3-component 4:2:0 frame"
	}
	if scan.HasDRI() {
		return false, ne + ": restart markers present"
	}
	if scan.EntropyOffset <= 0 || scan.EntropyOffset >= len(imageData) {
		return false, ne + ": no entropy data located"
	}
	if len(scan.DHTSegments) != 1 || len(scan.ScanComponents) != 3 {
		return false, ne + ": unexpected DHT/SOS layout"
	}
	if scan.Width <= 0 || scan.Height <= 0 {
		return false, ne + ": missing frame dimensions"
	}

	tables := parseHuffTables(scan.DHTSegments[0])
	if tables == nil {
		return false, ne + ": could not parse Huffman tables"
	}

	// Per-component DC/AC table selectors, keyed by SOF component order.
	dcSel := make([]*huffTable, 3)
	acSel := make([]*huffTable, 3)
	for i, comp := range scan.Components {
		sc := scanComponentByID(scan.ScanComponents, comp.ID)
		if sc == nil {
			return false, ne + ": SOS/SOF component mismatch"
		}
		dc := tables[huffKey(0, sc.DCTableID)]
		ac := tables[huffKey(1, sc.ACTableID)]
		if dc == nil || ac == nil {
			return false, ne + ": referenced Huffman table missing"
		}
		dcSel[i], acSel[i] = dc, ac
	}

	br := &bitReader{data: imageData, pos: scan.EntropyOffset}

	mcusX := (scan.Width + 15) / 16
	mcusY := (scan.Height + 15) / 16
	// 4:2:0 MCU: 4 luma blocks then 1 Cb then 1 Cr.
	for m := 0; m < mcusX*mcusY; m++ {
		for blk := 0; blk < 4; blk++ {
			if !decodeBlock(br, dcSel[0], acSel[0]) {
				return false, ne + ": entropy decode underran"
			}
		}
		for c := 1; c < 3; c++ {
			if !decodeBlock(br, dcSel[c], acSel[c]) {
				return false, ne + ": entropy decode underran"
			}
		}
	}

	// Validity gate: after the final block the stream must land on EOI, with only
	// the final partial byte's padding in between. If it does not, our decode was
	// wrong and we must not emit a signal.
	if !br.nextMarkerIs(0xD9) {
		return false, ne + ": decode did not land on EOI"
	}
	padBits, pad, ok := br.trailingBits()
	if !ok || padBits == 0 {
		return false, ne + ": final entropy byte is byte-aligned"
	}

	mask := byte((1 << padBits) - 1)
	switch pad {
	case 0:
		return true, fmt.Sprintf("final entropy byte 0-padded (%d pad bits) — f5.jar style", padBits)
	case mask:
		return false, fmt.Sprintf("final entropy byte 1-padded (%d pad bits) — libjpeg/JPEG-spec style", padBits)
	default:
		return false, fmt.Sprintf("final entropy byte mixed padding (0x%02X over %d bits)", pad, padBits)
	}
}

func scanComponentByID(scs []jpegscan.ScanComponent, id int) *jpegscan.ScanComponent {
	for i := range scs {
		if scs[i].ID == id {
			return &scs[i]
		}
	}
	return nil
}

// huffTable decodes canonical JPEG Huffman codes by walking one bit at a time.
type huffTable struct {
	// byLen[L] maps an L-bit code value to its symbol; nil if no L-bit codes.
	byLen [17]map[int]byte
}

func huffKey(class, id int) int { return class<<4 | id }

// parseHuffTables decodes a DHT segment body into per-(class,id) decode tables.
func parseHuffTables(body []byte) map[int]*huffTable {
	out := map[int]*huffTable{}
	i := 0
	for i < len(body) {
		idByte := int(body[i])
		i++
		if i+16 > len(body) {
			return nil
		}
		var counts [16]int
		total := 0
		for l := 0; l < 16; l++ {
			counts[l] = int(body[i+l])
			total += counts[l]
		}
		i += 16
		if i+total > len(body) {
			return nil
		}
		vals := body[i : i+total]
		i += total

		ht := &huffTable{}
		code := 0
		k := 0
		for l := 1; l <= 16; l++ {
			n := counts[l-1]
			for j := 0; j < n; j++ {
				if ht.byLen[l] == nil {
					ht.byLen[l] = map[int]byte{}
				}
				ht.byLen[l][code] = vals[k]
				code++
				k++
			}
			code <<= 1
		}
		out[huffKey(idByte>>4, idByte&0x0F)] = ht
	}
	return out
}

func (h *huffTable) decode(br *bitReader) (byte, bool) {
	code := 0
	for l := 1; l <= 16; l++ {
		b, ok := br.readBit()
		if !ok {
			return 0, false
		}
		code = code<<1 | b
		if m := h.byLen[l]; m != nil {
			if v, found := m[code]; found {
				return v, true
			}
		}
	}
	return 0, false
}

// decodeBlock consumes one 8x8 block (DC then AC run-length to 63). The decoded
// values are irrelevant — only bit consumption matters — but every magnitude bit
// must be read to keep the cursor accurate.
func decodeBlock(br *bitReader, dc, ac *huffTable) bool {
	s, ok := dc.decode(br)
	if !ok {
		return false
	}
	if s > 0 {
		if !br.skipBits(int(s)) {
			return false
		}
	}
	k := 1
	for k < 64 {
		rs, ok := ac.decode(br)
		if !ok {
			return false
		}
		run := int(rs >> 4)
		size := int(rs & 0x0F)
		if size == 0 {
			if run != 15 {
				break // EOB
			}
			k += 16 // ZRL
			continue
		}
		k += run + 1
		if !br.skipBits(size) {
			return false
		}
	}
	return true
}

// bitReader reads MSB-first bits from entropy-coded data, transparently undoing
// 0xFF00 byte stuffing and stopping at the next real marker.
type bitReader struct {
	data    []byte
	pos     int  // index of the next unread byte in data
	bit     int  // number of bits already consumed from cur (0..8)
	cur     byte // current byte being consumed
	haveCur bool
	ended   bool // hit a marker or ran out of data
}

func (br *bitReader) fill() bool {
	if br.haveCur && br.bit < 8 {
		return true
	}
	if br.pos >= len(br.data) {
		br.ended = true
		return false
	}
	b := br.data[br.pos]
	if b == 0xFF {
		if br.pos+1 >= len(br.data) {
			br.ended = true
			return false
		}
		switch br.data[br.pos+1] {
		case 0x00:
			br.pos += 2 // stuffed literal 0xFF
		default:
			br.ended = true // marker
			return false
		}
	} else {
		br.pos++
	}
	br.cur = b
	br.bit = 0
	br.haveCur = true
	return true
}

func (br *bitReader) readBit() (int, bool) {
	if !br.fill() {
		return 0, false
	}
	bit := int((br.cur >> (7 - br.bit)) & 1)
	br.bit++
	return bit, true
}

func (br *bitReader) skipBits(n int) bool {
	for i := 0; i < n; i++ {
		if _, ok := br.readBit(); !ok {
			return false
		}
	}
	return true
}

// trailingBits returns the unconsumed low bits of the current partial byte: the
// number of padding bits and their value. ok is false if the cursor is not in a
// partial byte (byte-aligned).
func (br *bitReader) trailingBits() (padBits int, pad byte, ok bool) {
	if !br.haveCur || br.bit == 0 || br.bit >= 8 {
		return 0, 0, br.haveCur && br.bit == 0
	}
	padBits = 8 - br.bit
	pad = br.cur & byte((1<<padBits)-1)
	return padBits, pad, true
}

// nextMarkerIs reports whether the next 0xFF-prefixed marker at or after the
// current byte position is the given marker code.
func (br *bitReader) nextMarkerIs(code byte) bool {
	i := br.pos
	// If we stopped mid-byte on a stuffed/data byte, the marker begins at pos.
	for i+1 < len(br.data) {
		if br.data[i] == 0xFF && br.data[i+1] != 0x00 && br.data[i+1] != 0xFF {
			return br.data[i+1] == code
		}
		i++
	}
	return false
}
