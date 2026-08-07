//go:build paritycheck

// Throwaway harness for the v6 (m_enc5) Go==torch parity check. Build-tagged so
// it never compiles into normal test runs. Run:
//
//	PARITY_IMAGES=a.jpg,b.jpg PARITY_MODELS=/tmp/f5in/m_enc5_a.onnx \
//	PARITY_OUT=/tmp/parity go test ./gate/ -tags paritycheck -run TestEncParity -v
//
// It extracts each image's coeff grid in Go (the exact buffer DetectCoeffs sees),
// dumps it as int16-LE (for ensemble_detect.py to score with the matching .pt),
// and prints the Go p_stego per (image, model).
package gate

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncParity(t *testing.T) {
	imgs := strings.Split(os.Getenv("PARITY_IMAGES"), ",")
	models := strings.Split(os.Getenv("PARITY_MODELS"), ",")
	outDir := os.Getenv("PARITY_OUT")
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dets := make([]*Detector, len(models))
	for i, m := range models {
		d, err := NewDetector(m)
		if err != nil {
			t.Fatalf("load %s: %v", m, err)
		}
		dets[i] = d
		defer func(d *Detector) { _ = d.Close() }(d)
	}
	for _, img := range imgs {
		img = strings.TrimSpace(img)
		if img == "" {
			continue
		}
		data, err := os.ReadFile(img)
		if err != nil {
			t.Fatalf("read %s: %v", img, err)
		}
		coeffs, err := coeffsFromJPEG(data)
		if err != nil {
			t.Logf("SKIP %s: %v", img, err)
			continue
		}
		if outDir != "" {
			buf := make([]byte, len(coeffs)*2)
			for i, c := range coeffs {
				binary.LittleEndian.PutUint16(buf[i*2:], uint16(c))
			}
			base := strings.TrimSuffix(filepath.Base(img), filepath.Ext(img))
			if err := os.WriteFile(filepath.Join(outDir, base+".bin"), buf, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		for i, m := range models {
			res, err := dets[i].DetectCoeffs(coeffs)
			if err != nil {
				t.Fatalf("detect %s on %s: %v", m, img, err)
			}
			// GOPARITY <image-base> <model-base> <ncoeffs> <p_stego>
			fmt.Printf("GOPARITY %s %s %d %.6f\n",
				strings.TrimSuffix(filepath.Base(img), filepath.Ext(img)),
				filepath.Base(m), len(coeffs), res.PStego)
		}
	}
}
