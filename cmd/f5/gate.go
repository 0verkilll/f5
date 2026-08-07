// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/0verkilll/f5/gate"
	"github.com/0verkilll/f5/gate/embedded"
)

// neuralJSON is the neural-gate result block, emitted standalone by `f5 gate`
// and nested under "neural" in `f5 detect -neural -json`.
type neuralJSON struct {
	Verdict      string            `json:"verdict"` // F5_DETECTED | CLEAN | ARTIFACT | SKIP
	Tier         string            `json:"tier"`
	Model        string            `json:"model"`
	Reason       string            `json:"reason,omitempty"`
	GateModels   []gate.NamedScore `json:"gate_models,omitempty"`   // every gate model's p(re-save)
	DetectModels []gate.NamedScore `json:"detect_models,omitempty"` // every detection member's p_stego
	PStego       float64           `json:"p_stego"`
	BetaEst      float64           `json:"beta_est"`
	Threshold    float64           `json:"threshold"`
	GateScore    float64           `json:"gate_score,omitempty"`
	Detected     bool              `json:"detected"`
}

// cliGate runs only the neural pipeline on one JPEG.
func cliGate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	model := fs.String("model", "", "path to a single .onnx model (default: embedded student)")
	models := fs.String("models", "", "directory of ensemble member_N.onnx files (Tier 2)")
	bundle := fs.String("bundle", "", "directory of a 2-stage bundle (overrides the embedded models)")
	tier := fs.String("tier", "1", "embedded tier: 1 (single detector), 2 (9-model ensemble), v10 (33-model)")
	threshold := fs.Float64("threshold", 0, "P(stego) cutoff (0 = model's calibrated default)")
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
	var n *neuralJSON
	switch {
	case *bundle != "":
		n, err = runBundle(data, *bundle)
	case *model != "" || *models != "":
		n, err = runNeuralGate(data, *model, *models, *threshold)
	default:
		ctor, cerr := embeddedTierCtor(*tier)
		if cerr != nil {
			return fail(stderr, cerr)
		}
		n, err = runEmbeddedTier(data, ctor)
	}
	if err != nil {
		return fail(stderr, err)
	}

	var buf bytes.Buffer
	if *asJSON {
		enc := json.NewEncoder(&buf)
		enc.SetIndent("", "  ")
		if err := enc.Encode(n); err != nil {
			return fail(stderr, err)
		}
	} else {
		renderGateReport(&buf, in, n)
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

// runNeuralGate dispatches to the ensemble (Tier 2) or single-model (Tier 1)
// pipeline and returns the neural block. An image too small / undecodable yields
// a SKIP verdict (nil error); only a model-load or unexpected failure errors.
func runNeuralGate(imageData []byte, modelFile, modelsDir string, threshold float64) (*neuralJSON, error) {
	if modelsDir != "" {
		return neuralEnsemble(imageData, modelsDir, threshold)
	}
	return neuralSingle(imageData, modelFile, threshold)
}

// neuralSingle runs the embedded student (modelFile == "") or a caller-supplied
// single .onnx model.
func neuralSingle(imageData []byte, modelFile string, threshold float64) (n *neuralJSON, err error) {
	var (
		d           *gate.Detector
		tier, model string
	)
	if modelFile == "" {
		var opts []gate.Option
		if threshold > 0 {
			opts = append(opts, gate.WithThreshold(float32(threshold)))
		}
		d, err = embedded.NewDetector(opts...)
		tier, model = "single (embedded m_student_m)", "embedded"
	} else {
		t := float32(gate.SingleModelThreshold)
		if threshold > 0 {
			t = float32(threshold)
		}
		d, err = gate.NewDetector(modelFile, gate.WithThreshold(t))
		tier, model = "single (custom)", modelFile
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, d.Close()) }()

	res, derr := d.DetectJPEG(imageData)
	if derr != nil {
		if errors.Is(derr, gate.ErrInvalidInput) {
			return skipNeural(tier, model), nil
		}
		return nil, derr
	}
	return resultNeural(res, tier, model), nil
}

// neuralEnsemble runs the Tier-2 ensemble loaded from a directory of member
// .onnx files (mean of members; DeploymentThreshold by default).
func neuralEnsemble(imageData []byte, modelsDir string, threshold float64) (n *neuralJSON, err error) {
	t := float32(gate.DeploymentThreshold)
	if threshold > 0 {
		t = float32(threshold)
	}
	ens, err := gate.NewEnsembleDetectorFromDir(modelsDir, gate.WithThreshold(t))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, ens.Close()) }()
	if !ens.Available {
		return nil, fmt.Errorf("gate: no member_N.onnx models found in %q", modelsDir)
	}

	er, derr := ens.DetectJPEG(imageData)
	if derr != nil {
		if errors.Is(derr, gate.ErrInvalidInput) {
			return skipNeural(fmt.Sprintf("ensemble (%d members)", ens.NumMembers()), modelsDir), nil
		}
		return nil, derr
	}
	res := gate.Result{PStego: er.PStego, BetaEst: er.BetaEst, IsStego: er.IsStego, Threshold: er.Threshold}
	return resultNeural(res, fmt.Sprintf("ensemble (%d members)", er.MemberCount), modelsDir), nil
}

