// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Package f5 is the umbrella module for the F5 JPEG steganography toolkit.
//
// The module is intentionally split into independent, narrowly-scoped packages
// so that a build only ever compiles the capability it imports. There is no
// umbrella facade here on purpose: importing this root package pulls in nothing
// but documentation, and importing one capability (for example [embed]) never
// compiles another (for example [detect] or [encode]).
//
// # Packages
//
//	embed    F5 message embedding into JPEG DCT coefficients (Westfeld 2001).
//	         The lightest package: it operates on []int16 coefficients and never
//	         pulls in a JPEG codec.
//	extract  F5 message extraction from JPEG DCT coefficients.
//	encode   Byte-identical re-implementation of the James R. Weeks JPEG encoder
//	         used by the original f5.jar, suitable for producing carriers.
//	detect   Statistical detection of F5 steganography using the Fridrich,
//	         Goljan and Hogea (2002) attack. Pure statistics, no machine learning.
//
// # Design constraints
//
// Every package compiles to TinyGo/WebAssembly: no cgo, no unsafe, no panics in
// library code, and all errors are returned rather than swallowed. Optional
// integrations (structured logging and localized error messages) are injected
// through small interfaces and default to no-ops, so a minimal build links
// neither a logger nor the localization tables.
//
// See the package-level documentation of each capability for details and the
// reference papers in the module's docs directory.
package f5
