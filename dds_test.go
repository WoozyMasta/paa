// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import (
	"bytes"
	"errors"
	"testing"

	"github.com/woozymasta/bcn"
	"github.com/woozymasta/lzo"
)

// TestEncodeFromContainersRejectsInvalidMipSize checks DDS and KTX preflight validation.
func TestEncodeFromContainersRejectsInvalidMipSize(t *testing.T) {
	mipmaps := [][]byte{make([]byte, 32), make([]byte, 7)}
	tests := []struct {
		name string
		call func(*bytes.Buffer) error
	}{
		{
			name: "DDS",
			call: func(out *bytes.Buffer) error {
				dds := &bcn.DDS{Format: bcn.FormatDXT1, Width: 8, Height: 8, Faces: []bcn.Face{{Mipmaps: mipmaps}}}

				return EncodeFromDDS(out, dds, nil)
			},
		},
		{
			name: "KTX",
			call: func(out *bytes.Buffer) error {
				ktx := &bcn.KTX{Format: bcn.FormatDXT1, Width: 8, Height: 8, Faces: []bcn.Face{{Mipmaps: mipmaps}}}

				return EncodeFromKTX(out, ktx, nil)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer

			if err := tt.call(&out); !errors.Is(err, ErrInsufficientData) {
				t.Fatalf("encode error = %v, want ErrInsufficientData", err)
			}

			if out.Len() != 0 {
				t.Fatalf("encode wrote %d bytes before rejecting mip size", out.Len())
			}
		})
	}
}

// TestDirectExportRejectsNonCanonicalMipDimensions rejects invalid PAA mip chains.
func TestDirectExportRejectsNonCanonicalMipDimensions(t *testing.T) {
	p := &PAA{
		Type: PaxDXT1,
		MipMaps: []*MipMap{
			{Type: PaxDXT1, Width: 8, Height: 8, Data: make([]byte, 32)},
			{Type: PaxDXT1, Width: 3, Height: 4, Data: make([]byte, 8)},
		},
	}

	if _, err := p.ToDDS(); !errors.Is(err, ErrInvalidDimensions) {
		t.Fatalf("ToDDS error = %v, want ErrInvalidDimensions", err)
	}

	if _, err := p.ToKTX(); !errors.Is(err, ErrInvalidDimensions) {
		t.Fatalf("ToKTX error = %v, want ErrInvalidDimensions", err)
	}
}

// TestPremultipliedDXTDecodingAndExportRejected rejects lossy DXT2/DXT4 conversion.
func TestPremultipliedDXTDecodingAndExportRejected(t *testing.T) {
	tests := []struct {
		name        string
		paxType     PaxType
		storageType PaxType
	}{
		{name: "DXT2", paxType: PaxDXT2, storageType: PaxDXT3},
		{name: "DXT4", paxType: PaxDXT4, storageType: PaxDXT5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := encodePAA(t, encoderTestImage(8, 8, true), &EncodeOptions{
				Type:            tt.storageType,
				GenerateMipmaps: ptrBool(false),
			})
			copy(data[:2], tt.paxType.Bytes())

			p, err := DecodePAA(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("DecodePAA: %v", err)
			}

			if p.Type != tt.paxType {
				t.Fatalf("PAA type = %v, want %v", p.Type, tt.paxType)
			}

			if _, err := p.MipMaps[0].Image(); !errors.Is(err, ErrUnsupportedPixelFmt) {
				t.Fatalf("MipMap.Image() error = %v, want ErrUnsupportedPixelFmt", err)
			}

			if _, err := Decode(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedPixelFmt) {
				t.Fatalf("Decode() error = %v, want ErrUnsupportedPixelFmt", err)
			}

			if _, err := NewDecoder().Decode(bytes.NewReader(data)); !errors.Is(err, ErrUnsupportedPixelFmt) {
				t.Fatalf("Decoder.Decode() error = %v, want ErrUnsupportedPixelFmt", err)
			}

			if _, err := p.ToDDS(); !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("ToDDS() error = %v, want ErrUnsupportedFormat", err)
			}

			if _, err := p.ToKTX(); !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("ToKTX() error = %v, want ErrUnsupportedFormat", err)
			}
		})
	}
}

