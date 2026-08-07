// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

// WithBackend installs a custom HistogramEstimator implementation as the
// crop-and-recompress backend. This is the integration point for alternate
// backends — for example a GPU/nvJPEG implementation that batches many
// images per call, or a fixture-playback backend used in tests.
//
// The supplied backend MUST be safe for concurrent use: Analyze and Stream
// may invoke it from many goroutines.
//
// When this option is not supplied OR is called with a nil backend, the
// default CPU implementation built on the in-tree
// codec/estimator/imageprocessor stack is used. The nil-passthrough lets
// callers wire up a GPU backend conditionally without an extra branch:
//
//	gpuBackend, _ := gpu.New() // nil on stub builds or no-device hosts
//	result, err := steganalysis.Analyze(jpeg, steganalysis.WithBackend(gpuBackend))
func WithBackend(b HistogramEstimator) Option {
	return func(cfg *analyzerConfig) {
		if cfg == nil {
			return
		}
		if b == nil {
			// Explicit nil: leave the default CPU backend in place.
			return
		}
		cfg.backend = b
	}
}
