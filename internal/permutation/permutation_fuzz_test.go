// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package permutation

import (
	"testing"

	"github.com/0verkilll/f5core"
)

// FuzzApplyDeZigZag is the drift guard: for every non-negative index the
// branch-free masked transform must equal the legacy modulo transform, and the
// result must stay within the same 8x8 block. If a future refactor changes one
// form without the other, this fails.
func FuzzApplyDeZigZag(f *testing.F) {
	for _, seed := range []int{0, 1, 63, 64, 65, 127, 4095} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, idx int) {
		// Permutation indices are always non-negative; constrain the domain.
		if idx < 0 {
			idx = -(idx % (64 * 4096))
			if idx < 0 { // idx == math.MinInt edge
				idx = 0
			}
		}
		got := ApplyDeZigZag(idx)

		blockBase := idx - idx%64
		want := blockBase + f5core.DeZigZag[idx%64]
		if got != want {
			t.Fatalf("ApplyDeZigZag(%d) = %d, legacy modulo = %d", idx, got, want)
		}
		if got/64 != idx/64 {
			t.Fatalf("ApplyDeZigZag(%d) = %d left block %d", idx, got, idx/64)
		}
	})
}

// FuzzGeneratePermutation asserts that for any modest size the result is a true
// permutation of [0, size) and the call never panics.
func FuzzGeneratePermutation(f *testing.F) {
	f.Add("seed", 0)
	f.Add("password", 128)
	f.Fuzz(func(t *testing.T, password string, size int) {
		// Bound the size so fuzzing stays fast and within the permutator limit.
		if size < 0 {
			size = -size
		}
		size %= 4096

		src := InitializePRNG(password)
		perm, err := GeneratePermutation(src, size)
		if err != nil {
			t.Fatalf("unexpected error for size %d: %v", size, err)
		}
		if len(perm) != size {
			t.Fatalf("size %d: got length %d", size, len(perm))
		}
		seen := make([]bool, size)
		for _, v := range perm {
			if v < 0 || v >= size || seen[v] {
				t.Fatalf("size %d: invalid permutation value %d", size, v)
			}
			seen[v] = true
		}
	})
}
