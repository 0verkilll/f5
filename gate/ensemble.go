// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// EnsembleResult is the per-image verdict emitted by EnsembleDetector. PStego
// and BetaEst are arithmetic means over all member Results. IsStego is the
// threshold-applied binary call on the averaged PStego.
//
// When Available is false the numeric fields are zero-valued and must not be
// used to make any inference decision — the model was not loaded.
type EnsembleResult struct {
	MemberCount int
	PStego      float32
	BetaEst     float32
	Threshold   float32
	IsStego     bool
	Available   bool
}

// EnsembleDetector wraps a slice of *Detector and combines their per-image
// outputs via arithmetic mean (uniform-mean rule).
//
// EnsembleDetector is NOT safe for concurrent use across goroutines — each
// member Detector owns an engine with the same constraint. Guard with a
// sync.Mutex or construct one EnsembleDetector per goroutine.
type EnsembleDetector struct {
	members   []*Detector
	threshold float32
	// Available is true only when at least one member was loaded.
	Available bool
}

// manifestEntry is one record in the optional manifest.json alongside the
// member .onnx files. Used only for informational ordering; its absence is not
// an error.
type manifestEntry struct {
	AUC  float64 `json:"auc"`
	Step int     `json:"step"`
}

// NewEnsembleDetectorFromDir loads all member .onnx files from dir. It first
// attempts to read manifest.json for ordered member names; if absent it falls
// back to glob member_0.onnx … member_4.onnx. If dir is empty or no .onnx files
// are found, the returned detector has Available=false and nil error — callers
// must check Available before using DetectJPEG. If any member fails to load,
// already-opened members are closed and the error is returned (fail-fast).
func NewEnsembleDetectorFromDir(dir string, opts ...Option) (*EnsembleDetector, error) {
	if dir == "" {
		return &EnsembleDetector{threshold: DefaultThreshold}, nil
	}

	paths := resolveEnsemblePaths(dir)
	if len(paths) == 0 {
		return &EnsembleDetector{threshold: DefaultThreshold}, nil
	}

	members := make([]*Detector, 0, len(paths))
	for _, p := range paths {
		det, err := NewDetector(p, opts...)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("gate: ensemble load %q: %w", p, err), closeAll(members))
		}
		members = append(members, det)
	}

	return &EnsembleDetector{
		members:   members,
		threshold: applyThresholdOpts(opts),
		Available: true,
	}, nil
}

// NewEnsembleDetectorFromBytes loads members from in-memory .onnx byte slices.
// An empty or nil members slice returns Available=false with nil error. If any
// member fails, already-opened members are closed and the error is returned.
func NewEnsembleDetectorFromBytes(members [][]byte, opts ...Option) (*EnsembleDetector, error) {
	if len(members) == 0 {
		return &EnsembleDetector{threshold: DefaultThreshold}, nil
	}

	loaded := make([]*Detector, 0, len(members))
	for i, b := range members {
		if len(b) == 0 {
			continue
		}
		det, err := NewDetectorFromBytes(b, opts...)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("gate: ensemble member %d: %w", i, err), closeAll(loaded))
		}
		loaded = append(loaded, det)
	}

	if len(loaded) == 0 {
		return &EnsembleDetector{threshold: DefaultThreshold}, nil
	}

	return &EnsembleDetector{
		members:   loaded,
		threshold: applyThresholdOpts(opts),
		Available: true,
	}, nil
}

// NumMembers reports how many member detectors were loaded.
func (e *EnsembleDetector) NumMembers() int { return len(e.members) }

