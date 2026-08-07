#!/usr/bin/env bash
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
#
# verify.sh runs the full verification matrix for the f5 module: build, vet,
# test (race), lint, standard-wasm build, optional TinyGo build, and the
# package-segregation dependency assertions that enforce the architecture.
#
# Dependencies resolve from the published github.com/0verkilll/* primitive
# modules. When run inside the publish workspace, the root go.work links them
# from local source instead.
# Optional: golangci-lint, tinygo + wasm-opt (set WASMOPT if not on PATH).
set -euo pipefail

cd "$(dirname "$0")/.."
fail=0
step() { printf '\n=== %s ===\n' "$1"; }

step "go build ./..."
go build ./...

step "go vet ./..."
go vet ./...

step "go test ./... -race"
go test ./... -race

if command -v golangci-lint >/dev/null 2>&1; then
	step "golangci-lint run ./..."
	golangci-lint run ./...
else
	echo "golangci-lint not installed; skipping lint"
fi

step "standard wasm build (GOOS=js GOARCH=wasm) per package"
for p in embed extract encode detect i18nx; do
	if GOOS=js GOARCH=wasm go build "./$p/..."; then echo "  $p: wasm OK"; else echo "  $p: wasm FAIL"; fail=1; fi
done

step "TinyGo wasm build of every capability (via the examples)"
if command -v tinygo >/dev/null 2>&1; then
	for ex in embed roundtrip encode detect; do
		if tinygo build -target=wasm -o /dev/null "./examples/$ex"; then echo "  $ex: tinygo OK"; else echo "  $ex: tinygo FAIL"; fail=1; fi
	done
else
	echo "tinygo not installed; skipping TinyGo build"
fi

step "segregation: ./embed must NOT pull the JPEG codec, detect, encode, or the locale loader"
leak=$(go list -deps ./embed | grep -E 'jpeg|/f5/detect|/f5/encode|/f5/i18nx|charmbracelet' || true)
if [ -n "$leak" ]; then echo "  LEAK in embed deps:"; echo "$leak"; fail=1; else echo "  embed is clean"; fi

step "segregation: no library package imports the opt-in i18nx loader"
libleak=$(go list -deps ./embed ./extract ./encode ./detect | grep '/f5/i18nx' || true)
if [ -n "$libleak" ]; then echo "  LEAK: i18nx force-compiled into a library path"; fail=1; else echo "  i18nx is opt-in only"; fi

step "segregation: Bubble Tea is confined to cmd/ (no library package pulls it)"
teateak=$(go list -deps ./embed ./extract ./encode ./detect ./i18nx | grep charmbracelet || true)
if [ -n "$teateak" ]; then echo "  LEAK: charmbracelet pulled into a library path"; fail=1; else echo "  charmbracelet is cmd-only"; fi

if [ "$fail" -ne 0 ]; then echo; echo "VERIFY FAILED"; exit 1; fi
echo; echo "VERIFY OK"
