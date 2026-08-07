// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

// Command gentestdata regenerates the detect package's testdata JPEG fixtures
// from a deterministic synthetic cover image, using only this module's own
// encode/embed tooling (plus Go's standard image/jpeg for the plain-encoder
// fixture). It is a one-shot developer tool, not part of the public API.
package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"

	f5jpeg "github.com/0verkilll/jpeg"

	f5encode "github.com/0verkilll/f5/encode"
)

const (
	width   = 1198
	height  = 798
	pw      = "pixelknot-fixture-pw" //nolint:gosec // G101: fixture password for synthetic testdata, not a credential
	quality = 80
)

var message = repeatToLen(
	"PixelKnot vs f5.jar: identical F5 coefficient embedding; only the JFIF/COM headers differ. ",
	8190,
)

func repeatToLen(s string, n int) []byte {
	out := make([]byte, 0, n)
	for len(out) < n {
		out = append(out, s...)
	}
	return out[:n]
}

// syntheticCover builds a deterministic RGBA image: a smooth diagonal
// gradient blended with box-blurred pseudo-random noise. This intentionally
// avoids hard, block-aligned edges (checkerboards/stripes on 8/16px
// boundaries look like recompression artifacts to a JPEG-domain classifier
// and are not representative of natural photographic content); a smooth
// broadband gradient+noise mix is closer to a real photo's DCT-coefficient
// energy distribution while remaining fully deterministic and free of any
// third-party image content.
func syntheticCover(w, h int, seed int64) *image.RGBA {
	rng := rand.New(rand.NewSource(seed)) //nolint:gosec // deterministic test-fixture generation, not security-sensitive

	// Base per-channel white noise.
	noiseR := make([][]float64, h)
	noiseG := make([][]float64, h)
	noiseB := make([][]float64, h)
	for y := 0; y < h; y++ {
		noiseR[y] = make([]float64, w)
		noiseG[y] = make([]float64, w)
		noiseB[y] = make([]float64, w)
		for x := 0; x < w; x++ {
			noiseR[y][x] = rng.Float64() * 255
			noiseG[y][x] = rng.Float64() * 255
			noiseB[y][x] = rng.Float64() * 255
		}
	}

	// Separable box blur (radius 4) to give the noise a smooth, broadband
	// spectrum instead of a flat per-pixel-independent one.
	const radius = 2
	blur := func(src [][]float64) [][]float64 {
		tmp := make([][]float64, h)
		for y := range tmp {
			tmp[y] = make([]float64, w)
		}
		// horizontal pass
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				sum, n := 0.0, 0
				for dx := -radius; dx <= radius; dx++ {
					xx := x + dx
					if xx < 0 || xx >= w {
						continue
					}
					sum += src[y][xx]
					n++
				}
				tmp[y][x] = sum / float64(n)
			}
		}
		out := make([][]float64, h)
		for y := range out {
			out[y] = make([]float64, w)
		}
		// vertical pass
		for x := 0; x < w; x++ {
			for y := 0; y < h; y++ {
				sum, n := 0.0, 0
				for dy := -radius; dy <= radius; dy++ {
					yy := y + dy
					if yy < 0 || yy >= h {
						continue
					}
					sum += tmp[yy][x]
					n++
				}
				out[y][x] = sum / float64(n)
			}
		}
		return out
	}
	noiseR = blur(noiseR)
	noiseG = blur(noiseG)
	noiseB = blur(noiseB)

	const alpha = 0.6 // noise blend weight; rest is the smooth gradient base
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			baseR := 255 * float64(x) / float64(w)
			baseG := 255 * float64(y) / float64(h)
			baseB := 255 * float64(x+y) / float64(w+h)
			r := clamp8(baseR*(1-alpha) + noiseR[y][x]*alpha)
			g := clamp8(baseG*(1-alpha) + noiseG[y][x]*alpha)
			b := clamp8(baseB*(1-alpha) + noiseB[y][x]*alpha)
			img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return img
}