// TestDirectExportAllowsMipPayloadAbovePAALimit verifies export accepts an unpacked DXT mip
// whose raw data exceeds the 24-bit PAA stored-payload limit.
func TestDirectExportAllowsMipPayloadAbovePAALimit(t *testing.T) {
	const size = 4096

	data := make([]byte, expectedMipSize(PaxDXT5, size, size))
	if len(data) <= 0xFFFFFF {
		t.Fatalf("test mip payload size = %d, want greater than 0xFFFFFF", len(data))
	}

	p := &PAA{
		Type: PaxDXT5,
		MipMaps: []*MipMap{
			{
				Type:   PaxDXT5,
				Width:  size,
				Height: size,
				Data:   data,
			},
		},
	}

	dds, err := p.ToDDS()
	if err != nil {
		t.Fatalf("ToDDS: %v", err)
	}

	if len(dds.Faces) != 1 || len(dds.Faces[0].Mipmaps) != 1 {
		t.Fatalf("DDS mip shape = %d faces, want 1 face with 1 mip", len(dds.Faces))
	}

	if len(dds.Faces[0].Mipmaps[0]) != len(data) {
		t.Fatalf("DDS mip payload size = %d, want %d", len(dds.Faces[0].Mipmaps[0]), len(data))
	}

	ktx, err := p.ToKTX()
	if err != nil {
		t.Fatalf("ToKTX: %v", err)
	}

	if len(ktx.Faces) != 1 || len(ktx.Faces[0].Mipmaps) != 1 {
		t.Fatalf("KTX mip shape = %d faces, want 1 face with 1 mip", len(ktx.Faces))
	}

	if len(ktx.Faces[0].Mipmaps[0]) != len(data) {
		t.Fatalf("KTX mip payload size = %d, want %d", len(ktx.Faces[0].Mipmaps[0]), len(data))
	}
}

// TestCompressDirectMipPropagatesLZOFailure preserves errors from the compressor.
func TestCompressDirectMipPropagatesLZOFailure(t *testing.T) {
	wantErr := errors.New("injected LZO failure")
	called := false
	compressed, useLZO, err := compressDirectMip(
		make([]byte, 16),
		&EncodeOptions{LZOLevel: 9},
		func(_, _ []byte, opts *lzo.CompressOptions) ([]byte, error) {
			called = true

			if opts == nil || opts.Level != 9 {
				t.Fatalf("LZO options = %v, want level 9", opts)
			}

			return nil, wantErr
		},
	)

	if !called {
		t.Fatal("LZO compressor was not called")
	}

	if !errors.Is(err, wantErr) {
		t.Fatalf("compression error = %v, want injected LZO failure", err)
	}

	if compressed != nil || useLZO {
		t.Fatalf("compression result = (%d bytes, useLZO=%t), want no result", len(compressed), useLZO)
	}
}

// TestDirectDDSKTXRoundTripCanonicalDXTMipChains preserves compressed mip payloads.
func TestDirectDDSKTXRoundTripCanonicalDXTMipChains(t *testing.T) {
	tests := []struct {
		name   string
		pax    PaxType
		format bcn.Format
	}{
		{name: "DXT1", pax: PaxDXT1, format: bcn.FormatDXT1},
		{name: "DXT3", pax: PaxDXT3, format: bcn.FormatDXT3},
		{name: "DXT5", pax: PaxDXT5, format: bcn.FormatDXT5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mipmaps := make([][]byte, 0, 4)
			width, height := 8, 8

			for range 4 {
				mipmaps = append(
					mipmaps,
					bytes.Repeat([]byte{byte(width + height)}, expectedMipSize(tt.pax, width, height)),
				)
				width = max(1, width/2)
				height = max(1, height/2)
			}

			for _, container := range []string{"DDS", "KTX"} {
				t.Run(container, func(t *testing.T) {
					var encoded bytes.Buffer

					switch container {
					case "DDS":
						in := &bcn.DDS{Format: tt.format, Width: 8, Height: 8, Faces: []bcn.Face{{Mipmaps: mipmaps}}}
						if err := EncodeFromDDS(&encoded, in, nil); err != nil {
							t.Fatalf("EncodeFromDDS: %v", err)
						}

					case "KTX":
						in := &bcn.KTX{Format: tt.format, Width: 8, Height: 8, Faces: []bcn.Face{{Mipmaps: mipmaps}}}
						if err := EncodeFromKTX(&encoded, in, nil); err != nil {
							t.Fatalf("EncodeFromKTX: %v", err)
						}
					}

					paa, err := DecodePAA(bytes.NewReader(encoded.Bytes()))
					if err != nil {
						t.Fatalf("DecodePAA: %v", err)
					}

					if len(paa.MipMaps) != len(mipmaps) {
						t.Fatalf("decoded mip count = %d, want %d", len(paa.MipMaps), len(mipmaps))
					}

					var exported [][]byte

					if container == "DDS" {
						out, err := paa.ToDDS()
						if err != nil {
							t.Fatalf("ToDDS: %v", err)
						}

						exported = out.Faces[0].Mipmaps
					} else {
						out, err := paa.ToKTX()
						if err != nil {
							t.Fatalf("ToKTX: %v", err)
						}

						exported = out.Faces[0].Mipmaps
					}

					for i := range mipmaps {
						if !bytes.Equal(exported[i], mipmaps[i]) {
							t.Fatalf("mipmap[%d] payload changed in direct round-trip", i)
						}
					}
				})
			}
		})
	}
}
