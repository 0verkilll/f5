// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runArgs(args ...string) (code int, out, errOut string) {
	var stdout, stderr bytes.Buffer
	code = runCLI(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestRunCLIHelpAndVersion(t *testing.T) {
	if code, out, _ := runArgs("help"); code != 0 || !strings.Contains(out, "Usage:") {
		t.Fatalf("help: code=%d out=%q", code, out)
	}
	if code, out, _ := runArgs("version"); code != 0 || !strings.Contains(out, "f5") {
		t.Fatalf("version: code=%d out=%q", code, out)
	}
	if code, out, _ := runArgs(); code != 0 || !strings.Contains(out, "Usage:") {
		t.Fatalf("no args: code=%d out=%q", code, out)
	}
}

func TestRunCLIUnknownCommand(t *testing.T) {
	code, _, stderr := runArgs("frobnicate")
	if code != 2 || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

func TestRunCLIEmbedExtractRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cover := filepath.Join(dir, "cover.jpg")
	stego := filepath.Join(dir, "stego.jpg")
	if err := os.WriteFile(cover, makeTestJPEG(t), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runArgs("embed", cover, "-p", "pw", "-m", "cli round trip", "-o", stego)
	if code != 0 {
		t.Fatalf("embed failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "embedded") {
		t.Fatalf("unexpected embed output: %q", out)
	}

	code, out, errOut = runArgs("extract", stego, "-p", "pw")
	if code != 0 {
		t.Fatalf("extract failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "cli round trip") {
		t.Fatalf("extract did not recover the message: %q", out)
	}
}

func TestRunCLIEmbedRequiresFlags(t *testing.T) {
	dir := t.TempDir()
	cover := filepath.Join(dir, "c.jpg")
	if err := os.WriteFile(cover, makeTestJPEG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	// Missing -o.
	if code, _, _ := runArgs("embed", cover, "-p", "pw", "-m", "x"); code == 0 {
		t.Fatal("expected non-zero exit when -o is missing")
	}
}

func TestRunCLIDetectJSON(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.jpg")
	if err := os.WriteFile(in, makeTestJPEG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runArgs("detect", in, "-json")
	if code != 0 {
		t.Fatalf("detect failed: code=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, `"verdict"`) {
		t.Fatalf("expected JSON output, got %q", out)
	}
}
