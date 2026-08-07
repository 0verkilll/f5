// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package encode

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// jarPath is where the bundled reference f5.jar lives (encode/ -> ../docs).
// The jar itself is a third-party build (bundling James R. Weeks'
// JpegEncoder plus an unlicensed net.f5 reference implementation);
// byte-identical interoperability with it was verified during development
// and is exercised here whenever the jar is present at this path — the test
// below skips cleanly otherwise.
const jarPath = "../docs/f5.jar"

// makeTestImage builds a deterministic RGBA image with one of a few synthetic
// patterns, so the same pixels can be regenerated for both pipelines.
func makeTestImage(w, h, pattern int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b uint8
			switch pattern {
			case 0:
				r, g, b = uint8((x*7)%256), uint8((y*5)%256), uint8((x+y)%256)
			case 1:
				r, g, b = uint8((x^y)%256), uint8((x*3+y)%256), uint8((x+y*2)%256)
			default:
				r, g, b = uint8((x*x+y)%256), uint8((y*y+x)%256), uint8((x*y)%256)
			}
			o := img.PixOffset(x, y)
			img.Pix[o+0], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = r, g, b, 255
		}
	}
	return img
}

// runF5Jar invokes the reference encoder on a BMP and returns its stego JPEG.
// The jar refuses to overwrite an existing output file, so the destination is
// removed first.
func runF5Jar(t *testing.T, dir, bmpPath string, message []byte, password string, quality int) []byte {
	t.Helper()

	msgPath := filepath.Join(dir, "msg.bin")
	if err := os.WriteFile(msgPath, message, 0o600); err != nil {
		t.Fatalf("write message: %v", err)
	}
	outPath := filepath.Join(dir, "jar_out.jpg")
	// The jar refuses to overwrite; remove a stale output if present. A missing
	// file is fine, so the error is deliberately ignored.
	if err := os.Remove(outPath); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove stale output: %v", err)
	}

	cmd := exec.Command("java",
		"--add-exports", "java.base/sun.security.provider=ALL-UNNAMED",
		"-cp", jarPath, "net.f5.Embed",
		"-e", msgPath, "-p", password, "-q", itoa(quality),
		bmpPath, outPath,
	)
	cmd.Stdin = bytes.NewReader(nil)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("f5.jar failed: %v\n%s", err, log)
	}
	data, err := os.ReadFile(outPath) // #nosec G304 -- path is test-controlled
	if err != nil {
		t.Fatalf("read jar output: %v", err)
	}
	return data
}

// itoa avoids strconv import churn for a single small positive int.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [4]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// TestEmbedJPEGIdentical_MatchesF5Jar verifies byte-for-byte parity with the
// reference f5.jar across several passwords, message sizes, qualities, and
// image dimensions (including non-multiple-of-16 sizes). It regenerates the
// reference at test time and skips when java or the jar is unavailable.
func TestEmbedJPEGIdentical_MatchesF5Jar(t *testing.T) {
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("java not available; skipping f5.jar parity test")
	}
	if _, err := os.Stat(jarPath); err != nil {
		t.Skipf("reference jar %s not available; skipping", jarPath)
	}

	cases := []struct {
		name     string
		password string
		message  []byte
		w, h     int
		quality  int
		pattern  int
	}{
		{"p23_q80_34byte_400x400", "23", []byte("The quick brown fox jumped over it"), 400, 400, 80, 0},
		{"space_pw_q70_2byte_200x200", "a b c", []byte("hi"), 200, 200, 70, 1},
		{"q90_200byte_400x400", "longpass", bytes.Repeat([]byte("X"), 200), 400, 400, 90, 2},
		{"nonmult16_q80_49byte", "pw with spaces ", []byte("0123456789012345678901234567890123456789012345678"), 400, 408, 80, 1},
		{"odd_width_q75", "pw2", []byte("abcdefghij"), 408, 200, 75, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img := makeTestImage(tc.w, tc.h, tc.pattern)

			dir := t.TempDir()
			bmpPath := filepath.Join(dir, "in.bmp")
			var bmpBuf bytes.Buffer
			if err := WriteBMP24(&bmpBuf, img); err != nil {
				t.Fatalf("WriteBMP24: %v", err)
			}
			if err := os.WriteFile(bmpPath, bmpBuf.Bytes(), 0o600); err != nil {
				t.Fatalf("write bmp: %v", err)
			}

			want := runF5Jar(t, dir, bmpPath, tc.message, tc.password, tc.quality)

			got, err := EmbedJPEGIdentical(img, tc.quality, tc.password, tc.message)
			if err != nil {
				t.Fatalf("EmbedJPEGIdentical: %v", err)
			}

			wantSum := sha256.Sum256(want)
			gotSum := sha256.Sum256(got)
			if wantSum != gotSum {
				t.Errorf("stego JPEG mismatch:\n  jar sha256=%s (%d bytes)\n  go  sha256=%s (%d bytes)\n  first diff at byte %d",
					hex.EncodeToString(wantSum[:]), len(want),
					hex.EncodeToString(gotSum[:]), len(got),
					firstDiffByte(want, got))
			}
		})
	}
}

// firstDiffByte returns the index of the first differing byte, or -1 if equal.
func firstDiffByte(a, b []byte) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return n
	}
	return -1
}

// TestWriteBMP24_AcceptedByF5Jar confirms the BMP writer produces a file the
// reference reader accepts (non-empty stego output, no "not a true colour
// file" bailout).
func TestWriteBMP24_AcceptedByF5Jar(t *testing.T) {
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("java not available; skipping f5.jar BMP acceptance test")
	}
	if _, err := os.Stat(jarPath); err != nil {
		t.Skipf("reference jar %s not available; skipping", jarPath)
	}

	img := makeTestImage(64, 48, 0)
	dir := t.TempDir()
	bmpPath := filepath.Join(dir, "in.bmp")
	var buf bytes.Buffer
	if err := WriteBMP24(&buf, img); err != nil {
		t.Fatalf("WriteBMP24: %v", err)
	}
	if err := os.WriteFile(bmpPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write bmp: %v", err)
	}
	out := runF5Jar(t, dir, bmpPath, []byte("ok"), "pw", 80)
	if len(out) == 0 {
		t.Fatal("f5.jar produced empty output; BMP likely rejected")
	}
}
