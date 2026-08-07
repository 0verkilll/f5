// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Command roundtrip-example embeds a message and extracts it back, exercising
// the embed and extract packages together.
//
// The extract package follows dependency injection: the caller supplies a
// Hasher (SHA-1) and a Permutator (Fisher-Yates) plus the PRNG factory, so the
// extraction PRNG path mirrors embedding exactly. The two small adapters below
// bridge the upstream sha1 and fisheryates primitives to the extract interfaces.
package main

import (
	"bytes"
	"fmt"
	"os"

	"github.com/0verkilll/f5prng"
	"github.com/0verkilll/fisheryates"
	"github.com/0verkilll/sha1"

	"github.com/0verkilll/f5/embed"
	"github.com/0verkilll/f5/extract"
)

// sha1Hasher adapts the upstream sha1 package to extract.Hasher. It never
// panics: sha1.Sum only errors for inputs larger than 2^61 bytes, which the F5
// header/permutation seeding never approaches.
type sha1Hasher struct{ h sha1.Hasher }

func (s sha1Hasher) Sum(data []byte) []byte {
	sum, err := s.h.Sum(data)
	if err != nil {
		return make([]byte, 20) // unreachable in practice; return a zero digest
	}
	return sum
}

// fyPermutator adapts fisheryates to extract.Permutator by forwarding the
// RandomSource unchanged so any optional capability interfaces are preserved.
type fyPermutator struct{ inner fisheryates.Permutator }

func (p fyPermutator) Generate(size int, random f5prng.RandomSource) ([]int, error) {
	return p.inner.Generate(size, random)
}

func (p fyPermutator) GenerateInto(buf []int, size int, random f5prng.RandomSource) ([]int, error) {
	return p.inner.GenerateInto(buf, size, random)
}

func main() {
	const password = "correct horse battery staple"
	secret := []byte("hidden message")

	coefficients := make([]int16, 8192)
	for i := range coefficients {
		switch {
		case i%64 == 0:
			coefficients[i] = 100
		case i%2 == 0:
			coefficients[i] = 5
		default:
			coefficients[i] = -3
		}
	}

	if _, err := embed.Embed(coefficients, password, secret); err != nil {
		fmt.Fprintln(os.Stderr, "embed failed:", err)
		os.Exit(1)
	}

	extractor := extract.NewExtractor(
		sha1Hasher{h: sha1.NewSHA1(sha1.NewBigEndian())},
		fyPermutator{inner: fisheryates.NewFisherYates()},
		extract.WithPRNGFactory(f5prng.NewDefaultFactory()),
	)

	recovered, err := extractor.ExtractBytes(coefficients, password)
	if err != nil {
		fmt.Fprintln(os.Stderr, "extract failed:", err)
		os.Exit(1)
	}

	fmt.Printf("recovered: %q\n", recovered)
	if !bytes.Equal(recovered, secret) {
		fmt.Fprintln(os.Stderr, "MISMATCH: recovered message does not match")
		os.Exit(1)
	}
	fmt.Println("round-trip OK")
}
