// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/0verkilll/f5/detect"
	"github.com/0verkilll/f5/fuse"
)

const usage = `f5 - F5 JPEG steganography toolkit

Usage:
  f5 <command> [flags]
  f5                      launch the interactive TUI (when stdout is a terminal)
  f5 tui                  force the interactive TUI

Commands:
  detect    <in.jpg> [-tier 1|2|v10|none] [-json] [-o FILE]   full F5 analysis: fuses the
                                                Fridrich β attack + structural signatures + the neural
                                                ensemble (default tier 2) into one overall score
  scan      <dir> [-tier 1|2|v10|none] [-workers N] [-format csv|jsonl] [-o FILE] [-f5-only]
                                                batch-scan a directory in parallel (models loaded
                                                once); writes per-image results + throughput
  gate      <in.jpg> [-tier 1|2|v10] [-bundle DIR] [-json] [-o FILE]   neural CNN detector only
                                                (pure-Go ONNX), all tiers EMBEDDED in the binary:
                                                tier 1 (single), 2 (9-model), v10 (33-model). -bundle
                                                DIR loads an external bundle (scripts/build_bundle.sh).
  embed     <cover.jpg> -p PASS (-m MSG | -in F) -o OUT.jpg   hide a message
  embed-jar <image> -p PASS (-m MSG | -in F) [-q 80] -o OUT.jpg
                                                hide a message, emit a JPEG
                                                byte-identical to the reference f5.jar
  embed-x   <cover.jpg> -p PASS (-m MSG | -in F) [-encoder libjpeg] -o OUT.jpg
                                                hide a message and re-encode through a
                                                non-f5.jar encoder profile (cross-encoder F5
                                                test data: extractable, no f5.jar fingerprint)
  extract   <stego.jpg> -p PASS [-o OUT]        recover a hidden message
  encode    <image> [-q 80] -o OUT.jpg          encode an image to an f5.jar JPEG
  help                                          show this help
  version                                       print the version
`

const version = "f5 0.1.0"

// runCLI executes a single non-interactive command and returns a process exit
// code. stdout/stderr are injected for testability.
func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "detect":
		return cliDetect(rest, stdout, stderr)
	case "gate":
		return cliGate(rest, stdout, stderr)
	case "scan":
		return cliScan(rest, stdout, stderr)
	case "embed":
		return cliEmbed(rest, stdout, stderr)
	case "embed-jar":
		return cliEmbedJar(rest, stdout, stderr)
	case "embed-x":
		return cliEmbedX(rest, stdout, stderr)
	case "reencode":
		return cliReencode(rest, stdout, stderr)
	case "extract":
		return cliExtract(rest, stdout, stderr)
	case "encode":
		return cliEncode(rest, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, version)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", cmd, usage)
		return 2
	}
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, "error:", err)
	return 1
}

// parseInput parses flags and the single required positional file argument,
// accepting the file either before the flags (the natural "f5 detect x.jpg
// -json" form) or after them. It returns the path and ok=false if parsing failed
// or the file was missing (the error is already written to the flag set output).
func parseInput(fs *flag.FlagSet, args []string, what string) (string, bool) {
	var pos string
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		pos, rest = args[0], args[1:]
	}
	if err := fs.Parse(rest); err != nil {
		return "", false
	}
	if pos == "" && fs.NArg() >= 1 {
		pos = fs.Arg(0)
	}
	if pos == "" {
		fmt.Fprintf(fs.Output(), "error: missing %s argument\n", what)
		return "", false
	}
	return pos, true
}

