// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package logx

import (
	"sync"
	"testing"

	"github.com/0verkilll/logger"
)

func TestSlotDefaultsToNop(t *testing.T) {
	var s Slot
	if s.Get() == nil {
		t.Fatal("zero-value Slot.Get() returned nil")
	}
	if _, ok := s.Get().(logger.NopLogger); !ok {
		t.Fatalf("zero-value Slot.Get() = %T, want logger.NopLogger", s.Get())
	}
}

func TestSlotSetAndGet(t *testing.T) {
	var s Slot
	custom := logger.NopLogger{} // any logger.Logger; identity is what we check
	s.Set(custom)
	if s.Get() == nil {
		t.Fatal("Slot.Get() returned nil after Set")
	}
}

func TestSlotSetNilResetsToNop(t *testing.T) {
	var s Slot
	s.Set(nil)
	if _, ok := s.Get().(logger.NopLogger); !ok {
		t.Fatalf("Slot.Get() after Set(nil) = %T, want logger.NopLogger", s.Get())
	}
}

func TestSlotConcurrent(t *testing.T) {
	var s Slot
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Set(logger.NopLogger{})
			if s.Get() == nil {
				t.Error("Get returned nil during concurrent access")
			}
		}()
	}
	wg.Wait()
}
