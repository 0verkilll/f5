// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"errors"
	"fmt"

	"github.com/0verkilll/jpeg"
)

// ErrEmptyInput is returned by decodeCoeffs when called with no bytes; an empty
// slice is never a valid JPEG and is rejected before the decoder is invoked.
var ErrEmptyInput = errors.New("gate: empty JPEG input")

// decodeCoeffs parses data as a JPEG and returns its raw luminance DCT
// coefficients — planar Y-channel DCT coefficients in raster 8x8-block order,
// exactly as the training pipeline extracts them. It wraps the trusted
// github.com/0verkilll/jpeg decoder (the SAME extraction path used at
// train time) so the model sees an identical coefficient distribution. An empty
// input is rejected with ErrEmptyInput; a malformed or truncated JPEG surfaces
// the decoder's error wrapped with %w. It never panics and returns a typed
// error on every failure path, even for hostile input.
func decodeCoeffs(data []byte) ([]int, error) {
	if len(data) == 0 {
		return nil, ErrEmptyInput
	}
	raw, err := jpeg.NewStandardDecoder().ExtractCoefficients(data)
	if err != nil {
		return nil, fmt.Errorf("gate: decode JPEG: %w", err)
	}
	return raw, nil
}
