# testdata provenance

Every JPEG fixture in this directory is generated content: either produced
programmatically by this module's own `encode`/`embed` packages, or (for two
fixtures that need a genuinely external encoder) by a widely available
open-source JPEG tool from a synthetic source image. None of them are
photographs or other third-party images.

| file | source | how it was made |
|---|---|---|
| `cover.jpg` | synthetic | deterministic gradient + blurred-noise RGB image, encoded with `cjpeg` (libjpeg/IJG) |
| `f5jar-stego.jpg` | derived from `cover.jpg` | `encode.EmbedJPEGIdentical` |
| `pixelknot-stego.jpg` | derived from `cover.jpg` | `encode.EmbedJPEGWithOptions(..., WithPixelKnotHeaders())` |
| `pixelknot-cover.jpg` | derived from `cover.jpg` | `encode.NewWeeksEncoderWithOptions(..., WithPixelKnotHeaders())`, no payload |
| `sub422.jpg` | derived from `cover.jpg` | `encode.NewWeeksEncoderWithOptions(..., WithStandardMode(), WithSubsampling(422))` |
| `sub444.jpg` | derived from `cover.jpg` | same, 4:4:4 |
| `boop-embedded.jpg` | synthetic | independent gradient+noise image (different seed than `cover.jpg`), F5-embedded via `encode.EmbedJPEGWithOptions` |
| `f5passthrew.jpg` | synthetic | same gradient+noise generator, re-saved progressive (SOF2) with `convert -interlace JPEG` (this module's encoder is baseline-only, so a progressive fixture needs an external re-save) |

See `PIXELKNOT_FIXTURES.md` for the exact PixelKnot/f5.jar fixture recipe
(source dimensions, password, payload).

## Regenerating

```
go run ./cmd/gentestdata detect/testdata
```

regenerates every row above except `f5passthrew.jpg` (which additionally needs
ImageMagick's `convert` on `PATH` and is a one-off, not wired into the
generator). `cmd/gentestdata` needs `cjpeg` (part of libjpeg-turbo /
mozjpeg) on `PATH` to produce `cover.jpg` — see the doc comment on
`cjpegEncode` in `cmd/gentestdata/main.go` for why a plain `image/jpeg.Encode`
does not stand in for it: Go's standard-library JPEG writer always emits a
single combined DQT marker and a single combined DHT marker using the fixed
Annex-K tables, which is exactly the marker shape `detect`'s
`weeks_dht`/`weeks_combined_dqt` structural signatures fingerprint as
f5.jar-style output — an ordinary consumer photo does not have that shape,
because typical libjpeg-family encoders split DQT/DHT into separate
per-table segments.

Everything else in this directory's fixture set is regenerated with only this
module's own `encode`/`embed` tooling, so it needs no dependency beyond a Go
toolchain.

`extension/test/fixtures/{clean,f5jar,pixelknot,sub422}.jpg` are byte-for-byte
copies of `{cover,f5jar-stego,pixelknot-stego,sub422}.jpg` here — keep them in
sync if you regenerate.
