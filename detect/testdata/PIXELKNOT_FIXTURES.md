# PixelKnot test fixtures

These fixtures exercise detection/extraction of PixelKnot-style F5 stego — i.e.
F5 embedding identical to f5.jar but with the JFIF **APP0** segment and the
**COM** comment marker stripped (the change `guardianproject/F5Android` makes in
`JpegEncoder.WriteHeaders`).

| file | what | header layout |
|---|---|---|
| `pixelknot-stego.jpg` | F5 payload embedded, PixelKnot headers | `SOI DQT SOF0 DHT SOS` |
| `f5jar-stego.jpg` | **same** image + payload, classic f5.jar headers | `SOI APP0 COM DQT SOF0 DHT SOS` |
| `pixelknot-cover.jpg` | no payload, PixelKnot headers | `SOI DQT SOF0 DHT SOS` |

Source image: `cover.jpg` (1198×798) — a deterministic synthetic image (gradient +
blurred noise), not a photograph; see `README.md` in this directory for how and
why. Password: `pixelknot-fixture-pw`.
Payload: `"PixelKnot vs f5.jar: identical F5 coefficient embedding; only the JFIF/COM headers differ. "` × 90 (8190 bytes). Quality 80.

## What they demonstrate

- **Extraction is header-agnostic.** `f5 extract -p pixelknot-fixture-pw pixelknot-stego.jpg` recovers the payload exactly — the F5 extractor works from DCT coefficients and never needs APP0/COM.
- **β / neural detection is identical for PixelKnot and f5.jar.** The two stego files differ only by the 85 header bytes; their DCT coefficients are bit-identical, so the coefficient-domain detectors score them the same (verified: same verdict, same neural p, same gate score).
- **Structural detection of PixelKnot is fundamentally limited.** With APP0/COM removed, PixelKnot output is structurally indistinguishable from an ordinary minimal encoder (Go's `image/jpeg` produces the same `SOI DQT SOF0 DHT SOS` layout with the same combined standard Annex-K DHT and DQT). The *only* structural tell is the f5.jar lineage's **0-bit entropy padding**, which `pixelknot_layout` requires — and which is observable only when the final entropy byte is not byte-aligned. So `pixelknot_layout` fires on `pixelknot-stego.jpg`/`pixelknot-cover.jpg` here but would stay silent on a byte-aligned PixelKnot file (correctly refusing to claim a match it cannot prove).

## Regenerate

```
go run ./cmd/gentestdata detect/testdata
```

regenerates every fixture in this directory (including these three) from the
deterministic synthetic source in one pass — see `README.md` in this directory
for what it does and why. The underlying library calls it makes:

```go
import "github.com/0verkilll/f5/encode"

// stego with PixelKnot headers (APP0+COM stripped):
b, _ := encode.EmbedJPEGWithOptions(img, 80, "pixelknot-fixture-pw", msg, encode.WithPixelKnotHeaders())

// classic f5.jar stego of the same input:
b2, _ := encode.EmbedJPEGIdentical(img, 80, "pixelknot-fixture-pw", msg)

// cover with PixelKnot headers:
enc, _ := encode.NewWeeksEncoderWithOptions(w, 80, encode.WithPixelKnotHeaders())
enc.Encode(img)
```
