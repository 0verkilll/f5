// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command wasm exposes the f5 light-detection path (structural f5.jar/PixelKnot
// fingerprint + the Fridrich β attack) to the browser as a syscall/js function,
// for the f5-scan extension. It deliberately
// excludes the neural ensemble: the models are ~31 MB and ONNX inference in
// single-threaded wasm is too slow for live page scanning, whereas the structural
// fingerprint is the strongest fast real-world signal for actual F5-tool output.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/0verkilll/f5/detect"
)

// scan runs the structural signatures (+ β when args[1] is true) on a Uint8Array
// of JPEG bytes and returns a JSON string. Never panics (detect recovers; we guard
// shape errors) so a bad image on a page can't crash the extension.
func scan(_ js.Value, args []js.Value) any {
	if len(args) < 1 || args[0].IsNull() || args[0].IsUndefined() {
		return errJSON("no input bytes")
	}
	n := args[0].Get("length").Int()
	if n <= 0 {
		return errJSON("empty input")
	}
	buf := make([]byte, n)
	js.CopyBytesToGo(buf, args[0])
	runBeta := len(args) > 1 && args[1].Truthy()

	sig, err := detect.Signatures(buf)
	if err != nil {
		return errJSON(err.Error())
	}

	out := map[string]any{
		"subsampling":    sig.Subsampling,
		"struct_score":   sig.Score,
		"baseline":       sig.Baseline,
		"carrier_viable": sig.CarrierViable,
		"quality":        sig.StandardQuality,
	}
	sigs := make([]map[string]any, 0, len(sig.Signatures))
	for _, s := range sig.Signatures {
		sigs = append(sigs, map[string]any{
			"name": s.Name, "matched": s.Matched, "detail": s.Detail,
		})
	}
	out["signatures"] = sigs

	// Verdict without the neural net: the structural fingerprint score graduates
	// how strongly the file looks like f5.jar (~1.0) or PixelKnot (~0.4, APP0/COM
	// stripped) output; β corroborates.
	verdict, level := "clean", 0
	switch {
	case sig.CarrierViable && sig.Score >= 0.85:
		verdict, level = "f5_fingerprint", 3 // strong f5.jar encoder fingerprint
	case sig.CarrierViable && sig.Score >= 0.35:
		verdict, level = "partial_fingerprint", 2 // PixelKnot-like / partial (pk-luke ≈0.40)
	}

	if runBeta {
		detected, conf, berr := detect.DetectF5(buf)
		if berr == nil {
			out["beta_detected"] = detected
			out["beta_confidence"] = conf
			if detected && level < 3 {
				verdict, level = "beta_hit", maxInt(level, 2)
			}
		}
	}
	out["verdict"] = verdict
	out["level"] = level // 0 clean/ruled-out, 2 candidate, 3 strong
	b, jerr := json.Marshal(out)
	if jerr != nil {
		return errJSON(jerr.Error())
	}
	return string(b)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func errJSON(msg string) string {
	b, err := json.Marshal(map[string]any{"error": msg, "verdict": "error", "level": 0})
	if err != nil {
		return `{"error":"marshal failed","verdict":"error","level":0}`
	}
	return string(b)
}

func main() {
	js.Global().Set("f5scan", js.FuncOf(scan))
	js.Global().Get("console").Call("log", "f5-scan wasm ready")
	select {} // keep the Go runtime alive for the registered callback
}
