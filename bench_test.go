// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/woozymasta/bcn"
)

const (
	// benchMainFlowWidth is the source width for main-flow benchmarks.
	benchMainFlowWidth = 1024
	// benchMainFlowHeight is the source height for main-flow benchmarks.
	benchMainFlowHeight = 1024
	// benchReuseSize is the dimension used by reusable encoder and decoder benchmarks.
	benchReuseSize = 512
)

var (
	// mainFlowFixture caches the expensive main-flow benchmark fixture.
	mainFlowFixture *mainFlowBenchFixture
	// errMainFlowFixture retains any error encountered while building the fixture.
	errMainFlowFixture error
	// mainFlowSinkImage prevents decoded images from being optimized away.
	mainFlowSinkImage image.Image
	// mainFlowSinkSize prevents encoded lengths from being optimized away.
	mainFlowSinkSize int
	// mainFlowSinkMetadata retains the latest full metadata result.
	mainFlowSinkMetadata *Metadata
	// mainFlowSinkMetadataHeaders retains the latest compact metadata result.
	mainFlowSinkMetadataHeaders *MetadataHeaders
	// benchReuseImg is the shared source image for reusable encoder benchmarks.
	benchReuseImg *image.NRGBA
	// benchReuseOpts holds options shared by reusable encoder benchmarks.
	benchReuseOpts *EncodeOptions
	// benchReusePAA is the encoded fixture shared by reusable decoder benchmarks.
	benchReusePAA []byte
	// benchReuseSinkN prevents encoded lengths from being optimized away.
	benchReuseSinkN int
	// benchReuseSinkImg prevents decoded images from being optimized away.
	benchReuseSinkImg image.Image
)

// mainFlowBenchFixture holds the shared image and encoded data for benchmarks.
type mainFlowBenchFixture struct {
	img        *image.NRGBA
	encodedPAA []byte
	encodeOpts *EncodeOptions
}

// BenchmarkMainFlowEncode measures encoding a 1024×1024 image as PAA.
func BenchmarkMainFlowEncode(b *testing.B) {
	f := requireMainFlowBenchFixture(b)

	var buf bytes.Buffer

	buf.Grow(len(f.encodedPAA))

	b.ReportAllocs()
	b.SetBytes(int64(len(f.img.Pix)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		buf.Reset()

		if err := EncodeWithOptions(&buf, f.img, f.encodeOpts); err != nil {
			b.Fatalf("encode: %v", err)
		}

		mainFlowSinkSize = buf.Len()
	}
}

// BenchmarkEncodeMipGenerationLimit measures custom MinMipSize encoding
// without LZO.
func BenchmarkEncodeMipGenerationLimit(b *testing.B) {
	for _, tc := range []struct {
		name   string
		width  int
		height int
	}{
		{name: "512x512", width: 512, height: 512},
		{name: "2048x2048", width: 2048, height: 2048},
		{name: "2048x512", width: 2048, height: 512},
	} {
		b.Run(tc.name, func(b *testing.B) {
			img := encoderTestImage(tc.width, tc.height, true)
			opts := &EncodeOptions{
				Type:            PaxDXT5,
				GenerateMipmaps: ptrBool(true),
				MinMipSize:      128,
				BCn:             &bcn.EncodeOptions{QualityLevel: bcn.QualityLevelFast, Workers: 1},
			}

			var buf bytes.Buffer

			buf.Grow(tc.width*tc.height*4/3 + 4096)

			b.ReportAllocs()
			b.SetBytes(int64(len(img.Pix)))
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				buf.Reset()

				if err := EncodeWithOptions(&buf, img, opts); err != nil {
					b.Fatalf("encode: %v", err)
				}

				mainFlowSinkSize = buf.Len()
			}
		})
	}
}

