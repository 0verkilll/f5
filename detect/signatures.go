// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/0verkilll/jpeg"

	"github.com/0verkilll/f5/detect/internal/codec"
	"github.com/0verkilll/f5/detect/internal/jpegscan"
)

// weeksCOMSignature is the comment string the James R. Weeks / f5.jar encoder
// writes into a COM marker. Its encoder also has a length-field bug that drops
// the last two bytes of the intended comment, so we match on the (truncatable)
// prefix rather than an exact-length string.
const weeksCOMSignature = "JPEG Encoder Copyright 1998, James R. Weeks and BioElectroMech"

// JPEG marker bytes used for the header-layout signature (the second byte of an
// 0xFF-prefixed marker).
const (
	mAPP0 = 0xE0
	mCOM  = 0xFE
	mDQT  = 0xDB
	mSOF0 = 0xC0
	mDHT  = 0xC4
	mSOS  = 0xDA
)

// weeksMarkerSequence is the exact pre-scan segment order the James/f5.jar
// encoder emits: SOI, then APP0, COM, DQT, SOF0, DHT, and finally SOS. The COM
// sits *before* the tables and there is a single combined DQT and DHT — a layout
// that, taken together, is distinctive of this encoder lineage.
var weeksMarkerSequence = []int{mAPP0, mCOM, mDQT, mSOF0, mDHT, mSOS}

// pixelKnotMarkerSequence is the pre-scan segment order PixelKnot's F5 engine
// (guardianproject/F5Android) emits: the James/f5.jar layout with the APP0 and
// COM writes removed, so the file runs straight from SOI to the tables — DQT,
// SOF0, DHT, SOS. PixelKnot deliberately comments out both WriteArray(JFIF) and
// the COM block in JpegEncoder.WriteHeaders to drop the James R. Weeks
// fingerprint, while leaving the rest of the encoder (combined DQT, unoptimized
// combined DHT, 4:2:0, zero-bit padding) untouched.
var pixelKnotMarkerSequence = []int{mDQT, mSOF0, mDHT, mSOS}

// weeksStandardDHTBody is the raw DHT segment body (the bytes after the 2-byte
// length field) that the James/f5.jar encoder always writes: all four standard
// JPEG Annex-K Huffman tables, in the fixed order DC-luma, AC-luma, DC-chroma,
// AC-chroma. The encoder has no Huffman-optimization pass, so this 416-byte body
// is a literal constant — an exact match excludes every encoder that optimizes
// its Huffman tables. It is built from the canonical specs in the jpeg package
// so the bytes are self-documenting; a test pins it to real f5.jar output.
var weeksStandardDHTBody = buildWeeksDHTBody()

// buildWeeksDHTBody assembles the canonical combined DHT body in f5.jar's table
// order. It returns nil if the standard specs are unexpectedly shaped (in which
// case the weeks_dht signature simply never matches rather than misfiring).
func buildWeeksDHTBody() []byte {
	specs := jpeg.GetStandardHuffmanSpecs()
	find := func(class, id int) *jpeg.HuffmanSpec {
		for i := range specs {
			if specs[i].Class == class && specs[i].ID == id {
				return &specs[i]
			}
		}
		return nil
	}
	// f5.jar's WriteHeaders emits the tables in this order with these id bytes:
	// 0x00 (DC luma), 0x10 (AC luma), 0x01 (DC chroma), 0x11 (AC chroma).
	order := [...]struct{ class, id int }{{0, 0}, {1, 0}, {0, 1}, {1, 1}}
	var b []byte
	for _, o := range order {
		sp := find(o.class, o.id)
		if sp == nil {
			return nil
		}
		b = append(b, byte((o.class<<4|o.id)&0xFF))
		for _, n := range sp.Bits {
			b = append(b, byte(n&0xFF))
		}
		b = append(b, sp.Values...)
	}
	return b
}

// minHeaderCoefficients is the smallest number of usable non-zero AC
// coefficients an image must have for an F5 payload (its 32-bit header alone) to
// be physically present. A solid-colour image has zero usable AC coefficients.
const minHeaderCoefficients = 32

