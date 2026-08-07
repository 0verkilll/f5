// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package encode provides f5.jar-compatible JPEG encoding.
//
// This file implements the DHT (Define Huffman Table) marker writer matching
// f5.jar's james.Huffman exactly. The tables are emitted in James order
// (DC_LUM, AC_LUM, DC_CHROM, AC_CHROM); the per-table header byte carries the
// standard ITU-T T.81 Tc/Th class-ID nibble (0x00, 0x10, 0x01, 0x11) pulled
// from bits[0] of each table literal.

package encode

import (
	"encoding/binary"
	"io"

	"github.com/0verkilll/jpeg"
)

// =============================================================================
// James R. Weeks DHT Tables
// =============================================================================

// jamesHuffmanTable represents one Huffman table in f5.jar's wire layout.
// f5.jar stores 17 ints per table in `bits`: bits[0] is the Tc/Th class-ID
// byte written into the DHT segment, and bits[1..16] are the standard BITS
// counts. We preserve that 17-element shape to make the porting obvious.
type jamesHuffmanTable struct {
	// values contains the symbol values in order of increasing code length.
	values []byte
	// bits[0] = Tc/Th class-ID byte (e.g. 0x00 for DC luma, 0x10 for AC luma);
	// bits[1..16] = count of codes per length (1..16 bits).
	bits [17]int
}

// getJamesHuffmanTables returns the four Huffman tables in James Weeks order:
// DC Luminance, AC Luminance, DC Chrominance, AC Chrominance.
//
// This matches the order from Huffman.java:
//
//	bits.add(DC_LUMINANCE_BITS);
//	bits.add(AC_LUMINANCE_BITS);
//	bits.add(DC_CHROMINANCE_BITS);
//	bits.add(AC_CHROMINANCE_BITS);
func getJamesHuffmanTables() []jamesHuffmanTable {
	return []jamesHuffmanTable{
		// DC Luminance (Tc=0/DC, Th=0/luma → bits[0] = 0x00)
		{
			bits: [17]int{0x00, 0, 1, 5, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0},
			values: []byte{
				0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B,
			},
		},
		// AC Luminance (Tc=1/AC, Th=0/luma → bits[0] = 0x10)
		{
			bits: [17]int{0x10, 0, 2, 1, 3, 3, 2, 4, 3, 5, 5, 4, 4, 0, 0, 1, 125},
			values: []byte{
				0x01, 0x02, 0x03, 0x00, 0x04, 0x11, 0x05, 0x12,
				0x21, 0x31, 0x41, 0x06, 0x13, 0x51, 0x61, 0x07,
				0x22, 0x71, 0x14, 0x32, 0x81, 0x91, 0xa1, 0x08,
				0x23, 0x42, 0xb1, 0xc1, 0x15, 0x52, 0xd1, 0xf0,
				0x24, 0x33, 0x62, 0x72, 0x82, 0x09, 0x0a, 0x16,
				0x17, 0x18, 0x19, 0x1a, 0x25, 0x26, 0x27, 0x28,
				0x29, 0x2a, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39,
				0x3a, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48, 0x49,
				0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59,
				0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69,
				0x6a, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78, 0x79,
				0x7a, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89,
				0x8a, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98,
				0x99, 0x9a, 0xa2, 0xa3, 0xa4, 0xa5, 0xa6, 0xa7,
				0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6,
				0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3, 0xc4, 0xc5,
				0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xd2, 0xd3, 0xd4,
				0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xe1, 0xe2,
				0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea,
				0xf1, 0xf2, 0xf3, 0xf4, 0xf5, 0xf6, 0xf7, 0xf8,
				0xf9, 0xfa,
			},
		},
		// DC Chrominance (Tc=0/DC, Th=1/chroma → bits[0] = 0x01)
		{
			bits: [17]int{0x01, 0, 3, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0, 0},
			values: []byte{
				0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0A, 0x0B,
			},
		},
		// AC Chrominance (Tc=1/AC, Th=1/chroma → bits[0] = 0x11)
		{
			bits: [17]int{0x11, 0, 2, 1, 2, 4, 4, 3, 4, 7, 5, 4, 4, 0, 1, 2, 119},
			values: []byte{
				0x00, 0x01, 0x02, 0x03, 0x11, 0x04, 0x05, 0x21,
				0x31, 0x06, 0x12, 0x41, 0x51, 0x07, 0x61, 0x71,
				0x13, 0x22, 0x32, 0x81, 0x08, 0x14, 0x42, 0x91,
				0xa1, 0xb1, 0xc1, 0x09, 0x23, 0x33, 0x52, 0xf0,
				0x15, 0x62, 0x72, 0xd1, 0x0a, 0x16, 0x24, 0x34,
				0xe1, 0x25, 0xf1, 0x17, 0x18, 0x19, 0x1a, 0x26,
				0x27, 0x28, 0x29, 0x2a, 0x35, 0x36, 0x37, 0x38,
				0x39, 0x3a, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48,
				0x49, 0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58,
				0x59, 0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68,
				0x69, 0x6a, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78,
				0x79, 0x7a, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87,
				0x88, 0x89, 0x8a, 0x92, 0x93, 0x94, 0x95, 0x96,
				0x97, 0x98, 0x99, 0x9a, 0xa2, 0xa3, 0xa4, 0xa5,
				0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4,
				0xb5, 0xb6, 0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3,
				0xc4, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xd2,
				0xd3, 0xd4, 0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda,
				0xe2, 0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9,
				0xea, 0xf2, 0xf3, 0xf4, 0xf5, 0xf6, 0xf7, 0xf8,
				0xf9, 0xfa,
			},
		},
	}
}

