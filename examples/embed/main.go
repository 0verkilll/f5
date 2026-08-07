// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Command embed-example shows the minimal F5 embedding flow.
//
// F5 operates on the quantized DCT coefficients of a JPEG, not on pixels. In a
// real program you obtain the coefficient slice from a JPEG decoder; here we
// synthesize a coefficient buffer so the example is self-contained and runnable
// with `go run ./examples/embed`.
package main

import (
	"fmt"
	"os"

	"github.com/0verkilll/f5/embed"
)

func main() {
	// Synthetic carrier coefficients. Index 0 of every 8x8 block (every 64th
	// entry) is a DC term and is skipped by F5; the rest are usable AC terms.
	coefficients := make([]int16, 4096)
	for i := range coefficients {
		switch {
		case i%64 == 0:
			coefficients[i] = 100 // DC term, skipped
		case i%2 == 0:
			coefficients[i] = 5
		default:
			coefficients[i] = -3
		}
	}

	result, err := embed.Embed(coefficients, "correct horse battery staple", []byte("hidden message"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "embed failed:", err)
		os.Exit(1)
	}

	fmt.Printf("embedded %d bytes with k=%d (%d usable coefficients, %d shrinkage events)\n",
		result.BytesEmbedded, result.KParameter, result.UsableCoefficients, result.ShrinkageCount)
}