// Signature is a single structural indicator checked against an image. A match
// is not by itself proof of F5; the signatures are additive clues that, taken
// together with the statistical β estimate, describe whether an image is a
// plausible F5 carrier and what encoder produced it.
type Signature struct {
	// Name is a stable machine-readable identifier (e.g. "weeks_com").
	Name string `json:"name"`
	// Description explains what the signature checks for.
	Description string `json:"description"`
	// Detail is a human-readable note about this image's result.
	Detail string `json:"detail"`
	// Weight is this signature's contribution to the report Score when matched.
	Weight float64 `json:"weight"`
	// Matched is true when the signature fired for this image.
	Matched bool `json:"matched"`
}

// SignatureReport is the aggregate of all structural signatures for one image.
type SignatureReport struct {
	// Subsampling is the detected chroma subsampling label (e.g. "4:2:0").
	Subsampling string `json:"subsampling"`
	// Signatures lists every checked signature with its result.
	Signatures []Signature `json:"signatures"`
	// Score is the sum of matched signature weights, in [0,1]. Higher means the
	// image looks more like a James/f5.jar-produced JPEG that could carry F5.
	Score float64 `json:"score"`
	// StandardQuality is the IJG quality factor matched by the luminance
	// quantization table, or 0 if the table is non-standard.
	StandardQuality int `json:"standard_quality"`
	// CarrierViable is true only if F5 could physically be present: the format
	// is decodable and (for baseline) there is real embedding capacity. When
	// false, any positive β is noise — F5 cannot live here.
	CarrierViable bool `json:"carrier_viable"`
	// Baseline is true for a baseline (SOF0) frame. A baseline frame still carries
	// its original encoder's markers, so a low Score on a baseline frame is strong
	// evidence the file is NOT f5.jar/PixelKnot output. A progressive frame may be
	// a losslessly transcoded carrier whose marker fingerprint was rewritten, so a
	// low Score there is not conclusive.
	Baseline bool `json:"baseline"`
}

// Signatures runs the structural signature checks over a JPEG byte stream. It
// parses only the marker structure and (for the capacity check) the quantized
// coefficients; it does not run the statistical β estimator. It returns an error
// only when the input is not a JPEG at all.
func Signatures(imageData []byte) (*SignatureReport, error) {
	return signaturesWithBaseline(imageData, nil)
}

// Subsampling returns the chroma subsampling label (e.g. "4:2:0", "4:2:2",
// "grayscale", "unknown") by parsing only the frame header — no coefficient
// decode or transcode. It is a cheap pre-filter for callers that want to rule a
// frame in or out before the expensive statistical/neural passes. It errors only
// when the input is not a JPEG.
func Subsampling(imageData []byte) (string, error) {
	scan, err := jpegscan.Parse(imageData)
	if scan == nil {
		return "", fmt.Errorf("subsampling: %w", err)
	}
	return scan.SubsamplingLabel(), nil
}

