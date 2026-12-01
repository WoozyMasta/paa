// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

// serializedImage detects overlapping calls to its embedded image's At method.
type serializedImage struct {
	image.Image
	mu         sync.Mutex
	concurrent atomic.Bool
}

// encoderErrorWriter returns its configured error for every write.
type encoderErrorWriter struct {
	err error // write error returned to the encoder
}

// Write returns the configured error without writing data.
func (w encoderErrorWriter) Write([]byte) (int, error) {
	return 0, w.err
}

// TestEncodeDoesNotReadImageConcurrently protects non-concurrent image implementations.
func TestEncodeDoesNotReadImageConcurrently(t *testing.T) {
	img := &serializedImage{Image: encoderTestImage(64, 64, true)}
	noMips := false

	var buf bytes.Buffer

	if err := EncodeWithOptions(&buf, img, &EncodeOptions{Type: PaxDXT5, GenerateMipmaps: &noMips}); err != nil {
		t.Fatalf("EncodeWithOptions: %v", err)
	}

	if img.concurrent.Load() {
		t.Fatal("EncodeWithOptions called image.At concurrently")
	}
}

// At serializes pixel reads and records whether the encoder attempted concurrency.
func (img *serializedImage) At(x, y int) color.Color {
	if !img.mu.TryLock() {
		img.concurrent.Store(true)
		img.mu.Lock()
	}

	defer img.mu.Unlock()

	for range 32 {
		runtime.Gosched()
	}

	return img.Image.At(x, y)
}

// TestEncodeDXT3UsesBC2Payload checks the DXT3 block size and decoded mip.
func TestEncodeDXT3UsesBC2Payload(t *testing.T) {
	img := encoderTestImage(8, 8, true)
	noMips := false

	var buf bytes.Buffer

	if err := EncodeWithOptions(&buf, img, &EncodeOptions{Type: PaxDXT3, GenerateMipmaps: &noMips}); err != nil {
		t.Fatalf("EncodeWithOptions: %v", err)
	}

	p, err := DecodePAA(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("DecodePAA: %v", err)
	}

	if p.Type != PaxDXT3 {
		t.Fatalf("PAA type = %v, want %v", p.Type, PaxDXT3)
	}

	if len(p.MipMaps) != 1 {
		t.Fatalf("mipmaps = %d, want 1", len(p.MipMaps))
	}

	if got, want := len(p.MipMaps[0].Data), 64; got != want {
		t.Fatalf("DXT3 payload = %d bytes, want %d", got, want)
	}

	if _, err := p.MipMaps[0].Image(); err != nil {
		t.Fatalf("decode DXT3 mip: %v", err)
	}
}

// TestEncodeRejectsPremultipliedDXT checks DXT2 and DXT4 fail before writing.
func TestEncodeRejectsPremultipliedDXT(t *testing.T) {
	img := encoderTestImage(8, 8, true)

	for _, tt := range []struct {
		name    string
		paxType PaxType
	}{
		{name: "DXT2", paxType: PaxDXT2},
		{name: "DXT4", paxType: PaxDXT4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			err := EncodeWithOptions(&buf, img, &EncodeOptions{Type: tt.paxType})

			if !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("EncodeWithOptions error = %v, want ErrUnsupportedFormat", err)
			}

			if buf.Len() != 0 {
				t.Fatalf("encoded %d bytes before rejecting %v", buf.Len(), tt.paxType)
			}
		})
	}
}

// TestEncoderMatchesPackage verifies the reusable Encoder produces byte-identical output
// to the package-level EncodeWithOptions, including when one Encoder
// is reused across images of different sizes and formats (catches buffer-reuse bugs).
func TestEncoderMatchesPackage(t *testing.T) {
	imgs := []*image.NRGBA{
		encoderTestImage(64, 64, true),
		encoderTestImage(40, 24, false),
		encoderTestImage(16, 16, true),
	}

	yes, no := true, false
	cases := []*EncodeOptions{
		{Type: PaxDXT5, UseLZO: true, GenerateMipmaps: &yes},
		{Type: PaxDXT1, UseLZO: true, GenerateMipmaps: &yes},
		{Type: PaxDXT5, UseLZO: true, GenerateMipmaps: &no},
		{Type: PaxARGB8, GenerateMipmaps: &yes},
		{Type: PaxARGBA5, GenerateMipmaps: &yes},
		nil,
	}

	enc := NewEncoder()

	for ci, opts := range cases {
		for ii, img := range imgs {
			var want, got bytes.Buffer

			if err := EncodeWithOptions(&want, img, opts); err != nil {
				t.Fatalf("case %d image %d: package encode: %v", ci, ii, err)
			}

			if err := enc.EncodeWithOptions(&got, img, opts); err != nil {
				t.Fatalf("case %d image %d: encoder encode: %v", ci, ii, err)
			}

			if !bytes.Equal(want.Bytes(), got.Bytes()) {
				t.Fatalf("case %d image %d: Encoder output differs from package EncodeWithOptions", ci, ii)
			}
		}
	}
}