func cliDetect(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("detect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	threshold := fs.Float64("threshold", 0, "detection beta threshold (0 = library default)")
	tier := fs.String("tier", "v10", "neural ensemble tier: v10 (all 33), 2 (best-detection 9), 1, or 'none'")
	model := fs.String("model", "", "neural: path to a custom single .onnx model")
	models := fs.String("models", "", "neural: directory of a custom ensemble")
	verbose := fs.Bool("v", false, "verbose: show every model + signature score")
	asJSON := fs.Bool("json", false, "emit the result as JSON")
	out := fs.String("o", "", "write the report to this file instead of stdout")
	in, ok := parseInput(fs, args, "input JPEG")
	if !ok {
		return 2
	}
	data, err := os.ReadFile(in) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := opDetect(data, *threshold)
	if err != nil {
		return fail(stderr, err)
	}

	// The full pipeline runs the neural stage by DEFAULT (it dominates the fused
	// score); -tier selects the ensemble and "none" skips it.
	var neuralRes *neuralJSON
	switch {
	case *model != "" || *models != "":
		neuralRes, err = runNeuralGate(data, *model, *models, 0)
	case *tier == "none" || *tier == "off" || *tier == "0":
		// neural stage skipped — fused score falls back to β + signatures
	default:
		ctor, cerr := embeddedTierCtor(*tier)
		if cerr != nil {
			return fail(stderr, cerr)
		}
		neuralRes, err = runEmbeddedTier(data, ctor)
	}
	if err != nil {
		return fail(stderr, err)
	}

	// Render once into a buffer, then send it to the output file or stdout.
	var buf bytes.Buffer
	if *asJSON {
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		if err := enc.Encode(buildDetectJSON(in, &res, neuralRes)); err != nil {
			return fail(stderr, err)
		}
	} else {
		renderDetectReport(&buf, in, &res, neuralRes, *verbose)
	}

	if *out != "" {
		if err := os.WriteFile(*out, buf.Bytes(), 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
			return fail(stderr, err)
		}
		fmt.Fprintf(stdout, "wrote %s (%d bytes)\n", *out, buf.Len())
		return 0
	}
	if _, err := stdout.Write(buf.Bytes()); err != nil {
		return fail(stderr, err)
	}
	return 0
}

// buildDetectJSON assembles the stable wire format from a detection result. The
// statistical histogram attack is the first entry in the unified Signatures
// array, followed by every structural signature, so all checks share one schema.
func buildDetectJSON(name string, r *DetectResult, neural *neuralJSON) detectJSON {
	out := detectJSON{
		File:       name,
		Verdict:    r.Verdict,
		Detected:   r.Detected,
		Assessment: detectAssessment(r),
		Neural:     neural,
		Overall:    combineScore(r, neural),
		Statistical: statisticalJSON{
			Method:             "fridrich-2002",
			Reliability:        r.Reliability,
			InconclusiveReason: r.InconclusiveReason,
			Beta:               round3(r.Beta),
			Threshold:          r.Threshold,
			Confidence:         round3(r.Confidence),
			Quality:            r.Quality,
			BestPrimaryQuality: r.BestQuality,
			EstimatedBytes:     r.EstimatedBytes,
			Saturated:          r.Saturated,
			DoubleCompressed:   r.DoubleCompressed,
		},
	}
	// raw_beta is reported only when calibration actually moved β.
	if math.Abs(r.RawBeta-r.Beta) > 0.0005 {
		rb := round3(r.RawBeta)
		out.Statistical.RawBeta = &rb
	}

	// Unified signatures array: the statistical histogram attack first. It has no
	// weight — it is the primary detector (reported as β/verdict/overall), not a
	// contributor to the structural fingerprint score.
	out.Signatures = append(out.Signatures, signatureJSON{
		Name:        "histogram_attack",
		Category:    "statistical",
		Result:      statResultWord(r.Verdict),
		Detail:      statDetail(r),
		Description: "Fridrich crop+blur+recompress cover-histogram comparison; yields the modification rate β",
	})
	if s := r.Signatures; s != nil {
		out.Fingerprint = fingerprintJSON{
			Subsampling:     s.Subsampling,
			Score:           s.Score,
			StandardQuality: s.StandardQuality,
			CarrierViable:   s.CarrierViable,
		}
		for _, sig := range s.Signatures {
			w := sig.Weight
			out.Signatures = append(out.Signatures, signatureJSON{
				Name:        sig.Name,
				Category:    "structural",
				Result:      sigResultWord(sig.Matched),
				Detail:      sig.Detail,
				Description: sig.Description,
				Weight:      &w,
			})
		}
	}
	return out
}

// round3 rounds a β/confidence value to 3 decimals for compact JSON.
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

func statResultWord(verdict string) string {
	switch verdict {
	case "stego_detected":
		return "match"
	case "inconclusive":
		return "inconclusive"
	default:
		return "no_match"
	}
}

func sigResultWord(matched bool) string {
	if matched {
		return "match"
	}
	return "no_match"
}

// renderDetectReport prints a scannable report: the headline verdict + score
// first, then one line per detector showing its weighted CONTRIBUTION to the
// score (what you tune), then a compact signature row. Use verbose for the full
// per-model breakdown; -json carries every value.
func renderDetectReport(w io.Writer, name string, r *DetectResult, neural *neuralJSON, verbose bool) {
	ov := combineScore(r, neural)
	fmt.Fprintf(w, "F5 detection — %s\n\n", name)

	// --- Headline + how the score was built (weight × value = contribution) ---
	if ov.Basis == "combined" {
		fmt.Fprintf(w, "  VERDICT  %-12s  score %.3f / 1.00   (≥ %.2f ⇒ F5)\n\n", ov.Verdict, ov.Score, fuse.Threshold)
		fmt.Fprintf(w, "    neural ensemble     %.2f × %.3f = %.3f   %s\n",
			fuse.WNeural, ov.NeuralP, fuse.WNeural*ov.NeuralP, neuralSummary(neural))
		fmt.Fprintf(w, "    Fridrich β attack   %.2f × %.3f = %.3f   %s\n",
			fuse.WBeta, ov.BetaConf, fuse.WBeta*ov.BetaConf, betaSummary(r))
		fmt.Fprintf(w, "    structural          %.2f × %.3f = %.3f   %s\n",
			fuse.WStruct, ov.StructScore, fuse.WStruct*ov.StructScore, structSummary(r))
		fmt.Fprintf(w, "    %-33s= %.3f\n", "TOTAL", ov.Score)
	} else {
		// Gate override (ARTIFACT / SKIP).
		fmt.Fprintf(w, "  VERDICT  %s\n  %s\n", ov.Verdict, ov.Rationale)
	}

	// --- Every discrete check, shown by default ---
	renderGateChecks(w, neural)
	renderSigChecks(w, r)
	renderBetaCheck(w, r)

	// --- The 33-model detection ensemble: full list only under -v ---
	if verbose {
		renderDetectionModels(w, neural)
	} else if neural != nil && len(neural.DetectModels) > 0 {
		fmt.Fprintf(w, "\n  -v: all %d detection-model scores   -json: full data\n", len(neural.DetectModels))
	}
}

// renderGateChecks prints every Stage-1 recompression-gate model.
func renderGateChecks(w io.Writer, n *neuralJSON) {
	if n == nil || len(n.GateModels) == 0 {
		return
	}
	fired := false
	fmt.Fprintf(w, "\n  recompression gate (Stage 1)  [x = fired ⇒ ARTIFACT]\n")
	for _, m := range n.GateModels {
		mark := " "
		if m.Fired {
			mark = "x"
			fired = true
		}
		fmt.Fprintf(w, "    [%s] %-20s %.3f  (thr %.3f)\n", mark, m.Name, m.Score, m.Threshold)
	}
	if !fired {
		fmt.Fprintf(w, "    → genuine image (no re-save artifact)\n")
	}
}

// renderSigChecks prints every structural signature in full.
func renderSigChecks(w io.Writer, r *DetectResult) {
	s := r.Signatures
	if s == nil {
		return
	}
	fmt.Fprintf(w, "\n  structural signatures  (score %.2f / 1.00, %s, %s)\n", s.Score, viableWord(s), s.Subsampling)
	for _, sig := range s.Signatures {
		mark := " "
		if sig.Matched {
			mark = "x"
		}
		fmt.Fprintf(w, "    [%s] %-20s %s\n", mark, sig.Name, sig.Detail)
	}
}

// renderBetaCheck prints the Fridrich β attack detail line.
func renderBetaCheck(w io.Writer, r *DetectResult) {
	status := "clean"
	switch {
	case r.Saturated || r.Reliability == "unreliable" || r.Verdict == "inconclusive":
		status = "inconclusive (not counted in score)"
	case r.Detected:
		status = "F5 detected"
	}
	fmt.Fprintf(w, "\n  Fridrich β attack\n")
	fmt.Fprintf(w, "    β %.3f (thr %.3f) · Q%d · %s → %s\n", r.Beta, r.Threshold, r.Quality, r.Reliability, status)
	if r.DoubleCompressed {
		fmt.Fprintf(w, "    double-compression: yes (best primary Q%d)\n", r.BestQuality)
	}
}

// renderDetectionModels prints every Stage-2 detection member's p_stego (-v).
func renderDetectionModels(w io.Writer, n *neuralJSON) {
	if n == nil || len(n.DetectModels) == 0 {
		return
	}
	fmt.Fprintf(w, "\n  detection ensemble (Stage 2)  p_stego per model\n")
	for _, m := range n.DetectModels {
		fmt.Fprintf(w, "    %-16s %-7s %.3f\n", m.Name, m.Kind, m.Score)
	}
	fmt.Fprintf(w, "    %-16s %-7s %.3f  (≥ %.2f ⇒ F5)\n", "MEAN", "", n.PStego, n.Threshold)
}

// neuralSummary is the one-line neural-ensemble summary for the contribution
// row: the mean p_stego plus the spread and how many members cross threshold.
func neuralSummary(n *neuralJSON) string {
	if n == nil {
		return "not run (-tier none)"
	}
	if len(n.DetectModels) == 0 {
		return fmt.Sprintf("p_stego %.3f", n.PStego)
	}
	mn, mx := 1.0, 0.0
	over := 0
	for _, m := range n.DetectModels {
		if m.Score < mn {
			mn = m.Score
		}
		if m.Score > mx {
			mx = m.Score
		}
		if m.Score >= n.Threshold {
			over++
		}
	}
	return fmt.Sprintf("%d models: range %.2f–%.2f, %d≥%.2f", len(n.DetectModels), mn, mx, over, n.Threshold)
}

// betaSummary is the one-line Fridrich-β summary for the contribution row.
func betaSummary(r *DetectResult) string {
	switch {
	case r.Saturated || r.Reliability == "unreliable" || r.Verdict == "inconclusive":
		return fmt.Sprintf("β %.2f inconclusive (Q%d, %s) — not counted", r.Beta, r.Quality, r.Reliability)
	case r.Detected:
		return fmt.Sprintf("β %.3f detected (Q%d)", r.Beta, r.Quality)
	default:
		return fmt.Sprintf("β %.3f clean (Q%d)", r.Beta, r.Quality)
	}
}

// structSummary is the one-line structural-fingerprint summary.
func structSummary(r *DetectResult) string {
	if r.Signatures == nil {
		return "—"
	}
	return fmt.Sprintf("%s carrier, subsampling %s", viableWord(r.Signatures), r.Signatures.Subsampling)
}

func viableWord(s *detect.SignatureReport) string {
	if s.CarrierViable {
		return "viable"
	}
	return "not-viable"
}

// statDetail renders the one-line detail for the histogram (β) attack signature.
func statDetail(r *DetectResult) string {
	switch r.Verdict {
	case "stego_detected":
		return fmt.Sprintf("β %.2f ≥ %.2f — cover-histogram comparison indicates F5", r.Beta, r.Threshold)
	case "inconclusive":
		return fmt.Sprintf("β %.2f — inconclusive (see attack above)", r.Beta)
	default:
		return fmt.Sprintf("β %.2f < %.2f — no modification signal", r.Beta, r.Threshold)
	}
}

// shortReason renders a one-clause reason for an inconclusive verdict, derived
// from the result flags rather than the library's longer message.
func shortReason(r *DetectResult) string {
	switch {
	case r.Saturated:
		return "β saturated, cover reconstruction diverged"
	case r.Reliability == "unreliable":
		return "quality too high for reliable estimation"
	case r.Reliability == "insufficient":
		return "quality too low to carry F5"
	case r.Reliability == "degraded":
		return "low quality, reduced accuracy"
	case r.InconclusiveReason != "":
		return r.InconclusiveReason
	default:
		return "could not decide"
	}
}

// detectAssessment reads the statistical verdict and the signature fingerprint
// together into a single plain-language conclusion.
func detectAssessment(r *DetectResult) string {
	var stat string
	switch r.Verdict {
	case "stego_detected":
		stat = fmt.Sprintf("F5 payload detected (β=%.2f)", r.Beta)
		if r.EstimatedBytes > 0 {
			stat += fmt.Sprintf(", ~%d bytes", r.EstimatedBytes)
		}
	case "inconclusive":
		stat = "statistically inconclusive (" + shortReason(r) + ")"
	default:
		stat = "no statistical F5 signal"
	}

	s := r.Signatures
	if s == nil {
		return stat + "."
	}
	switch {
	case !s.CarrierViable:
		return stat + "; cannot carry F5 (not decodable, or no capacity)."
	case sigMatched(s, "weeks_com") || sigMatched(s, "weeks_app0"):
		return fmt.Sprintf("%s; structural fingerprint matches a James/f5.jar carrier (%.2f).", stat, s.Score)
	case sigMatched(s, "pixelknot_layout"):
		return fmt.Sprintf("%s; structural fingerprint matches a PixelKnot carrier — f5.jar engine with APP0/COM stripped (%.2f).", stat, s.Score)
	case s.Score >= 0.5:
		return fmt.Sprintf("%s; plausible F5 carrier (%.2f), no James/PixelKnot marker.", stat, s.Score)
	default:
		return fmt.Sprintf("%s; weak structural match (%.2f).", stat, s.Score)
	}
}

func sigMatched(s *detect.SignatureReport, name string) bool {
	for _, sig := range s.Signatures {
		if sig.Name == name {
			return sig.Matched
		}
	}
	return false
}

func cliEmbed(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("embed", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pass := fs.String("p", "", "password (required)")
	msg := fs.String("m", "", "message text to embed")
	inFile := fs.String("in", "", "read the message from this file instead of -m")
	out := fs.String("o", "", "output stego JPEG path (required)")
	cover, ok := parseInput(fs, args, "cover JPEG")
	if !ok {
		return 2
	}
	if *pass == "" || *out == "" {
		return fail(stderr, fmt.Errorf("both -p and -o are required"))
	}
	message := []byte(*msg)
	if *inFile != "" {
		data, err := os.ReadFile(*inFile) //nolint:gosec // user-named input path is read by design (CLI/TUI)
		if err != nil {
			return fail(stderr, err)
		}
		message = data
	}
	if len(message) == 0 {
		return fail(stderr, fmt.Errorf("empty message: pass -m or -in"))
	}
	coverData, err := os.ReadFile(cover) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := opEmbed(coverData, *pass, message)
	if err != nil {
		return fail(stderr, err)
	}
	if err := os.WriteFile(*out, res.Output, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "embedded %d bytes at k=%d (%d shrinkage events) -> %s\n",
		res.BytesEmbedded, res.KParameter, res.ShrinkageCount, *out)
	return 0
}

// cliReencode re-encodes a JPEG through a non-f5.jar encoder profile without
// changing any coefficient — preserving any F5 payload while replacing the
// encoder fingerprint. Used to turn genuine f5.jar stego into cross-encoder test
// carriers.
func cliReencode(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("reencode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	encoder := fs.String("encoder", "libjpeg", "encoder profile ("+profileNames()+")")
	out := fs.String("o", "", "output JPEG path (required)")
	in, ok := parseInput(fs, args, "input JPEG")
	if !ok {
		return 2
	}
	if *out == "" {
		return fail(stderr, fmt.Errorf("-o is required"))
	}
	prof, known := encoderProfiles[*encoder]
	if !known {
		return fail(stderr, fmt.Errorf("unknown encoder profile %q (have: %s)", *encoder, profileNames()))
	}
	data, err := os.ReadFile(in) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return fail(stderr, err)
	}
	out2, err := opReencode(data, prof.opts)
	if err != nil {
		return fail(stderr, err)
	}
	if err := os.WriteFile(*out, out2, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "re-encoded via %q profile -> %s (%d bytes, coefficients preserved)\n", *encoder, *out, len(out2))
	return 0
}

// cliEmbedX embeds F5 into a JPEG cover and re-encodes the coefficients through a
// non-f5.jar encoder profile, producing a cross-encoder F5 carrier (extractable,
// no f5.jar fingerprint) for testing/research of the cross-encoder detection path.
func cliEmbedX(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("embed-x", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pass := fs.String("p", "", "password (required)")
	msg := fs.String("m", "", "message text to embed")
	inFile := fs.String("in", "", "read the message from this file instead of -m")
	encoder := fs.String("encoder", "libjpeg", "encoder profile ("+profileNames()+")")
	out := fs.String("o", "", "output stego JPEG path (required)")
	cover, ok := parseInput(fs, args, "cover JPEG")
	if !ok {
		return 2
	}
	if *pass == "" || *out == "" {
		return fail(stderr, fmt.Errorf("both -p and -o are required"))
	}
	prof, known := encoderProfiles[*encoder]
	if !known {
		return fail(stderr, fmt.Errorf("unknown encoder profile %q (have: %s)", *encoder, profileNames()))
	}
	message := []byte(*msg)
	if *inFile != "" {
		data, err := os.ReadFile(*inFile) //nolint:gosec // user-named input path is read by design (CLI/TUI)
		if err != nil {
			return fail(stderr, err)
		}
		message = data
	}
	if len(message) == 0 {
		return fail(stderr, fmt.Errorf("empty message: pass -m or -in"))
	}
	coverData, err := os.ReadFile(cover) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := opEmbedEncoder(coverData, *pass, message, prof.opts)
	if err != nil {
		return fail(stderr, err)
	}
	if err := os.WriteFile(*out, res.Output, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "embedded %d bytes at k=%d via %q profile -> %s (%d bytes, extract-verified, non-f5.jar fingerprint)\n",
		res.BytesEmbedded, res.KParameter, *encoder, *out, len(res.Output))
	return 0
}

func cliEmbedJar(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("embed-jar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pass := fs.String("p", "", "password (required)")
	msg := fs.String("m", "", "message text to embed")
	inFile := fs.String("in", "", "read the message from this file instead of -m")
	quality := fs.Int("q", 80, "JPEG quality (1-100)")
	out := fs.String("o", "", "output stego JPEG path (required)")
	in, ok := parseInput(fs, args, "input image")
	if !ok {
		return 2
	}
	if *pass == "" || *out == "" {
		return fail(stderr, fmt.Errorf("both -p and -o are required"))
	}
	message := []byte(*msg)
	if *inFile != "" {
		data, err := os.ReadFile(*inFile) //nolint:gosec // user-named input path is read by design (CLI/TUI)
		if err != nil {
			return fail(stderr, err)
		}
		message = data
	}
	if len(message) == 0 {
		return fail(stderr, fmt.Errorf("empty message: pass -m or -in"))
	}
	imgData, err := os.ReadFile(in) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return fail(stderr, err)
	}
	stego, err := opEmbedJar(imgData, *quality, *pass, message)
	if err != nil {
		return fail(stderr, err)
	}
	if err := os.WriteFile(*out, stego, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "embedded %d bytes -> %s (%d bytes, byte-identical to f5.jar)\n", len(message), *out, len(stego))
	return 0
}

func cliExtract(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pass := fs.String("p", "", "password (required)")
	out := fs.String("o", "", "write the recovered message to this file (default: stdout)")
	stego, ok := parseInput(fs, args, "stego JPEG")
	if !ok {
		return 2
	}
	if *pass == "" {
		return fail(stderr, fmt.Errorf("-p is required"))
	}
	data, err := os.ReadFile(stego) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return fail(stderr, err)
	}
	msg, err := opExtract(data, *pass)
	if err != nil {
		return fail(stderr, err)
	}
	if *out != "" {
		if err := os.WriteFile(*out, msg, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
			return fail(stderr, err)
		}
		fmt.Fprintf(stdout, "recovered %d bytes -> %s\n", len(msg), *out)
		return 0
	}
	if _, err := stdout.Write(msg); err != nil {
		return fail(stderr, err)
	}
	return 0
}

func cliEncode(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("encode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	quality := fs.Int("q", 80, "JPEG quality (1-100)")
	out := fs.String("o", "", "output JPEG path (required)")
	in, ok := parseInput(fs, args, "input image")
	if !ok {
		return 2
	}
	if *out == "" {
		return fail(stderr, fmt.Errorf("-o is required"))
	}
	data, err := os.ReadFile(in) //nolint:gosec // user-named input path is read by design (CLI/TUI)
	if err != nil {
		return fail(stderr, err)
	}
	res, err := opEncode(data, *quality)
	if err != nil {
		return fail(stderr, err)
	}
	if err := os.WriteFile(*out, res.Output, 0o600); err != nil { //nolint:gosec // user-named output path is written by design (CLI/TUI)
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "encoded %dx%d image to %d bytes -> %s\n", res.Width, res.Height, len(res.Output), *out)
	return 0
}