// BenchmarkMainFlowDecode measures decoding the main-flow PAA fixture.
func BenchmarkMainFlowDecode(b *testing.B) {
	f := requireMainFlowBenchFixture(b)

	b.ReportAllocs()
	b.SetBytes(int64(len(f.encodedPAA)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		img, err := Decode(bytes.NewReader(f.encodedPAA))
		if err != nil {
			b.Fatalf("decode: %v", err)
		}

		mainFlowSinkImage = img
	}
}

// BenchmarkMainFlowRoundTrip measures PAA encoding followed by decoding.
func BenchmarkMainFlowRoundTrip(b *testing.B) {
	f := requireMainFlowBenchFixture(b)

	var buf bytes.Buffer

	buf.Grow(len(f.encodedPAA))

	b.ReportAllocs()
	b.SetBytes(int64(len(f.img.Pix)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		buf.Reset()

		if err := EncodeWithOptions(&buf, f.img, f.encodeOpts); err != nil {
			b.Fatalf("encode: %v", err)
		}

		img, err := Decode(bytes.NewReader(buf.Bytes()))
		if err != nil {
			b.Fatalf("decode: %v", err)
		}

		mainFlowSinkImage = img
		mainFlowSinkSize = buf.Len()
	}
}

// BenchmarkMainFlowMetadataDecode compares full and header-only metadata paths.
func BenchmarkMainFlowMetadataDecode(b *testing.B) {
	f := requireMainFlowBenchFixture(b)

	b.Run("Full", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(f.encodedPAA)))
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			meta, err := DecodeMetadata(bytes.NewReader(f.encodedPAA))
			if err != nil {
				b.Fatalf("decode metadata: %v", err)
			}

			mainFlowSinkMetadata = meta
		}
	})

	b.Run("Headers", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(f.encodedPAA)))
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			meta, err := DecodeMetadataHeaders(bytes.NewReader(f.encodedPAA))
			if err != nil {
				b.Fatalf("decode metadata headers: %v", err)
			}

			mainFlowSinkMetadataHeaders = meta
		}
	})

	b.Run("FullBytes", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(f.encodedPAA)))
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			meta, err := DecodeMetadataBytes(f.encodedPAA)
			if err != nil {
				b.Fatalf("decode metadata bytes: %v", err)
			}

			mainFlowSinkMetadata = meta
		}
	})

	b.Run("HeadersBytes", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(f.encodedPAA)))
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			meta, err := DecodeMetadataHeadersBytes(f.encodedPAA)
			if err != nil {
				b.Fatalf("decode metadata headers bytes: %v", err)
			}

			mainFlowSinkMetadataHeaders = meta
		}
	})

	b.Run("HeadersDecoder", func(b *testing.B) {
		dec := NewDecoder()

		b.ReportAllocs()
		b.SetBytes(int64(len(f.encodedPAA)))
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			meta, err := dec.DecodeMetadataHeaders(bytes.NewReader(f.encodedPAA))
			if err != nil {
				b.Fatalf("decode metadata headers: %v", err)
			}

			mainFlowSinkMetadataHeaders = &meta
		}
	})
}

// BenchmarkEncoderReuse compares the package-level encode (allocates per call)
// with a reused Encoder (steady-state near-zero allocations).
func BenchmarkEncoderReuse(b *testing.B) {
	benchReuseSetup(b)

	opts := benchReuseOpts

	b.Run("Package", func(b *testing.B) {
		var buf bytes.Buffer

		buf.Grow(len(benchReusePAA))
		b.ReportAllocs()
		b.SetBytes(int64(len(benchReuseImg.Pix)))

		for i := 0; i < b.N; i++ {
			buf.Reset()

			if err := EncodeWithOptions(&buf, benchReuseImg, opts); err != nil {
				b.Fatal(err)
			}

			benchReuseSinkN = buf.Len()
		}
	})

	b.Run("Encoder", func(b *testing.B) {
		enc := NewEncoder()

		var buf bytes.Buffer

		buf.Grow(len(benchReusePAA))
		b.ReportAllocs()
		b.SetBytes(int64(len(benchReuseImg.Pix)))

		for i := 0; i < b.N; i++ {
			buf.Reset()

			if err := enc.EncodeWithOptions(&buf, benchReuseImg, opts); err != nil {
				b.Fatal(err)
			}

			benchReuseSinkN = buf.Len()
		}
	})
}