// signaturesWithBaseline is [Signatures] with an optional caller-supplied
// baseline rendition of imageData, used solely for the coefficient-capacity
// count. A caller that has already losslessly transcoded a progressive frame to
// baseline (e.g. Analyze, which normalizes up front) can pass it here to avoid a
// second redundant transcode. When baselineForCapacity is nil a progressive
// frame is transcoded here on demand.
func signaturesWithBaseline(imageData, baselineForCapacity []byte) (*SignatureReport, error) {
	scan, err := jpegscan.Parse(imageData)
	if scan == nil {
		return nil, fmt.Errorf("signatures: %w", err)
	}

	rep := &SignatureReport{Subsampling: scan.SubsamplingLabel()}

	isBaseline := scan.IsBaseline()
	// F5's quantized DCT coefficients survive in baseline and (losslessly
	// transcodable) progressive frames; in a lossless/arithmetic/re-encoded
	// frame the coefficients are gone and no F5 payload can be recovered.
	decodable := isBaseline || scan.IsProgressive()

	// Measure embedding capacity from the quantized coefficients (baseline-only
	// decoder). A progressive frame holds the IDENTICAL coefficients as its
	// baseline original, so we count on a baseline rendition: the caller's if
	// supplied, otherwise a lossless transcode done here. nonZeroAC == -1 means
	// the decode failed; capacityMeasured records whether a decode was attempted
	// at all, so an undecodable DCT frame is correctly ruled non-viable.
	nonZeroAC := -1
	capacityMeasured := false
	capacityTranscoded := false
	var measureData []byte
	switch {
	case isBaseline:
		measureData = imageData
	case scan.IsProgressive():
		switch {
		case baselineForCapacity != nil:
			measureData, capacityTranscoded = baselineForCapacity, true
		default:
			if tb, terr := transcodeProgressiveToBaseline(imageData); terr == nil {
				measureData, capacityTranscoded = tb, true
			}
		}
	}
	if measureData != nil {
		nonZeroAC = countUsableAC(measureData)
		capacityMeasured = true
	}
	embeddable := nonZeroAC >= minHeaderCoefficients
	// Viable if the format is decodable AND, whenever we ran a coefficient decode,
	// it succeeded with real embedding room (rules out solid colour and
	// undecodable frames). A frame whose capacity we never measured falls back to
	// format-level decodability.
	rep.CarrierViable = decodable && (!capacityMeasured || embeddable)
	rep.StandardQuality = standardLumaQuality(scan)
	rep.Baseline = isBaseline

	add := func(name, desc string, matched bool, weight float64, detail string) {
		if matched {
			rep.Score += weight
		}
		rep.Signatures = append(rep.Signatures, Signature{
			Name: name, Description: desc, Detail: detail, Weight: weight, Matched: matched,
		})
	}

	// 1. Decodable format — F5 coefficients are recoverable only from a baseline
	//    or progressive DCT frame. Lossless/arithmetic/re-encoded = F5 is gone.
	add("decodable_format",
		"baseline or progressive DCT frame whose coefficients can still carry F5",
		decodable, 0.05, sofDetail(scan))

	// 2. Embedding capacity — a solid black/white image has no usable AC
	//    coefficients, so F5 cannot embed anything into it.
	add("embedding_capacity",
		"has enough usable non-zero AC coefficients to carry an F5 header",
		embeddable, 0.05, capacityDetail(nonZeroAC, capacityTranscoded))

	// 3. 4:2:0 chroma subsampling — the James/f5.jar encoder's fixed mode.
	add("chroma_420",
		"4:2:0 chroma subsampling (the James/f5.jar encoder's fixed mode)",
		scan.Is420(), 0.08,
		fmt.Sprintf("subsampling = %s", scan.SubsamplingLabel()))

	// 4. James/f5.jar APP0 — JFIF v1.00 with units=0 and density 1x1
	//    (distinctive; typical encoders use v1.01, units=1 at 72/96 dpi).
	app0Matched, app0Detail := weeksAPP0(scan)
	add("weeks_app0",
		"JFIF v1.00 APP0 with units=0 and 1x1 aspect density, as written by the James/f5.jar encoder",
		app0Matched, 0.25, app0Detail)

	// 5. James/f5.jar COM marker — the hard-coded copyright comment (with its
	//    2-byte length-bug truncation).
	comMatched, comDetail := weeksCOM(scan)
	add("weeks_com",
		"James R. Weeks copyright COM comment (with the f5.jar length-field truncation)",
		comMatched, 0.25, comDetail)

	// 6. IJG-standard quantization tables — BOTH the luminance and chrominance
	//    DQT lie on the standard IJG curve at a single quality, as James/f5.jar
	//    (and libjpeg) derive them. Corroborating, not unique. f5.jar accepts any
	//    quality 1..100 (default 80), so this matches the curve, not a fixed level.
	jointQuality := standardJointQuality(scan)
	add("ijg_quant_tables",
		"both luminance and chrominance quantization tables on the standard IJG quality curve",
		jointQuality > 0, 0.07,
		quantDetail(jointQuality))

	// 7. Combined DHT — f5.jar writes all four standard Annex-K Huffman tables in
	//    a single DHT segment and never optimizes them, so the 416-byte body is a
	//    literal constant. Matching it excludes every Huffman-optimizing encoder.
	dhtMatched, dhtDetail := weeksDHT(scan)
	add("weeks_dht",
		"single combined DHT of standard Annex-K Huffman tables (never optimized)",
		dhtMatched, 0.10, dhtDetail)

	// 8. Combined DQT — both quantization tables packed into one DQT segment
	//    (length 0x0084), the framing f5.jar uses. Pairs with ijg_quant_tables.
	dqtMatched, dqtDetail := weeksCombinedDQT(scan)
	add("weeks_combined_dqt",
		"both 8-bit quantization tables packed into a single DQT segment",
		dqtMatched, 0.05, dqtDetail)

	// 9. Header layout — the exact pre-scan marker order SOI APP0 COM DQT SOF0
	//    DHT SOS, with the COM before the tables and no restart-interval segment.
	orderMatched, orderDetail := weeksMarkerOrder(scan)
	add("weeks_marker_order",
		"header layout SOI APP0 COM DQT SOF0 DHT SOS (COM before tables, no DRI)",
		orderMatched, 0.10, orderDetail)

	// 10. PixelKnot layout — the James/f5.jar encoder DNA (single combined
	//     standard-Annex-K DHT) but with the APP0 JFIF segment and the COM comment
	//     both stripped, leaving the exact order SOI DQT SOF0 DHT SOS. PixelKnot
	//     (guardianproject/F5Android) is the most widely deployed F5 implementation
	//     and removes the APP0/COM that weeks_app0, weeks_com and weeks_marker_order
	//     key on, so those three never fire for it; this is the signature that
	//     catches PixelKnot output. Its weight equals the sum of those three
	//     mutually-exclusive signatures (0.25+0.25+0.10) so a PixelKnot carrier
	//     scores like an f5.jar carrier.
	pkMatched, pkDetail := pixelKnotLayout(imageData, scan)
	add("pixelknot_layout",
		"James/f5.jar encoder tables with APP0 and COM stripped (PixelKnot/F5Android fingerprint)",
		pkMatched, 0.60, pkDetail)

	// 11. (forensic, weight 0) End-of-scan bit padding — f5.jar fills the final
	//     partial entropy byte with 0-bits, where the JPEG recommendation (and
	//     libjpeg) pad with 1-bits. Informational only; never affects the score.
	padMatched, padDetail := zeroBitPad(imageData, scan)
	add("zero_bit_pad",
		"final entropy byte padded with 0-bits (f5.jar) rather than 1-bits (forensic)",
		padMatched, 0.0, padDetail)

	return rep, nil
}

