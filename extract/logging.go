// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package extract

import (
	"github.com/0verkilll/logger"

	"github.com/0verkilll/f5/internal/logx"
)

// pkgLogger holds the package-level logger. It defaults to a no-op logger until
// SetLogger is called, and is safe for concurrent use.
var pkgLogger logx.Slot

// SetLogger sets the logger for the extract package.
// Pass nil to disable logging and reset to the default NopLogger.
// The logger is shared across all goroutines and is thread-safe.
//
// By default, the package uses NopLogger which discards all log messages.
// Set a logger to enable debug output for extraction operations.
//
// Example:
//
//	// Enable logging with a custom logger
//	extract.SetLogger(myLogger)
//
//	// Disable logging
//	extract.SetLogger(nil)
func SetLogger(l logger.Logger) {
	pkgLogger.Set(l)
}

// GetLogger returns the package logger, or NopLogger if not set.
// This function is thread-safe and can be called from any goroutine.
func GetLogger() logger.Logger {
	return pkgLogger.Get()
}

// log returns the package logger for internal use.
// This is a convenience function for package-internal logging.
func log() logger.Logger {
	return pkgLogger.Get()
}
