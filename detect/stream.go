// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"context"
	"runtime"
	"sync"
)

// StreamRequest is one image submitted to a Stream for analysis.
//
// ID is opaque to the analyzer — it is echoed back unchanged on the
// StreamResult so callers can correlate input/output without relying on
// channel ordering. Image is the JPEG byte slice; the analyzer does not
// retain a reference to it after the result is sent.
type StreamRequest struct {
	ID    string
	Image []byte
}

// StreamResult is the outcome of analyzing one StreamRequest.
//
// ID matches the originating StreamRequest.ID. Exactly one of Result or Err
// is non-nil.
type StreamResult struct {
	Err    error
	Result *AnalysisResult
	ID     string
}

// Stream is a parallel streaming analyzer. Callers send StreamRequests on In
// and receive StreamResults on Out. The two channels run independently:
// results may arrive in a different order than requests were sent, so
// always match by StreamRequest.ID / StreamResult.ID.
//
// Lifecycle:
//   - Close In to signal "no more requests". Workers drain remaining items,
//     then Out is closed automatically.
//   - Cancel the context passed to NewStream to abort. In-flight requests
//     finish (they're not interruptible), the input channel is drained
//     without processing the rest, and Out closes.
//
// Stream is safe for many producers writing to In and many consumers reading
// from Out concurrently.
type Stream struct {
	In  chan<- StreamRequest
	Out <-chan StreamResult
}

// NewStream creates a Stream backed by `workers` parallel goroutines, each
// calling Analyze on incoming requests. The supplied opts are passed to
// every Analyze call (they configure per-image behavior such as the
// backend, threshold, k inference, etc.).
//
// If workers <= 0, runtime.NumCPU() workers are spawned. The internal
// channel buffer is workers*2 in each direction — small enough to give
// callers natural backpressure when downstream consumption stalls.
//
// The returned Stream's In channel is owned by the caller: close it when
// done sending. The Out channel is owned by the Stream and will be closed
// after the worker pool has drained.
func NewStream(ctx context.Context, workers int, opts ...Option) *Stream {
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	bufSize := workers * 2

	in := make(chan StreamRequest, bufSize)
	out := make(chan StreamResult, bufSize)

	// Build the analyzer once and reuse across workers. The configured
	// backend MUST be safe for concurrent use (documented on WithBackend).
	cfg := newDefaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	a := newAnalyzer(cfg)

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go streamWorker(ctx, a, in, out, &wg)
	}

	go func() {
		wg.Wait()
		close(out)
	}()

	return &Stream{In: in, Out: out}
}

// streamWorker pulls requests from in until in is closed or ctx is
// canceled, runs analysis, and pushes the result to out. When ctx is
// canceled it stops processing immediately; the residual items in `in`
// remain there for the caller to discard or for another worker (none, in
// the cancellation case) to pick up.
func streamWorker(
	ctx context.Context,
	a *analyzer,
	in <-chan StreamRequest,
	out chan<- StreamResult,
	wg *sync.WaitGroup,
) {
	defer wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case req, ok := <-in:
			if !ok {
				return
			}
			res, err := a.analyze(req.Image)
			select {
			case <-ctx.Done():
				return
			case out <- StreamResult{ID: req.ID, Result: res, Err: err}:
			}
		}
	}
}