// cjpegEncode shells out to the system's cjpeg (libjpeg/IJG) to encode img
// at the given quality with 4:2:0 chroma subsampling, so the plain cover
// fixture has an ordinary consumer-photo marker layout (separate per-table
// DQT/DHT segments) rather than Go's stdlib encoder's single-combined-marker
// shape. This tool is a one-shot fixture generator, not library or runtime
// code, so the external-binary dependency only affects regeneration, never
// `go test` or any consumer of this module.
func cjpegEncode(img image.Image, quality int) ([]byte, error) {
	tmpPNG, createErr := os.CreateTemp("", "gentestdata-*.png")
	if createErr != nil {
		return nil, fmt.Errorf("create temp png: %w", createErr)
	}
	defer func() { _ = os.Remove(tmpPNG.Name()) }() //nolint:errcheck // best-effort temp-file cleanup
	if encErr := png.Encode(tmpPNG, img); encErr != nil {
		_ = tmpPNG.Close() //nolint:errcheck // already returning the encode error
		return nil, fmt.Errorf("png.Encode: %w", encErr)
	}
	if closeErr := tmpPNG.Close(); closeErr != nil {
		return nil, fmt.Errorf("close temp png: %w", closeErr)
	}

	tmpJPG, createErr := os.CreateTemp("", "gentestdata-*.jpg")
	if createErr != nil {
		return nil, fmt.Errorf("create temp jpg: %w", createErr)
	}
	tmpJPGPath := tmpJPG.Name()
	if closeErr := tmpJPG.Close(); closeErr != nil {
		return nil, fmt.Errorf("close temp jpg: %w", closeErr)
	}
	defer func() { _ = os.Remove(tmpJPGPath) }() //nolint:errcheck // best-effort temp-file cleanup

	// #nosec G204 -- fixed binary name, all arguments are this function's own
	// literals/params (quality int, temp-file paths this process just created).
	cmd := exec.Command("cjpeg",
		"-quality", fmt.Sprintf("%d", quality),
		"-sample", "2x2",
		"-outfile", tmpJPGPath,
		tmpPNG.Name(),
	)
	cmd.Stderr = os.Stderr
	if runErr := cmd.Run(); runErr != nil {
		return nil, fmt.Errorf("run cjpeg (is libjpeg-turbo's cjpeg installed?): %w", runErr)
	}

	return os.ReadFile(tmpJPGPath) //nolint:gosec // dev-tool reading its own just-written temp file
}

func clamp8(v float64) uint8 {
	switch {
	case v < 0:
		return 0
	case v > 255:
		return 255
	default:
		return uint8(v)
	}
}