// runBundle scans one JPEG through a bundle directory (Tier-1 or Tier-2).
func runBundle(imageData []byte, dir string) (n *neuralJSON, err error) {
	b, err := gate.LoadBundle(dir)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	res, serr := b.Scan(imageData)
	if serr != nil {
		return nil, serr
	}
	return scanToNeural(res, b, dir), nil
}

// embeddedTierCtor maps a -tier value to the embedded bundle constructor.
func embeddedTierCtor(tier string) (func() (*gate.Bundle, error), error) {
	switch tier {
	case "1", "":
		return embedded.NewBundle, nil
	case "2":
		return embedded.NewTier2Bundle, nil
	case "v10", "10":
		return embedded.NewV10Bundle, nil
	case "fast":
		return embedded.NewFastBundle, nil
	default:
		return nil, fmt.Errorf("unknown tier %q (use fast, 1, 2, or v10)", tier)
	}
}

// runEmbeddedTier scans one JPEG through a binary-embedded 2-stage pipeline
// built by newBundle — no external files.
func runEmbeddedTier(imageData []byte, newBundle func() (*gate.Bundle, error)) (n *neuralJSON, err error) {
	b, err := newBundle()
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	res, serr := b.Scan(imageData)
	if serr != nil {
		return nil, serr
	}
	return scanToNeural(res, b, "embedded"), nil
}

// scanToNeural converts a bundle scan result to the CLI's neural block.
func scanToNeural(res gate.ScanResult, b *gate.Bundle, model string) *neuralJSON {
	return &neuralJSON{
		Verdict:      string(res.Verdict),
		Tier:         fmt.Sprintf("%s bundle (%d detector + %d gate models)", b.Tier(), b.NumDetectModels(), b.NumGateModels()),
		Model:        model,
		Reason:       res.Reason,
		GateModels:   res.GateModels,
		DetectModels: res.DetectModels,
		PStego:       res.PStego,
		BetaEst:      res.BetaEst,
		Threshold:    gate.F5T,
		GateScore:    res.GateScore,
		Detected:     res.Detected,
	}
}

func skipNeural(tier, model string) *neuralJSON {
	return &neuralJSON{Verdict: string(gate.VerdictSkip), Tier: tier, Model: model}
}

func resultNeural(res gate.Result, tier, model string) *neuralJSON {
	return &neuralJSON{
		Verdict:   string(res.Verdict()),
		Tier:      tier,
		Model:     model,
		PStego:    round3(float64(res.PStego)),
		BetaEst:   round3(float64(res.BetaEst)),
		Threshold: round3(float64(res.Threshold)),
		Detected:  res.IsStego,
	}
}

// renderGateReport prints the standalone `f5 gate` text report.
func renderGateReport(w io.Writer, name string, n *neuralJSON) {
	fmt.Fprintf(w, "F5 neural gate — %s\n\n", name)
	renderNeural(w, n)
}

// renderNeural prints the neural block with EVERY model's raw score (gate +
// detection ensemble), so the full evidence is visible for fine-tuning.
func renderNeural(w io.Writer, n *neuralJSON) {
	fmt.Fprintf(w, "Neural detector (%s)\n", n.Tier)
	// This is the neural STAGE's own call (Stage-1 gate routing + Stage-2 p_stego ≥
	// threshold). In `f5 detect` the authoritative verdict is the FUSED one in the
	// headline above, which can differ (e.g. a high p_stego with no structural
	// fingerprint is SUSPECTED, not F5_DETECTED).
	fmt.Fprintf(w, "  neural call %s\n", n.Verdict)
	if n.Reason != "" {
		fmt.Fprintf(w, "  reason      %s\n", n.Reason)
	}
	if n.Verdict == string(gate.VerdictSkip) {
		return
	}
	if len(n.GateModels) > 0 {
		fmt.Fprintf(w, "  recompression gate (Stage 1)  [x = fired]\n")
		for _, m := range n.GateModels {
			mark := " "
			if m.Fired {
				mark = "x"
			}
			fmt.Fprintf(w, "    [%s] %-20s %.3f  (thr %.3f)\n", mark, m.Name, m.Score, m.Threshold)
		}
	}
	if len(n.DetectModels) > 0 {
		fmt.Fprintf(w, "  detection ensemble (Stage 2)  p_stego per model\n")
		for _, m := range n.DetectModels {
			fmt.Fprintf(w, "    %-16s %-7s %.3f\n", m.Name, m.Kind, m.Score)
		}
		fmt.Fprintf(w, "    %-16s %-7s %.3f  (≥ %.2f ⇒ F5)\n", "MEAN", "", n.PStego, n.Threshold)
	}
}