// countUsableAC counts non-zero, non-DC quantized coefficients in a baseline
// JPEG. It returns -1 when the image cannot be decoded (distinct from a decoded
// frame that genuinely has 0 usable AC coefficients, e.g. a solid colour).
func countUsableAC(imageData []byte) int {
	coeffs, err := codec.NewCoefficientExtractor().Extract(imageData)
	if err != nil {
		return -1 // could not decode — distinct from a decoded frame with 0 AC
	}
	n := 0
	for i := range coeffs {
		c := &coeffs[i]
		if c.Row == 0 && c.Col == 0 {
			continue // DC
		}
		if c.Value != 0 {
			n++
		}
	}
	return n
}

// standardLumaQuality returns the IJG quality factor matched by the first
// (luminance) quantization table, or 0.
func standardLumaQuality(scan *jpegscan.Scan) int {
	for i := range scan.QuantTables {
		t := &scan.QuantTables[i]
		if t.Precision != 0 {
			continue
		}
		if q := matchIJGQuality(t.Values, &jpeg.StandardLuminanceQuantTable); q > 0 {
			return q
		}
		break // only the first table is the luminance table
	}
	return 0
}

// standardJointQuality returns the IJG quality q for which BOTH planes match the
// standard tables scaled to the same q: the luminance table (id 0) against the
// standard luminance table and the chrominance table (id 1) against the standard
// chrominance table. It returns 0 unless both agree on one quality. f5.jar (like
// libjpeg) derives both planes from a single quality, so this joint match is a
// stronger fingerprint than the luminance curve alone.
func standardJointQuality(scan *jpegscan.Scan) int {
	q := standardLumaQuality(scan)
	if q == 0 {
		return 0
	}
	for i := range scan.QuantTables {
		t := &scan.QuantTables[i]
		if t.Precision != 0 || t.ID != 1 {
			continue
		}
		if quantMatchesQuality(t.Values, &jpeg.StandardChrominanceQuantTable, q) {
			return q
		}
		return 0 // chrominance table present but off the same-quality curve
	}
	return 0 // no chrominance table (e.g. grayscale): not the f5.jar shape
}