// TestEncodeMipGenerationLimits preserves MaxMipCount and MinMipSize selection.
func TestEncodeMipGenerationLimits(t *testing.T) {
	tests := []struct {
		name        string
		width       int
		height      int
		maxMipCount int
		minMipSize  int
		wantDims    [][2]uint16
	}{
		{
			name:       "min-size stops on first small dimension",
			width:      64,
			height:     32,
			minMipSize: 8,
			wantDims:   [][2]uint16{{64, 32}, {32, 16}, {16, 8}},
		},
		{
			name:        "max-count stops before min-size",
			width:       64,
			height:      32,
			maxMipCount: 2,
			minMipSize:  8,
			wantDims:    [][2]uint16{{64, 32}, {32, 16}},
		},
		{
			name:        "min-size stops before max-count",
			width:       64,
			height:      32,
			maxMipCount: 8,
			minMipSize:  8,
			wantDims:    [][2]uint16{{64, 32}, {32, 16}, {16, 8}},
		},
		{
			name:       "base already meets min-size",
			width:      64,
			height:     8,
			minMipSize: 8,
			wantDims:   [][2]uint16{{64, 8}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mipCountForLimits(tt.width, tt.height, tt.maxMipCount, tt.minMipSize); got != len(tt.wantDims) {
				t.Fatalf("mipCountForLimits() = %d, want %d", got, len(tt.wantDims))
			}

			img := encoderTestImage(tt.width, tt.height, true)
			data := encodePAA(t, img, &EncodeOptions{
				Type:            PaxDXT5,
				GenerateMipmaps: ptrBool(true),
				MaxMipCount:     tt.maxMipCount,
				MinMipSize:      tt.minMipSize,
			})

			paa, err := DecodePAA(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("DecodePAA: %v", err)
			}

			if len(paa.MipMaps) != len(tt.wantDims) {
				t.Fatalf("mip count = %d, want %d", len(paa.MipMaps), len(tt.wantDims))
			}

			for i, want := range tt.wantDims {
				mip := paa.MipMaps[i]
				if mip.Width != want[0] || mip.Height != want[1] {
					t.Fatalf("mip[%d] dimensions = %dx%d, want %dx%d", i, mip.Width, mip.Height, want[0], want[1])
				}
			}
		})
	}
}

// TestEncodePixelFormatIntoReusesAndOverwritesBuffer checks reuse and complete output writes.
func TestEncodePixelFormatIntoReusesAndOverwritesBuffer(t *testing.T) {
	img := encoderTestImage(4, 3, true)
	buffer := bytes.Repeat([]byte{0xFF}, 4*3*4)
	want := make([]byte, 0, 4*3*4)

	for y := range 3 {
		for x := range 4 {
			c := img.NRGBAAt(x, y)
			want = append(want, c.B, c.G, c.R, c.A)
		}
	}

	got, err := encodePixelFormatInto(buffer[:0], PaxARGB8, img)
	if err != nil {
		t.Fatalf("encodePixelFormatInto: %v", err)
	}

	if &got[0] != &buffer[0] {
		t.Fatal("encodePixelFormatInto did not reuse destination storage")
	}

	if !bytes.Equal(got, want) {
		t.Fatal("encodePixelFormatInto output differs from encodePixelFormat")
	}
}

// TestEncoderReuseStable verifies that re-encoding the same image through
// a reused Encoder (after encoding other sizes) yields identical bytes each time.
func TestEncoderReuseStable(t *testing.T) {
	a := encoderTestImage(48, 48, true)
	b := encoderTestImage(20, 36, true)
	opts := &EncodeOptions{Type: PaxDXT5, UseLZO: true}

	enc := NewEncoder()

	var first bytes.Buffer

	if err := enc.EncodeWithOptions(&first, a, opts); err != nil {
		t.Fatal(err)
	}

	var other bytes.Buffer

	if err := enc.EncodeWithOptions(&other, b, opts); err != nil {
		t.Fatal(err)
	}

	var again bytes.Buffer

	if err := enc.EncodeWithOptions(&again, a, opts); err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(first.Bytes(), again.Bytes()) {
		t.Fatal("re-encoding the same image through a reused Encoder produced different bytes")
	}
}

