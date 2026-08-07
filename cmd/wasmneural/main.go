// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command wasmneural exposes the FULL f5 neural detection pipeline to the browser
// — the same pipeline the `f5` binary runs: the chroma-subsampling rule-out, the
// structural f5.jar/PixelKnot fingerprint, the embedded Tier-2 neural ensemble +
// recompression gate (ARTIFACT routing), all fused through the shared fuse package
// so the verdict matches the binary byte-for-byte on the same image.
//
// It is a SEPARATE, heavier wasm module from cmd/wasm: it embeds ~31 MB of ONNX
// models (≈40 MB wasm) and a single image takes ~1.5–2 s to score in
// single-threaded wasm, so the extension lazy-loads it only for an on-demand
// "deep scan", while the light cmd/wasm structural path handles live page
// scanning. The bundle is built once on first use and reused (wasm is
// single-threaded, so the non-concurrent-safe bundle is safe here).
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/0verkilll/f5/detect"
	"github.com/0verkilll/f5/fuse"
	"github.com/0verkilll/f5/gate"
	"github.com/0verkilll/f5/gate/embedded"
)

// bundle is the lazily-built embedded Tier-2 pipeline (4-member m_enc5 luma
// ensemble + recompression gate) — the binary's default detection tier.
var bundle *gate.Bundle

// ensureBundle builds the embedded bundle on first use. Returns an error string
// (empty on success) rather than panicking.
func ensureBundle() string {
	if bundle != nil {
		return ""
	}
	b, err := embedded.NewTier2Bundle()
	if err != nil {
		return err.Error()
	}
	bundle = b
	return ""
}

// verdictLevel maps the fused F5 verdict to the extension's 0/1/3 severity used
// for border styling. (Level 2 is reserved for the light path's partial
// structural fingerprint.)
func verdictLevel(verdict string) int {
	switch verdict {
	case "F5_DETECTED":
		return 3
	case "SUSPECTED":
		return 2 // neural flags F5 but unconfirmed (no fingerprint) — surfaced, not hidden
	case "ARTIFACT":
		return 1
	default: // CLEAN, SKIP, ruled-out
		return 0
	}
}

// namedScores converts gate model breakdowns to a JSON-friendly slice.
func namedScores(in []gate.NamedScore) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, s := range in {
		m := map[string]any{"name": s.Name, "kind": s.Kind, "score": s.Score}
		if s.Threshold != 0 {
			m["threshold"] = s.Threshold
			m["fired"] = s.Fired
		}
		out = append(out, m)
	}
	return out
}

// scanNeural runs the full pipeline on a Uint8Array of JPEG bytes and returns a
// JSON string. Never panics: detect recovers internally and we guard every step,
// so a bad image on a page can't crash the extension.
func scanNeural(_ js.Value, args []js.Value) any {
	if len(args) < 1 || args[0].IsNull() || args[0].IsUndefined() {
		return errJSON("no input bytes")
	}
	n := args[0].Get("length").Int()
	if n <= 0 {
		return errJSON("empty input")
	}
	buf := make([]byte, n)
	js.CopyBytesToGo(buf, args[0])

	// Structural signatures (cheap) — also yields the baseline flag used by the
	// fusion's §6 override-bar selection. An undecodable / non-JPEG input is a SKIP
	// (matching the binary's scanOne), not an error.
	sig, err := detect.Signatures(buf)
	if err != nil {
		return skipJSON(err.Error())
	}

	signals := fuse.Signals{
		HasSignatures: true,
		StructScore:   sig.Score,
		Baseline:      sig.Baseline,
	}

	out := map[string]any{
		"subsampling":    sig.Subsampling,
		"struct_score":   sig.Score,
		"baseline":       sig.Baseline,
		"carrier_viable": sig.CarrierViable,
		"quality":        sig.StandardQuality,
	}

	// Run the neural ensemble on every decodable frame.
	if e := ensureBundle(); e != "" {
		return errJSON("model load: " + e)
	}
	sr, serr := bundle.Scan(buf)
	if serr != nil {
		return errJSON(serr.Error())
	}
	signals.HasNeural = true
	signals.NeuralP = sr.PStego
	signals.GateVerdict = string(sr.Verdict)
	signals.GateScore = sr.GateScore
	out["neural"] = map[string]any{
		"verdict":       string(sr.Verdict),
		"p_stego":       sr.PStego,
		"beta_est":      sr.BetaEst,
		"gate_score":    sr.GateScore,
		"gate_models":   namedScores(sr.GateModels),
		"detect_models": namedScores(sr.DetectModels),
		"members":       sr.Members,
		"threshold":     gate.F5T,
	}

	fr := fuse.Combine(signals)
	out["verdict"] = fr.Verdict // F5_DETECTED | CLEAN | ARTIFACT | SKIP
	out["level"] = verdictLevel(fr.Verdict)
	out["score"] = fr.Score
	out["neural_p"] = fr.NeuralP
	out["beta_conf"] = fr.BetaConf
	out["rationale"] = fr.Rationale
	out["basis"] = fr.Basis

	b, jerr := json.Marshal(out)
	if jerr != nil {
		return errJSON(jerr.Error())
	}
	return string(b)
}

func errJSON(msg string) string {
	b, err := json.Marshal(map[string]any{"error": msg, "verdict": "error", "level": 0})
	if err != nil {
		return `{"error":"marshal failed","verdict":"error","level":0}`
	}
	return string(b)
}

// skipJSON reports an undecodable / non-JPEG input as SKIP (parity with the
// binary's scanOne), not an error.
func skipJSON(reason string) string {
	b, err := json.Marshal(map[string]any{"verdict": "SKIP", "level": 0, "reason": reason})
	if err != nil {
		return `{"verdict":"SKIP","level":0}`
	}
	return string(b)
}

func main() {
	js.Global().Set("f5neural", js.FuncOf(scanNeural))
	js.Global().Get("console").Call("log", "f5-neural wasm ready")
	select {} // keep the Go runtime alive for the registered callback
}
