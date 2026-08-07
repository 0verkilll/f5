// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package permutation

import (
	"testing"

	"github.com/0verkilll/f5core"
)

func TestInitializePRNGDeterministic(t *testing.T) {
	a := InitializePRNG("correct horse battery staple")
	b := InitializePRNG("correct horse battery staple")

	const n = 256
	pa, err := GeneratePermutation(a, n)
	if err != nil {
		t.Fatalf("GeneratePermutation(a): %v", err)
	}
	pb, err := GeneratePermutation(b, n)
	if err != nil {
		t.Fatalf("GeneratePermutation(b): %v", err)
	}

	for i := range pa {
		if pa[i] != pb[i] {
			t.Fatalf("same password produced different permutation at %d: %d != %d", i, pa[i], pb[i])
		}
	}
}

func TestInitializePRNGDistinctPasswords(t *testing.T) {
	a := InitializePRNG("password-a")
	b := InitializePRNG("password-b")

	const n = 256
	pa, err := GeneratePermutation(a, n)
	if err != nil {
		t.Fatalf("GeneratePermutation(a): %v", err)
	}
	pb, err := GeneratePermutation(b, n)
	if err != nil {
		t.Fatalf("GeneratePermutation(b): %v", err)
	}

	identical := true
	for i := range pa {
		if pa[i] != pb[i] {
			identical = false
			break
		}
	}
	if identical {
		t.Fatal("different passwords produced identical permutations")
	}
}

func TestGeneratePermutationIsPermutation(t *testing.T) {
	for _, n := range []int{0, 1, 2, 64, 100, 1000} {
		src := InitializePRNG("seed")
		perm, err := GeneratePermutation(src, n)
		if err != nil {
			t.Fatalf("n=%d: unexpected error: %v", n, err)
		}
		if len(perm) != n {
			t.Fatalf("n=%d: got length %d", n, len(perm))
		}
		seen := make([]bool, n)
		for _, v := range perm {
			if v < 0 || v >= n {
				t.Fatalf("n=%d: index %d out of range", n, v)
			}
			if seen[v] {
				t.Fatalf("n=%d: index %d appears twice", n, v)
			}
			seen[v] = true
		}
	}
}

func TestGeneratePermutationNegativeSize(t *testing.T) {
	src := InitializePRNG("seed")
	if _, err := GeneratePermutation(src, -1); err == nil {
		t.Fatal("expected error for negative size, got nil")
	}
}

// legacyDeZigZagModulo is the original modulo-based formula used by the extract
// package before consolidation. It must agree with ApplyDeZigZag for every
// non-negative index.
func legacyDeZigZagModulo(shuffledIndex int) int {
	blockBase := shuffledIndex - shuffledIndex%64
	return blockBase + f5core.DeZigZag[shuffledIndex%64]
}

func TestApplyDeZigZagMatchesLegacy(t *testing.T) {
	for i := 0; i < 64*16; i++ {
		if got, want := ApplyDeZigZag(i), legacyDeZigZagModulo(i); got != want {
			t.Fatalf("ApplyDeZigZag(%d) = %d, legacy = %d", i, got, want)
		}
	}
}

func TestApplyDeZigZagBlockBasePreserved(t *testing.T) {
	for _, block := range []int{0, 1, 5, 42} {
		for pos := 0; pos < 64; pos++ {
			idx := block*64 + pos
			got := ApplyDeZigZag(idx)
			if got/64 != block {
				t.Fatalf("ApplyDeZigZag(%d) = %d crossed block boundary (block %d)", idx, got, block)
			}
		}
	}
}