// TestEncoderReleasesInputImagesAfterEncode verifies borrowed images are dropped on return.
func TestEncoderReleasesInputImagesAfterEncode(t *testing.T) {
	writeErr := errors.New("write failed")

	for _, tt := range []struct {
		name         string
		generateMips bool
		failWrite    bool
	}{
		{name: "generated mip chain", generateMips: true},
		{name: "single base image"},
		{name: "write error", generateMips: true, failWrite: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			enc := NewEncoder()
			img := encoderTestImage(32, 24, true)
			opts := &EncodeOptions{Type: PaxARGB8, GenerateMipmaps: ptrBool(tt.generateMips)}

			var err error

			if tt.failWrite {
				err = enc.EncodeWithOptions(encoderErrorWriter{err: writeErr}, img, opts)
				if !errors.Is(err, writeErr) {
					t.Fatalf("encode error = %v, want %v", err, writeErr)
				}
			} else {
				err = enc.EncodeWithOptions(&bytes.Buffer{}, img, opts)
				if err != nil {
					t.Fatalf("encode: %v", err)
				}
			}

			if len(enc.mipImages) != 0 || cap(enc.mipImages) == 0 {
				t.Fatalf(
					"mipImages has len=%d cap=%d, want len=0 and retained capacity",
					len(enc.mipImages), cap(enc.mipImages),
				)
			}

			for i, mip := range enc.mipImages[:cap(enc.mipImages)] {
				if mip != nil {
					t.Fatalf("Encoder retained mipImages[%d] after encode", i)
				}
			}

			if tt.generateMips {
				if len(enc.mipPool) < 2 || enc.mipPool[0] != nil || enc.mipPool[1] == nil {
					t.Fatal("Encoder retained the input image or did not retain generated mip buffers")
				}

				reusableMip := enc.mipPool[1]
				if err := enc.EncodeWithOptions(
					&bytes.Buffer{}, encoderTestImage(32, 24, false), opts,
				); err != nil {
					t.Fatalf("encode after cleanup: %v", err)
				}

				if enc.mipPool[0] != nil {
					t.Fatal("Encoder retained the second input image in mipPool[0]")
				}

				if enc.mipPool[1] != reusableMip {
					t.Fatal("Encoder did not reuse the generated mip buffer")
				}
			}
		})
	}
}

// TestEncoderResetReleasesBuffersAndRemainsUsable checks reset and subsequent encoding.
func TestEncoderResetReleasesBuffersAndRemainsUsable(t *testing.T) {
	var zero Encoder

	zero.Reset()
	zero.Reset()

	enc := NewEncoder()
	img := encoderTestImage(32, 24, true)

	if err := enc.EncodeWithOptions(&bytes.Buffer{}, img, &EncodeOptions{
		Type: PaxARGB8, GenerateMipmaps: ptrBool(true),
	}); err != nil {
		t.Fatalf("encode non-DXT image: %v", err)
	}

	if err := enc.EncodeWithOptions(&bytes.Buffer{}, img, &EncodeOptions{
		Type: PaxDXT5, NormalMapSwizzle: true,
	}); err != nil {
		t.Fatalf("encode DXT image: %v", err)
	}

	if enc.dxtBuf != nil {
		t.Fatal("non-LZO DXT encode retained the transient BCn buffer")
	}

	if err := enc.EncodeWithOptions(&bytes.Buffer{}, img, &EncodeOptions{
		Type: PaxDXT5, NormalMapSwizzle: true, UseLZO: true,
	}); err != nil {
		t.Fatalf("encode LZO DXT image: %v", err)
	}

	if len(enc.mipPool) == 0 ||
		len(enc.mipImages) != 0 ||
		cap(enc.mipImages) == 0 ||
		enc.transform == nil ||
		len(enc.dxtBuf) == 0 ||
		len(enc.rawBuf) == 0 ||
		len(enc.payloads) == 0 ||
		len(enc.mips) == 0 {
		t.Fatal("encode did not populate all retained buffers")
	}

	enc.Reset()

	if enc.mipPool != nil ||
		enc.mipImages != nil ||
		enc.transform != nil ||
		enc.dxtBuf != nil ||
		enc.rawBuf != nil ||
		enc.payloads != nil ||
		enc.mips != nil {
		t.Fatal("Encoder.Reset did not release all retained buffers")
	}

	enc.Reset()

	opts := &EncodeOptions{Type: PaxARGB8, GenerateMipmaps: ptrBool(false)}

	var got, want bytes.Buffer

	if err := enc.EncodeWithOptions(&got, img, opts); err != nil {
		t.Fatalf("encode after reset: %v", err)
	}

	if err := EncodeWithOptions(&want, img, opts); err != nil {
		t.Fatalf("package encode: %v", err)
	}

	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("encode after reset differs from package encode")
	}
}

// encoderTestImage creates a deterministic NRGBA image for codec tests.
func encoderTestImage(w, h int, alpha bool) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			a := uint8(255)
			if alpha {
				a = uint8((x ^ y) & 0xFF)
			}

			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 7),
				G: uint8(y * 5),
				B: uint8((x + y) * 3),
				A: a,
			})
		}
	}

	return img
}