// weeksAPP0 reports whether the JFIF APP0 matches the James/f5.jar fingerprint.
func weeksAPP0(scan *jpegscan.Scan) (matched bool, detail string) {
	a := scan.APP0
	if a == nil {
		return false, "no JFIF APP0 segment"
	}
	// f5.jar forces the JFIF minor-version byte to 0 (version 1.00) whenever the
	// comment is the default Weeks copyright string — a quirk of its WriteHeaders
	// that is rarer than the libjpeg-standard 1.01 and so more discriminating.
	matched = a.VersionMajor == 1 && a.VersionMinor == 0 && a.Units == 0 &&
		a.XDensity == 1 && a.YDensity == 1 && a.ThumbW == 0 && a.ThumbH == 0
	detail = fmt.Sprintf("JFIF %d.%02d units=%d density=%dx%d",
		a.VersionMajor, a.VersionMinor, a.Units, a.XDensity, a.YDensity)
	return matched, detail
}

// weeksDHT reports whether the image carries exactly one DHT segment whose body
// is byte-identical to f5.jar's combined standard Annex-K Huffman tables.
func weeksDHT(scan *jpegscan.Scan) (matched bool, detail string) {
	switch len(scan.DHTSegments) {
	case 0:
		return false, "no DHT segment"
	case 1:
		if weeksStandardDHTBody != nil && bytes.Equal(scan.DHTSegments[0], weeksStandardDHTBody) {
			return true, fmt.Sprintf("single combined DHT, standard Annex-K tables (%d-byte body)",
				len(scan.DHTSegments[0]))
		}
		return false, fmt.Sprintf("single DHT but non-standard or optimized (%d-byte body)",
			len(scan.DHTSegments[0]))
	default:
		return false, fmt.Sprintf("%d DHT segments (f5.jar writes one combined segment)",
			len(scan.DHTSegments))
	}
}

// weeksCombinedDQT reports whether both quantization tables are packed into a
// single 8-bit DQT segment, as f5.jar writes them.
func weeksCombinedDQT(scan *jpegscan.Scan) (matched bool, detail string) {
	if scan.DQTSegmentCount != 1 {
		return false, fmt.Sprintf("%d DQT segments (f5.jar writes one combined segment)",
			scan.DQTSegmentCount)
	}
	if len(scan.QuantTables) != 2 {
		return false, fmt.Sprintf("one DQT segment with %d table(s) (f5.jar packs 2)",
			len(scan.QuantTables))
	}
	for i := range scan.QuantTables {
		if scan.QuantTables[i].Precision != 0 {
			return false, "16-bit quantization precision (f5.jar uses 8-bit)"
		}
	}
	return true, "single DQT segment with both 8-bit tables (length 0x0084)"
}

// weeksMarkerOrder reports whether the pre-scan segment layout is exactly the
// sequence f5.jar emits.
func weeksMarkerOrder(scan *jpegscan.Scan) (matched bool, detail string) {
	got := scan.MarkerOrder
	if len(got) == len(weeksMarkerSequence) {
		same := true
		for i := range weeksMarkerSequence {
			if got[i] != weeksMarkerSequence[i] {
				same = false
				break
			}
		}
		if same {
			return true, "SOI " + markerSeqLabel(got)
		}
	}
	return false, "SOI " + markerSeqLabel(got)
}

// pixelKnotLayout reports whether the image carries PixelKnot's distinctive
// header: the James/f5.jar encoder DNA (one combined standard Annex-K DHT) but
// with the APP0 JFIF segment and the COM comment both absent, leaving the exact
// stripped marker order SOI DQT SOF0 DHT SOS.
//
// Two requirements keep this from firing on the many ordinary encoders that also
// omit a JFIF APP0 (Go's image/jpeg among them): the DHT body must be f5.jar's
// unoptimized combined Annex-K tables, and the final entropy byte must be padded
// with 0-bits as f5.jar's bit writer does (libjpeg and Go pad with 1-bits). The
// absence of APP0/COM *together with* those two f5.jar-lineage traits is what
// identifies PixelKnot. This is mutually exclusive with weeks_app0 / weeks_com /
// weeks_marker_order (which all require APP0+COM present).
func pixelKnotLayout(imageData []byte, scan *jpegscan.Scan) (matched bool, detail string) {
	if scan.APP0 != nil {
		return false, "APP0 JFIF segment present (not stripped)"
	}
	if len(scan.Comments) != 0 {
		return false, fmt.Sprintf("%d COM comment(s) present (not stripped)", len(scan.Comments))
	}
	if dhtMatched, _ := weeksDHT(scan); !dhtMatched {
		return false, "no APP0/COM, but DHT is not f5.jar's combined standard Annex-K tables"
	}
	got := scan.MarkerOrder
	sameOrder := len(got) == len(pixelKnotMarkerSequence)
	for i := 0; sameOrder && i < len(pixelKnotMarkerSequence); i++ {
		if got[i] != pixelKnotMarkerSequence[i] {
			sameOrder = false
		}
	}
	if !sameOrder {
		return false, "no APP0/COM, f5.jar DHT, but layout is SOI " + markerSeqLabel(got)
	}
	// The 0-bit entropy padding separates the f5.jar lineage (PixelKnot) from
	// stdlib/libjpeg encoders that also omit APP0 but pad the final byte with 1s.
	// Surface the padding check's own reason (e.g. "not evaluated: non-baseline
	// frame") rather than asserting 1-bit padding it never measured.
	if padMatched, padDetail := zeroBitPad(imageData, scan); !padMatched {
		return false, "no APP0/COM, f5.jar DHT and layout, but " + padDetail
	}
	return true, "APP0 and COM stripped, f5.jar tables and 0-bit padding, layout SOI " + markerSeqLabel(got)
}

