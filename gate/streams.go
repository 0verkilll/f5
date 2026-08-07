// Copyright 2026 0verkilll
// SPDX-License-Identifier: MIT

package gate

import (
	"fmt"
	"math"

	"github.com/0verkilll/onnx/tensor"
)

// Stream-layout constants shared with the trainer. The model reshapes the
// 65,536-coefficient wire into a (64, 32, 32) plane where channel f is the
// in-block DCT frequency (0=DC) and the 32x32 grid is the block raster
// (blockIdx = row*32 + col): coeff[blockIdx*64 + f] -> plane[f][blockIdx].
const (
	f5Blocks = 1024 // 32 * 32
	f5Freq   = 64
	f5Side   = 32
	histKern = 4 // HistogramFeatures kernel (avg-pool 4x4, stride 1, pad 2)
	// coeffClip is COEFF_CLIP from model.py: coeffs_to_input clamps every
	// coefficient to ±5 BEFORE the layer-0 streams are built, so any stream
	// that reads the magnitude (logmag) must see the clamped value.
	coeffClip = 5
)

// buildF5StreamTensor encodes the int16 coefficient grid into the concatenated
// (1, C, 32, 32) float32 input the multi-stream f5in wire expects. Stream order
// matches the trainer's _build_input_streams: onehot, then is1, hist, sca,
// logmag for whichever bits d.streamMask sets. Every stream is a deterministic
// function of the rounded coefficients; coefficients arrive as integers, so the
// trainer's x.round() is the identity here.
func (d *Detector) buildF5StreamTensor(coeffs []int16) (*tensor.Tensor, error) {
	if len(coeffs) != f5Blocks*f5Freq {
		return nil, fmt.Errorf("%w: stream builder needs %d coeffs, got %d",
			ErrInvalidInput, f5Blocks*f5Freq, len(coeffs))
	}
	out := make([]float32, d.onehotChannels*f5Blocks)
	ch := d.emitStreams(out, coeffs, 0)
	if ch != d.onehotChannels {
		return nil, fmt.Errorf("%w: stream builder wrote %d channels, expected %d",
			ErrInvalidInput, ch, d.onehotChannels)
	}
	t, err := tensor.FromSlice(out, 1, d.onehotChannels, f5Side, f5Side)
	if err != nil {
		return nil, fmt.Errorf("gate: build f5 stream tensor: %w", err)
	}
	return t, nil
}

// buildCalStreamTensor encodes the cal-mode (onehot+cal+...) wire: every active
// stream gets a second copy sourced from the crop-4 cover estimate, grouped per
// stream type (onehot_stego, onehot_cover, is1_stego, is1_cover, ...), exactly
// as model.py _build_input_streams concatenates them when _use_cal is set.
func (d *Detector) buildCalStreamTensor(stego, cover []int16) (*tensor.Tensor, error) {
	if len(stego) != f5Blocks*f5Freq || len(cover) != f5Blocks*f5Freq {
		return nil, fmt.Errorf("%w: cal stream builder needs %d coeffs", ErrInvalidInput, f5Blocks*f5Freq)
	}
	out := make([]float32, d.onehotChannels*f5Blocks)
	ch := d.emitCalStreams(out, stego, cover, 0)
	if ch != d.onehotChannels {
		return nil, fmt.Errorf("%w: cal stream builder wrote %d channels, expected %d",
			ErrInvalidInput, ch, d.onehotChannels)
	}
	t, err := tensor.FromSlice(out, 1, d.onehotChannels, f5Side, f5Side)
	if err != nil {
		return nil, fmt.Errorf("gate: build cal stream tensor: %w", err)
	}
	return t, nil
}

