// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package estimator implements the core estimation algorithms for F5 steganalysis.
//
// This package provides three estimators used in the Fridrich et al. statistical attack:
//
//   - Beta estimation: Calculates the modification rate (beta) of DCT coefficients
//     using the least-squares formula from the Fridrich paper (Equation 3). Beta
//     represents the fraction of coefficients modified by F5 steganography.
//
//   - Histogram estimation: Implements the crop-and-recompress pipeline to estimate
//     what the original cover-image DCT histograms would look like. The pipeline
//     decodes, crops edges, applies blur, and recompresses with the same quality.
//
//   - Message length estimation: Calculates the estimated hidden message size from
//     the modification rate, matrix embedding efficiency, and shrinkage probability.
//
// The estimator package is self-contained and does NOT import the root steganalysis
// package or the codec package. Instead, it defines its own local types (DCTHistogram,
// DCTCoefficient, BetaEstimationResult, etc.) and local interfaces for codec
// dependencies (JPEGCodec, ImageProcessor, CoefficientExtractor). Concrete codec
// implementations are injected at construction time from the root facade.
//
// The root steganalysis package provides wrapper types that convert between root
// types and estimator-local types, similar to the pattern used for the codec package.
//
// Reference: J. Fridrich, M. Goljan, D. Hogea, "Steganalysis of JPEG Images:
// Breaking the F5 Algorithm," Information Hiding 2002, LNCS 2578, pp. 310-323,
// Springer-Verlag, 2002.
package estimator