func writeFile(path string, data []byte) {
	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // G306: committed testdata fixtures, need normal read perms
		fmt.Fprintf(os.Stderr, "write %s: %v\n", path, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (%d bytes)\n", path, len(data))
}

func main() {
	outDir := "detect/testdata"
	if len(os.Args) > 1 {
		outDir = os.Args[1]
	}

	cover := syntheticCover(width, height, 1)

	// cover.jpg: encoded with the system's ordinary IJG-lineage encoder
	// (cjpeg), not this module's own James/Weeks encoder and not Go's
	// standard image/jpeg. This matters structurally, not just cosmetically:
	// Go's stdlib jpeg writer always emits exactly one combined DQT marker
	// (both quant tables) and one combined DHT marker (all Huffman tables)
	// using the fixed Annex-K tables — which is precisely the marker shape
	// detect's weeks_dht/weeks_combined_dqt signatures fingerprint as
	// f5.jar-style output, regardless of image content or quality. A plain
	// consumer-grade photo (which is what cover.jpg represents) is encoded
	// by libjpeg-family tools that split DQT/DHT into separate per-table
	// segments, so shelling out to cjpeg here reproduces that same
	// structurally-ordinary marker layout instead of accidentally minting
	// an extra f5.jar fingerprint match.
	coverBuf, err := cjpegEncode(cover, 90)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cjpegEncode cover: %v\n", err)
		os.Exit(1)
	}
	writeFile(filepath.Join(outDir, "cover.jpg"), coverBuf)

	// Decode it back so every derived fixture starts from the exact same
	// pixel source the documented PIXELKNOT_FIXTURES.md recipe describes
	// ("Source image: cover.jpg").
	coverImg, err := jpeg.Decode(bytes.NewReader(coverBuf))
	if err != nil {
		fmt.Fprintf(os.Stderr, "jpeg.Decode cover: %v\n", err)
		os.Exit(1)
	}

	// f5jar-stego.jpg: byte-identical f5.jar-style F5 embed.
	f5jarStego, err := f5encode.EmbedJPEGIdentical(coverImg, quality, pw, message)
	if err != nil {
		fmt.Fprintf(os.Stderr, "EmbedJPEGIdentical: %v\n", err)
		os.Exit(1)
	}
	writeFile(filepath.Join(outDir, "f5jar-stego.jpg"), f5jarStego)

	// pixelknot-stego.jpg: same embed, PixelKnot headers (APP0+COM stripped).
	pkStego, err := f5encode.EmbedJPEGWithOptions(coverImg, quality, pw, message, f5encode.WithPixelKnotHeaders())
	if err != nil {
		fmt.Fprintf(os.Stderr, "EmbedJPEGWithOptions(pixelknot stego): %v\n", err)
		os.Exit(1)
	}
	writeFile(filepath.Join(outDir, "pixelknot-stego.jpg"), pkStego)

	// pixelknot-cover.jpg: no payload, PixelKnot headers.
	var pkCoverBuf bytes.Buffer
	pkCoverEnc, err := f5encode.NewWeeksEncoderWithOptions(&pkCoverBuf, quality, f5encode.WithPixelKnotHeaders())
	if err != nil {
		fmt.Fprintf(os.Stderr, "NewWeeksEncoderWithOptions(pixelknot cover): %v\n", err)
		os.Exit(1)
	}
	if encErr := pkCoverEnc.Encode(coverImg); encErr != nil {
		fmt.Fprintf(os.Stderr, "encode pixelknot cover: %v\n", encErr)
		os.Exit(1)
	}
	writeFile(filepath.Join(outDir, "pixelknot-cover.jpg"), pkCoverBuf.Bytes())

	// sub422.jpg / sub444.jpg: James-compatible default headers, no embed,
	// alternate chroma subsampling.
	for _, m := range []struct {
		name string
		mode f5jpeg.ChromaSubsamplingMode
	}{{"sub422.jpg", f5jpeg.ChromaSubsampling422}, {"sub444.jpg", f5jpeg.ChromaSubsampling444}} {
		var buf bytes.Buffer
		enc, encErr := f5encode.NewWeeksEncoderWithOptions(&buf, quality, f5encode.WithStandardMode(), f5encode.WithSubsampling(m.mode))
		if encErr != nil {
			fmt.Fprintf(os.Stderr, "NewWeeksEncoderWithOptions(%s): %v\n", m.name, encErr)
			os.Exit(1)
		}
		if encErr := enc.Encode(coverImg); encErr != nil {
			fmt.Fprintf(os.Stderr, "encode %s: %v\n", m.name, encErr)
			os.Exit(1)
		}
		writeFile(filepath.Join(outDir, m.name), buf.Bytes())
	}

	// boop-embedded.jpg: a distinct synthetic image (not the cover.jpg
	// pattern), F5-embedded via this module's own tooling. No test pins its
	// exact content — verdict_contract_test.go only checks generic verdict
	// invariants — so any valid F5 carrier works here.
	boopImg := syntheticCover(1024, 1024, 2)
	boopMsg := []byte("synthetic replacement fixture: no third-party image content")
	boopStego, err := f5encode.EmbedJPEGWithOptions(boopImg, 85, "boop-fixture-pw", boopMsg,
		f5encode.WithComment("0verkilll JPEG Encoder"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "EmbedJPEGWithOptions(boop): %v\n", err)
		os.Exit(1)
	}
	writeFile(filepath.Join(outDir, "boop-embedded.jpg"), boopStego)

	fmt.Println("done")
}