// emitStreams writes the single-plane stream stack for coeffs at channel offset
// ch and returns the number of channels written. Order: onehot, is1, hist, sca,
// logmag (mask-gated).
func (d *Detector) emitStreams(out []float32, coeffs []int16, ch int) int {
	ch += emitOnehot(out, coeffs, ch, d.onehotT)
	if d.streamMask&streamIs1 != 0 {
		ch += emitIs1(out, coeffs, ch)
	}
	if d.streamMask&streamHist != 0 {
		ch += emitHist(out, coeffs, ch)
	}
	if d.streamMask&streamSca != 0 {
		ch += emitSca(out, coeffs, ch)
	}
	if d.streamMask&streamLogmag != 0 {
		ch += emitLogmag(out, coeffs, ch)
	}
	return ch
}

// emitCalStreams writes the cal-mode stack: each active stream emits the stego
// plane then the cover plane, grouped per stream type.
func (d *Detector) emitCalStreams(out []float32, stego, cover []int16, ch int) int {
	start := ch
	ch += emitOnehot(out, stego, ch, d.onehotT)
	ch += emitOnehot(out, cover, ch, d.onehotT)
	if d.streamMask&streamIs1 != 0 {
		ch += emitIs1(out, stego, ch)
		ch += emitIs1(out, cover, ch)
	}
	if d.streamMask&streamHist != 0 {
		ch += emitHist(out, stego, ch)
		ch += emitHist(out, cover, ch)
	}
	if d.streamMask&streamSca != 0 {
		ch += emitSca(out, stego, ch)
		ch += emitSca(out, cover, ch)
	}
	if d.streamMask&streamLogmag != 0 {
		ch += emitLogmag(out, stego, ch)
		ch += emitLogmag(out, cover, ch)
	}
	return ch - start
}

// emitOnehot writes the one-hot plane (64*(2T+1) channels): for each frequency
// f and block, the clipped coefficient sets channel f*nBins+bin. Returns the
// channel count.
func emitOnehot(out []float32, coeffs []int16, ch, onehotT int) int {
	nBins := 2*onehotT + 1
	//nolint:gosec // onehotT is parsed and validated (>=1) from the model wire name; T is a small clip range (≈4-5).
	tc := int16(onehotT)
	for blockIdx := 0; blockIdx < f5Blocks; blockIdx++ {
		base := blockIdx * f5Freq
		for f := 0; f < f5Freq; f++ {
			v := coeffs[base+f]
			if v > tc {
				v = tc
			} else if v < -tc {
				v = -tc
			}
			bin := int(v) + onehotT
			out[(ch+f*nBins+bin)*f5Blocks+blockIdx] = 1
		}
	}
	return f5Freq * nBins
}

// emitIs1 writes the is1 plane (128 channels): [0:64] round==+1, [64:128] round==-1.
func emitIs1(out []float32, coeffs []int16, ch int) int {
	for blockIdx := 0; blockIdx < f5Blocks; blockIdx++ {
		base := blockIdx * f5Freq
		for f := 0; f < f5Freq; f++ {
			switch coeffs[base+f] {
			case 1:
				out[(ch+f)*f5Blocks+blockIdx] = 1
			case -1:
				out[(ch+f5Freq+f)*f5Blocks+blockIdx] = 1
			}
		}
	}
	return is1Channels
}

// emitSca writes the sca plane (128 channels): [0:64] eligibility (nonzero AC),
// [64:128] shrinkage sites (|c|==1).
func emitSca(out []float32, coeffs []int16, ch int) int {
	for blockIdx := 0; blockIdx < f5Blocks; blockIdx++ {
		base := blockIdx * f5Freq
		for f := 0; f < f5Freq; f++ {
			v := coeffs[base+f]
			if v != 0 && f != 0 {
				out[(ch+f)*f5Blocks+blockIdx] = 1
			}
			if v == 1 || v == -1 {
				out[(ch+f5Freq+f)*f5Blocks+blockIdx] = 1
			}
		}
	}
	return scaChannels
}

