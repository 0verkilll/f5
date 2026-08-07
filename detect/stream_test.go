// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package detect

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// mockBackend is a HistogramEstimator stand-in that returns canned values
// (or a canned error). It also counts invocations and can sleep before
// returning so we can exercise concurrency and cancellation paths.
type mockBackend struct {
	err       error
	delay     time.Duration
	callCount atomic.Int32
}

//nolint:gocritic // test helper mirrors the production interface's flat tuple of independent values
func (m *mockBackend) EstimateCoverHistogram(_ []byte) (
	stegoHists []DCTHistogram,
	coverHists []DCTHistogram,
	quality int,
	coverTotalP int,
	coverTotalAbsH1 int,
	err error,
) {
	m.callCount.Add(1)
	if m.delay > 0 {
		time.Sleep(m.delay)
	}
	if m.err != nil {
		return nil, nil, 0, 0, 0, m.err
	}
	stego := makeMockHists(map[int]int{-2: 50, -1: 200, 0: 1000, 1: 200, 2: 50})
	cover := makeMockHists(map[int]int{-2: 60, -1: 220, 0: 980, 1: 220, 2: 60})
	return stego, cover, 80, 5000, 800, nil
}

func makeMockHists(base map[int]int) []DCTHistogram {
	hists := make([]DCTHistogram, 3)
	for i, fb := range []int{10, 17, 18} {
		counts := make(map[int]int, len(base))
		for k, v := range base {
			counts[k] = v
		}
		hists[i] = DCTHistogram{Counts: counts, Component: 0, FrequencyBand: fb}
	}
	return hists
}

// minimalValidJPEGBytes returns a byte buffer that passes validateInput
// (SOI + padding + EOI, at least MinImageSize). It is NOT a real JPEG —
// the mock backend short-circuits decoding so we never need real pixel data.
func minimalValidJPEGBytes() []byte {
	return []byte{0xFF, 0xD8, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xFF, 0xD9}
}

func TestWithBackend_SubstitutesPipeline(t *testing.T) {
	mb := &mockBackend{}
	res, err := Analyze(minimalValidJPEGBytes(), WithBackend(mb))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if res == nil {
		t.Fatal("nil result")
	}
	if mb.callCount.Load() != 1 {
		t.Errorf("backend called %d times, want 1", mb.callCount.Load())
	}
	if res.Quality != 80 {
		t.Errorf("Quality=%d, want 80 (mock value)", res.Quality)
	}
}

func TestWithBackend_PropagatesError(t *testing.T) {
	sentinel := errors.New("backend boom")
	_, err := Analyze(minimalValidJPEGBytes(), WithBackend(&mockBackend{err: sentinel}))
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("error chain missing sentinel: %v", err)
	}
}

func TestNewStream_ProcessesAllRequestsWithIDs(t *testing.T) {
	const n = 25
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s := NewStream(ctx, 4, WithBackend(&mockBackend{}))

	go func() {
		for i := 0; i < n; i++ {
			s.In <- StreamRequest{ID: fmt.Sprintf("img-%d", i), Image: minimalValidJPEGBytes()}
		}
		close(s.In)
	}()

	seen := make(map[string]bool, n)
	for r := range s.Out {
		if r.Err != nil {
			t.Errorf("id=%s: %v", r.ID, r.Err)
		}
		if seen[r.ID] {
			t.Errorf("duplicate result id=%s", r.ID)
		}
		seen[r.ID] = true
	}
	if len(seen) != n {
		t.Errorf("got %d results, want %d", len(seen), n)
	}
	for i := 0; i < n; i++ {
		if !seen[fmt.Sprintf("img-%d", i)] {
			t.Errorf("missing id=img-%d", i)
		}
	}
}

func TestNewStream_OutClosesAfterIn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s := NewStream(ctx, 2, WithBackend(&mockBackend{}))
	close(s.In)

	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-s.Out:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("Out did not close within 2s after In was closed")
		}
	}
}

func TestNewStream_CancellationStopsWorkers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	// Slow backend so workers are guaranteed to be mid-flight when we cancel.
	s := NewStream(ctx, 4, WithBackend(&mockBackend{delay: 50 * time.Millisecond}))

	go func() {
		for i := 0; i < 100; i++ {
			select {
			case s.In <- StreamRequest{ID: fmt.Sprintf("x-%d", i), Image: minimalValidJPEGBytes()}:
			case <-ctx.Done():
				return
			}
		}
	}()

	// Give a couple of workers time to pick up an item.
	time.Sleep(10 * time.Millisecond)
	cancel()

	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-s.Out:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("Out did not close within 2s after context cancellation")
		}
	}
}

func TestNewStream_DefaultWorkerCount(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mb := &mockBackend{}
	s := NewStream(ctx, 0, WithBackend(mb))

	s.In <- StreamRequest{ID: "only", Image: minimalValidJPEGBytes()}
	close(s.In)

	r, ok := <-s.Out
	if !ok {
		t.Fatal("Out closed before any result arrived")
	}
	if r.ID != "only" || r.Err != nil {
		t.Errorf("unexpected result: id=%q err=%v", r.ID, r.Err)
	}
}
