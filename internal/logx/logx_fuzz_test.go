// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package logx

import (
	"testing"

	"github.com/0verkilll/logger"
)

// FuzzSlot drives an arbitrary sequence of Set(nil)/Set(logger)/Get operations
// and asserts the invariant that Get never returns nil, whatever the order.
func FuzzSlot(f *testing.F) {
	f.Add([]byte{0, 1, 2})
	f.Add([]byte{255, 255})
	f.Fuzz(func(t *testing.T, ops []byte) {
		var s Slot
		for _, op := range ops {
			switch op % 3 {
			case 0:
				s.Set(nil)
			case 1:
				s.Set(logger.NopLogger{})
			default:
				if s.Get() == nil {
					t.Fatal("Get returned nil")
				}
			}
		}
		if s.Get() == nil {
			t.Fatal("final Get returned nil")
		}
	})
}