// emitLogmag writes the logmag plane (64 channels): per-frequency signed
// log-magnitude sign(c)*log1p(|c|) of the ±coeffClip-clamped coefficient.
func emitLogmag(out []float32, coeffs []int16, ch int) int {
	for blockIdx := 0; blockIdx < f5Blocks; blockIdx++ {
		base := blockIdx * f5Freq
		for f := 0; f < f5Freq; f++ {
			v := float64(coeffs[base+f])
			if v > coeffClip {
				v = coeffClip
			} else if v < -coeffClip {
				v = -coeffClip
			}
			mag := math.Log1p(math.Abs(v))
			switch {
			case v > 0:
				out[(ch+f)*f5Blocks+blockIdx] = float32(mag)
			case v < 0:
				out[(ch+f)*f5Blocks+blockIdx] = float32(-mag)
			}
		}
	}
	return logmagChannels
}

// emitHist writes the hist plane (256 channels): per-frequency H0/H1/H2 and
// H1-H2, each 4x4 avg-pooled (kernel 4, stride 1, pad 2, count_include_pad=False).
func emitHist(out []float32, coeffs []int16, ch int) int {
	grid := make([]float32, f5Side*f5Side)
	pooled := make([]float32, f5Side*f5Side)
	writePool := func(channel int) {
		poolHist4(grid, pooled)
		for gy := 0; gy < f5Side; gy++ {
			for gx := 0; gx < f5Side; gx++ {
				out[channel*f5Blocks+gy*f5Side+gx] = pooled[gy*f5Side+gx]
			}
		}
	}
	for f := 0; f < f5Freq; f++ {
		fillIndicator(grid, coeffs, f, func(v int16) bool { return v == 0 })
		writePool(ch + f)
		fillIndicator(grid, coeffs, f, func(v int16) bool { return v == 1 || v == -1 })
		writePool(ch + f5Freq + f)
		fillIndicator(grid, coeffs, f, func(v int16) bool { return v == 2 || v == -2 })
		writePool(ch + 2*f5Freq + f)
	}
	h1Base, h2Base, dBase := ch+f5Freq, ch+2*f5Freq, ch+3*f5Freq
	for f := 0; f < f5Freq; f++ {
		for blockIdx := 0; blockIdx < f5Blocks; blockIdx++ {
			out[(dBase+f)*f5Blocks+blockIdx] =
				out[(h1Base+f)*f5Blocks+blockIdx] - out[(h2Base+f)*f5Blocks+blockIdx]
		}
	}
	return histChannels
}

// fillIndicator writes a 32x32 {0,1} plane into grid where the predicate holds
// for frequency f's coefficient at each block position.
func fillIndicator(grid []float32, coeffs []int16, f int, pred func(int16) bool) {
	for blockIdx := 0; blockIdx < f5Blocks; blockIdx++ {
		if pred(coeffs[blockIdx*f5Freq+f]) {
			grid[blockIdx] = 1
		} else {
			grid[blockIdx] = 0
		}
	}
}

// poolHist4 reproduces torch F.avg_pool2d(kernel=4, stride=1, padding=2,
// count_include_pad=False) cropped to 32x32: each output cell averages the
// in-bounds inputs of the window rows oy-2..oy+1, cols ox-2..ox+1.
func poolHist4(grid, pooled []float32) {
	const pad = histKern / 2
	for oy := 0; oy < f5Side; oy++ {
		rowLo := oy - pad
		for ox := 0; ox < f5Side; ox++ {
			colLo := ox - pad
			var sum float32
			count := 0
			for ky := 0; ky < histKern; ky++ {
				iy := rowLo + ky
				if iy < 0 || iy >= f5Side {
					continue
				}
				rowBase := iy * f5Side
				for kx := 0; kx < histKern; kx++ {
					ix := colLo + kx
					if ix < 0 || ix >= f5Side {
						continue
					}
					sum += grid[rowBase+ix]
					count++
				}
			}
			if count == 0 {
				pooled[oy*f5Side+ox] = 0
			} else {
				pooled[oy*f5Side+ox] = sum / float32(count)
			}
		}
	}
}