// BenchmarkDecoderReuse compares the package-level decode (allocates per call)
// with a reused Decoder (steady-state near-zero allocations).
func BenchmarkDecoderReuse(b *testing.B) {
	benchReuseSetup(b)

	opts := &DecodeOptions{BCn: &bcn.DecodeOptions{Workers: 1}}

	b.Run("Package", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(benchReusePAA)))

		for i := 0; i < b.N; i++ {
			img, err := DecodeWithOptions(bytes.NewReader(benchReusePAA), opts)
			if err != nil {
				b.Fatal(err)
			}

			benchReuseSinkImg = img
		}
	})

	b.Run("Decoder", func(b *testing.B) {
		dec := NewDecoder()

		b.ReportAllocs()
		b.SetBytes(int64(len(benchReusePAA)))

		for i := 0; i < b.N; i++ {
			img, err := dec.DecodeWithOptions(bytes.NewReader(benchReusePAA), opts)
			if err != nil {
				b.Fatal(err)
			}

			benchReuseSinkImg = img
		}
	})
}

// buildMainFlowBenchFixture creates a representative image and its PAA encoding.
func buildMainFlowBenchFixture() (*mainFlowBenchFixture, error) {
	img := image.NewNRGBA(image.Rect(0, 0, benchMainFlowWidth, benchMainFlowHeight))
	for y := range benchMainFlowHeight {
		for x := range benchMainFlowWidth {
			r := uint8((x * 255) / (benchMainFlowWidth - 1))
			g := uint8((y * 255) / (benchMainFlowHeight - 1))
			b := uint8(((x + y) * 255) / (benchMainFlowWidth + benchMainFlowHeight - 2))
			a := uint8(((x ^ y) & 0xFF))
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}

	noMips := false
	opts := &EncodeOptions{
		Type:            PaxDXT5,
		GenerateMipmaps: &noMips,
		UseLZO:          true,
		BCn: &bcn.EncodeOptions{
			QualityLevel: bcn.QualityLevelFast,
		},
	}

	var buf bytes.Buffer

	if err := EncodeWithOptions(&buf, img, opts); err != nil {
		return nil, err
	}

	return &mainFlowBenchFixture{
		img:        img,
		encodedPAA: append([]byte(nil), buf.Bytes()...),
		encodeOpts: opts,
	}, nil
}

// requireMainFlowBenchFixture builds the shared fixture or stops the benchmark.
func requireMainFlowBenchFixture(b *testing.B) *mainFlowBenchFixture {
	b.Helper()

	if mainFlowFixture == nil && errMainFlowFixture == nil {
		mainFlowFixture, errMainFlowFixture = buildMainFlowBenchFixture()
	}

	if errMainFlowFixture != nil {
		b.Fatalf("build benchmark fixture: %v", errMainFlowFixture)
	}

	return mainFlowFixture
}

// benchReuseSetup builds a mip-enabled fixture once: a 512x512 image and its encoded PAA,
// shared by the Encoder/Decoder reuse benchmarks.
func benchReuseSetup(b *testing.B) {
	b.Helper()

	if benchReuseImg != nil {
		return
	}

	img := image.NewNRGBA(image.Rect(0, 0, benchReuseSize, benchReuseSize))
	for y := range benchReuseSize {
		for x := range benchReuseSize {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x),
				G: uint8(y),
				B: uint8(x + y),
				A: uint8(x ^ y), //nolint:gosec // G115: benchmark pattern truncates coordinates to one byte.
			})
		}
	}

	yes := true
	opts := &EncodeOptions{
		Type:            PaxDXT5,
		GenerateMipmaps: &yes,
		UseLZO:          true,
		BCn:             &bcn.EncodeOptions{QualityLevel: bcn.QualityLevelFast, Workers: 1},
	}

	var buf bytes.Buffer

	if err := EncodeWithOptions(&buf, img, opts); err != nil {
		b.Fatalf("setup encode: %v", err)
	}

	benchReuseImg = img
	benchReuseOpts = opts

	benchReusePAA = append([]byte(nil), buf.Bytes()...)
}