// writeJamesDHT writes a DHT marker matching f5.jar's james.JpegEncoder.
//
// This function replicates the DHT writing behavior from JpegEncoder.java:
//  1. Tables are written in order: DC_LUM, AC_LUM, DC_CHROM, AC_CHROM.
//  2. Each table's header byte is taken from bits[0], which holds the proper
//     ITU-T T.81 Tc/Th class-ID nibble (0x00, 0x10, 0x01, 0x11).
//
// This is necessary for byte-identical output with f5.jar.
//
//goland:noinspection GoUnusedFunction
func writeJamesDHT(w io.Writer) error {
	tables := getJamesHuffmanTables()

	// Calculate total length
	// Length = 2 + sum(1 + 16 + len(values)) for each table
	// In James format: 1 byte header (bits[0]) + 16 bytes (bits[1..16]) + values
	length := 2
	for i := range tables {
		length += 17 + len(tables[i].values) // 1 header + 16 counts + values
	}

	// DHT marker (0xFF 0xC4)
	if _, err := w.Write([]byte{0xFF, 0xC4}); err != nil {
		return err
	}

	// Length (validated to be within uint16 range by DHT table structure)
	// #nosec G115 - DHT length is bounded by table structure (max ~432 bytes for all 4 tables)
	if err := binary.Write(w, binary.BigEndian, uint16(length)); err != nil {
		return err
	}

	// Write each table in James format
	for t := range tables {
		table := &tables[t]
		// Write header byte (bits[0] = Tc/Th class-ID nibble).
		// #nosec G115 - bits[0] is a class-ID nibble fixed in [0,0x10], always a valid byte.
		if _, err := w.Write([]byte{byte(table.bits[0])}); err != nil {
			return err
		}

		// Write counts for each code length (bits[1..16])
		for i := 1; i <= 16; i++ {
			// #nosec G115 - BITS counts are bounded by table structure, always in [0,255].
			if _, err := w.Write([]byte{byte(table.bits[i])}); err != nil {
				return err
			}
		}

		// Write values
		if _, err := w.Write(table.values); err != nil {
			return err
		}
	}

	return nil
}

// GetJamesStyleHuffmanSpecs returns Huffman table specs in James Weeks order
// but with correct class/ID values for use with standard decoders.
//
// The order is: DC_LUM, AC_LUM, DC_CHROM, AC_CHROM
// This matches the order written by writeJamesDHT.
//
//goland:noinspection GoUnusedExportedFunction
func GetJamesStyleHuffmanSpecs() []jpeg.HuffmanSpec {
	return []jpeg.HuffmanSpec{
		{Class: 0, ID: 0, Bits: jpeg.StdEncoderDCLuminanceBits, Values: copyByteSlice(jpeg.StdEncoderDCLuminanceValues)},
		{Class: 1, ID: 0, Bits: jpeg.StdEncoderACLuminanceBits, Values: copyByteSlice(jpeg.StdEncoderACLuminanceValues)},
		{Class: 0, ID: 1, Bits: jpeg.StdEncoderDCChrominanceBits, Values: copyByteSlice(jpeg.StdEncoderDCChrominanceValues)},
		{Class: 1, ID: 1, Bits: jpeg.StdEncoderACChrominanceBits, Values: copyByteSlice(jpeg.StdEncoderACChrominanceValues)},
	}
}

// copyByteSlice creates a copy of a byte slice.
func copyByteSlice(src []byte) []byte {
	dst := make([]byte, len(src))
	copy(dst, src)
	return dst
}