// markerSeqLabel renders a marker sequence as human-readable names.
func markerSeqLabel(seq []int) string {
	if len(seq) == 0 {
		return "(no segments before scan)"
	}
	names := make([]string, len(seq))
	for i, m := range seq {
		names[i] = markerName(m)
	}
	return strings.Join(names, " ")
}

func markerName(m int) string {
	switch {
	case m == mAPP0:
		return "APP0"
	case m == mCOM:
		return "COM"
	case m == mDQT:
		return "DQT"
	case m == mDHT:
		return "DHT"
	case m == mSOS:
		return "SOS"
	case m == 0xDD:
		return "DRI"
	case m >= 0xC0 && m <= 0xCF:
		return fmt.Sprintf("SOF%d", m-0xC0)
	case m >= 0xE0 && m <= 0xEF:
		return fmt.Sprintf("APP%d", m-0xE0)
	default:
		return fmt.Sprintf("0x%02X", m)
	}
}

// weeksCOM reports whether any COM comment carries the James R. Weeks signature.
func weeksCOM(scan *jpegscan.Scan) (matched bool, detail string) {
	for _, c := range scan.Comments {
		if strings.Contains(string(c), weeksCOMSignature) {
			return true, fmt.Sprintf("comment present (%d bytes): %q", len(c), string(c))
		}
	}
	if len(scan.Comments) == 0 {
		return false, "no COM comment"
	}
	return false, fmt.Sprintf("%d non-matching comment(s)", len(scan.Comments))
}

func sofDetail(scan *jpegscan.Scan) string {
	switch {
	case scan.IsBaseline():
		return "SOF0 baseline"
	case scan.IsProgressive():
		// Progressive holds the SAME quantized DCT coefficients as its baseline
		// original, so F5 IS extractable after a lossless progressive->baseline
		// transcode (detect.Analyze does this when normalizeProgressive is set).
		return "SOF2 progressive (F5 extractable after lossless baseline transcode)"
	case scan.IsLossless():
		// True lossless JPEG (SOF3, predictive) has no DCT coefficients at all,
		// so an F5 payload genuinely cannot live here.
		return "lossless predictive (no DCT coefficients — F5 cannot exist)"
	case scan.SOFMarker == 0:
		return "no SOF frame header found"
	default:
		return fmt.Sprintf("SOF marker 0x%02X (not baseline)", scan.SOFMarker)
	}
}

func capacityDetail(nonZeroAC int, transcoded bool) string {
	if nonZeroAC < 0 {
		return "could not measure (frame did not decode, or has no DCT coefficients)"
	}
	if transcoded {
		return fmt.Sprintf("%d usable non-zero AC coefficients (after lossless baseline transcode)", nonZeroAC)
	}
	return fmt.Sprintf("%d usable non-zero AC coefficients", nonZeroAC)
}

func quantDetail(q int) string {
	switch q {
	case 0:
		return "non-standard or mismatched (luma/chroma off the same IJG quality)"
	case 80:
		return "standard IJG quality 80 (the F5 default)"
	default:
		return fmt.Sprintf("standard IJG quality %d", q)
	}
}
