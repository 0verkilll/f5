// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package logx provides a tiny, thread-safe holder for an injected
// [logger.Logger]. It exists so each capability can expose a SetLogger/GetLogger
// pair that defaults to a no-op without re-implementing the atomic swap logic.
//
// The logger is optional: until one is injected, [Slot.Get] returns
// [logger.NopLogger], which discards everything. A minimal build that never
// constructs a logger therefore pays nothing beyond the no-op calls.
package logx

import (
	"sync/atomic"

	"github.com/0verkilll/logger"
)

// box wraps logger.Logger so atomic.Value always sees one concrete type,
// regardless of which implementation is stored. This is the standard idiom for
// atomically swapping an interface value.
type box struct{ l logger.Logger }

// Slot is a lock-free holder for an optional logger. The zero value is ready to
// use and reports a no-op logger until [Slot.Set] is called. A Slot must not be
// copied after first use.
type Slot struct {
	v atomic.Value // holds box
}

// Set installs l as the active logger. Passing nil resets the slot to the no-op
// logger. Set is safe for concurrent use.
func (s *Slot) Set(l logger.Logger) {
	if l == nil {
		s.v.Store(box{l: logger.NopLogger{}})
		return
	}
	s.v.Store(box{l: l})
}

// Get returns the active logger, or [logger.NopLogger] if none has been set. Get
// never returns nil and is safe for concurrent use.
func (s *Slot) Get() logger.Logger {
	if v := s.v.Load(); v != nil {
		if b, ok := v.(box); ok && b.l != nil {
			return b.l
		}
	}
	return logger.NopLogger{}
}
