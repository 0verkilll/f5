// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package calibration implements double compression detection and multi-quality-factor
// calibration for JPEG steganalysis.
//
// JPEG images that have been compressed multiple times exhibit characteristic
// histogram artifacts that affect beta estimation accuracy. This package detects
// double compression and adjusts the beta estimation by testing multiple quality
// factors to find the best fit.
//
// The calibration process (from Fridrich et al., Section 4):
//
//  1. For each test quality factor Q_i:
//     a. Estimate cover histogram with Q_i calibration
//     b. Calculate beta_i using least-squares
//     c. Calculate L2 distance between stego and expected histograms
//  2. Select the quality factor that minimizes L2 distance
//  3. Return the calibrated beta for that quality factor
//
// The calibration package is self-contained and does NOT import the root steganalysis
// package. Instead, it defines its own local types (DCTHistogram, BetaEstimationResult,
// CalibrationResult, etc.) and local interfaces for codec and estimator dependencies.
// Concrete implementations are injected at construction time from the root facade.
//
// The root steganalysis package provides wrapper types that convert between root
// types and calibration-local types, following the same pattern used for the codec
// and estimator packages.
//
// Reference: J. Fridrich, M. Goljan, D. Hogea, "Steganalysis of JPEG Images:
// Breaking the F5 Algorithm," Information Hiding 2002, LNCS 2578, pp. 310-323,
// Springer-Verlag, 2002. §4 specifies the double-compression calibration
// implemented here.
package calibration
