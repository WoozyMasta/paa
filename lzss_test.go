// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import (
	"bytes"
	"image"
	"testing"

	"github.com/woozymasta/lzss"
)

// TestDecodeLZSSEqualRawSize checks equal-size compressed payloads in both decoder paths.
func TestDecodeLZSSEqualRawSize(t *testing.T) {
	raw, src := lzssEqualSizeFixture(t)

	compressed, err := lzss.Compress(raw, &lzss.CompressOptions{
		Checksum:    lzss.ChecksumSigned,
		SearchLimit: 2048,
	})
	if err != nil {
		t.Fatalf("lzss.Compress: %v", err)
	}

	if len(compressed) != len(raw) {
		t.Fatalf("compressed size = %d, want raw size %d", len(compressed), len(raw))
	}

	data := encodePAA(t, src, &EncodeOptions{
		Type:            PaxARGB8,
		GenerateMipmaps: ptrBool(false),
	})
	offset := firstMipOffset(parseTagg(data))

	if offset == 0 || offset+7+len(compressed) > len(data) {
		t.Fatalf("invalid first mip offset %d", offset)
	}

	storedSize := int(data[offset+4]) | int(data[offset+5])<<8 | int(data[offset+6])<<16
	if storedSize != len(raw) {
		t.Fatalf("writer stored size = %d, want raw size %d", storedSize, len(raw))
	}

	if !bytes.Equal(data[offset+7:offset+7+storedSize], compressed) {
		t.Fatal("writer payload differs from lzss.Compress output")
	}

	decodedPAA, err := DecodePAA(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("DecodePAA: %v", err)
	}

	if !bytes.Equal(decodedPAA.MipMaps[0].Data, raw) {
		t.Fatal("DecodePAA returned compressed bytes instead of decoded pixels")
	}

	assertEqualSizeDecodePaths(t, data, src)
}

// TestDecodeLZSSEqualRawSizeKeepsLegacyRawFallback checks raw payload compatibility.
func TestDecodeLZSSEqualRawSizeKeepsLegacyRawFallback(t *testing.T) {
	_, src := lzssEqualSizeFixture(t)
	data := encodePAA(t, src, &EncodeOptions{
		Type:            PaxARGB8,
		GenerateMipmaps: ptrBool(false),
	})
	offset := firstMipOffset(parseTagg(data))

	if offset == 0 {
		t.Fatal("invalid first mip offset")
	}

	legacyRaw := make([]byte, 8*4*4)
	for i := range legacyRaw {
		legacyRaw[i] = byte((i*37 + 11) & 0xFF)
	}

	if _, err := lzss.Decompress(legacyRaw, len(legacyRaw), &lzss.Options{
		Checksum:       lzss.ChecksumSigned,
		VerifyChecksum: true,
	}); err == nil {
		t.Fatal("legacy fixture unexpectedly forms a checksummed LZSS stream")
	}

	storedSize := int(data[offset+4]) | int(data[offset+5])<<8 | int(data[offset+6])<<16
	if storedSize != len(legacyRaw) {
		t.Fatalf("stored size = %d, want %d", storedSize, len(legacyRaw))
	}

	copy(data[offset+7:offset+7+storedSize], legacyRaw)
	assertEqualSizeDecodePaths(t, data, imageFromARGB8Payload(legacyRaw))

	decodedPAA, err := DecodePAA(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("DecodePAA: %v", err)
	}

	if !bytes.Equal(decodedPAA.MipMaps[0].Data, legacyRaw) {
		t.Fatal("DecodePAA did not retain the legacy raw payload")
	}
}

// assertEqualSizeDecodePaths checks package and reusable decoders against expected pixels.
func assertEqualSizeDecodePaths(t *testing.T, data []byte, want *image.NRGBA) {
	t.Helper()

	decoders := []struct {
		name   string
		decode func() (image.Image, error)
	}{
		{
			name: "Decode",
			decode: func() (image.Image, error) {
				return Decode(bytes.NewReader(data))
			},
		},
		{
			name: "Decoder.Decode",
			decode: func() (image.Image, error) {
				return NewDecoder().Decode(bytes.NewReader(data))
			},
		},
	}

	for _, decoder := range decoders {
		t.Run(decoder.name, func(t *testing.T) {
			got, err := decoder.decode()
			if err != nil {
				t.Fatalf("decode: %v", err)
			}

			if !bytes.Equal(got.(*image.NRGBA).Pix, want.Pix) {
				t.Fatal("decoded pixels differ from expected image")
			}
		})
	}
}

// lzssEqualSizeFixture returns a BGRA payload that compresses to its original length.
func lzssEqualSizeFixture(t *testing.T) ([]byte, *image.NRGBA) {
	t.Helper()

	raw := make([]byte, 8*4*4)
	state := uint32(1)

	for i := range raw {
		state ^= state << 13
		state ^= state >> 17
		state ^= state << 5
		raw[i] = byte(state & 0xFF)
	}

	copy(raw[64:82], raw[:18])
	copy(raw[96:100], raw[30:34])

	return raw, imageFromARGB8Payload(raw)
}

// imageFromARGB8Payload converts stored BGRA bytes to an NRGBA test image.
func imageFromARGB8Payload(raw []byte) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 4))

	for i := 0; i < len(raw)-3; i += 4 {
		img.Pix[i] = raw[i+2]
		img.Pix[i+1] = raw[i+1]
		img.Pix[i+2] = raw[i]
		img.Pix[i+3] = raw[i+3]
	}

	return img
}