// DetectJPEG classifies one JPEG using all member detectors and averages their
// outputs. When Available is false it returns EnsembleResult{Available: false}
// and nil error. If all members error, the first error is returned; if a subset
// error, those are skipped and the rest are averaged.
func (e *EnsembleDetector) DetectJPEG(data []byte) (EnsembleResult, error) {
	if !e.Available {
		return EnsembleResult{Available: false}, nil
	}

	// Decode + extract the coefficient grid ONCE; every member classifies the
	// same coefficients, so a per-member re-decode would be pure waste.
	coeffs, err := coeffsFromJPEG(data)
	if err != nil {
		return EnsembleResult{}, err
	}

	// Run the members concurrently. Each member owns an independent engine and
	// is touched by exactly one goroutine here, so this does not violate the
	// per-Detector single-goroutine constraint.
	type memberOut struct {
		err     error
		p, beta float32
	}
	outs := make([]memberOut, len(e.members))
	var wg sync.WaitGroup
	for i, m := range e.members {
		wg.Add(1)
		go func(i int, m *Detector) {
			defer wg.Done()
			r, rerr := m.DetectCoeffs(coeffs)
			if rerr != nil {
				outs[i].err = rerr
				return
			}
			outs[i] = memberOut{p: r.PStego, beta: r.BetaEst}
		}(i, m)
	}
	wg.Wait()

	var (
		sumP     float32
		sumBeta  float32
		count    int
		firstErr error
	)
	for _, o := range outs {
		if o.err != nil {
			if firstErr == nil {
				firstErr = o.err
			}
			continue
		}
		sumP += o.p
		sumBeta += o.beta
		count++
	}

	if count == 0 {
		return EnsembleResult{}, firstErr
	}

	avgP := sumP / float32(count)
	avgBeta := sumBeta / float32(count)
	return EnsembleResult{
		PStego:      avgP,
		BetaEst:     avgBeta,
		IsStego:     avgP >= e.threshold,
		Threshold:   e.threshold,
		MemberCount: count,
		Available:   true,
	}, nil
}

// Close releases all member detectors in order. Errors from each member are
// joined and returned; a nil return means all closed cleanly.
func (e *EnsembleDetector) Close() error { return closeAll(e.members) }

// closeAll closes every detector and returns the joined error (nil if all
// closed cleanly). Used both for normal teardown and fail-fast cleanup of a
// partially-loaded ensemble.
func closeAll(ds []*Detector) error {
	errs := make([]error, 0, len(ds))
	for _, m := range ds {
		if err := m.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// applyThresholdOpts extracts the final threshold from an Option slice by
// replaying the opts against a temporary Detector (seeded with DefaultThreshold),
// honouring WithThreshold when passed to ensemble constructors.
func applyThresholdOpts(opts []Option) float32 {
	tmp := &Detector{threshold: DefaultThreshold}
	for _, opt := range opts {
		opt(tmp)
	}
	return tmp.threshold
}

// resolveEnsemblePaths returns the ordered list of member .onnx paths from dir.
// It first tries manifest.json for explicit ordering; if absent it falls back
// to member_0.onnx … member_4.onnx glob.
func resolveEnsemblePaths(dir string) []string {
	manifestPath := filepath.Join(dir, "manifest.json")
	if data, err := os.ReadFile(manifestPath); err == nil { //nolint:gosec // operator-supplied model dir
		var entries []manifestEntry
		if jsonErr := json.Unmarshal(data, &entries); jsonErr == nil && len(entries) > 0 {
			paths := make([]string, 0, len(entries))
			for i := range entries {
				p := filepath.Join(dir, fmt.Sprintf("member_%d.onnx", i))
				if fi, statErr := os.Stat(p); statErr == nil && fi.Mode().IsRegular() {
					paths = append(paths, p)
				}
			}
			if len(paths) > 0 {
				return paths
			}
		}
	}

	// Fall back to glob: member_0.onnx through member_4.onnx.
	paths := make([]string, 0, 5)
	for i := range 5 {
		p := filepath.Join(dir, fmt.Sprintf("member_%d.onnx", i))
		if fi, statErr := os.Stat(p); statErr == nil && fi.Mode().IsRegular() {
			paths = append(paths, p)
		}
	}
	return paths
}
