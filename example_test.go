// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"

	"github.com/woozymasta/paa"
	_ "github.com/woozymasta/paa/img"
	"github.com/woozymasta/paa/texconfig"
)

// ExampleEncode shows PAA encoding and standard image decoding.
func ExampleEncode() {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))

	var encoded bytes.Buffer

	if err := paa.Encode(&encoded, img); err != nil {
		panic(err)
	}

	decoded, _, err := image.Decode(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		panic(err)
	}

	bounds := decoded.Bounds()
	fmt.Printf("decoded texture: %dx%d\n", bounds.Dx(), bounds.Dy())

	// Output:
	// decoded texture: 4x4
}

// ExampleDecodePAA shows reading the complete texture structure.
func ExampleDecodePAA() {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	noMips := false

	var encoded bytes.Buffer

	if err := paa.EncodeWithOptions(&encoded, img, &paa.EncodeOptions{
		Type:            paa.PaxARGB8,
		GenerateMipmaps: &noMips,
	}); err != nil {
		panic(err)
	}

	texture, err := paa.DecodePAA(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		panic(err)
	}

	fmt.Println(len(texture.MipMaps))

	// Output:
	// 1
}

// ExampleEncodeWithTexConfig shows filename-based format selection.
func ExampleEncodeWithTexConfig() {
	cfg, err := texconfig.DefaultTexConvertConfig()
	if err != nil {
		panic(err)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(1, 1, color.NRGBA{R: 255, G: 128, B: 64, A: 255})

	var encoded bytes.Buffer

	if err := paa.EncodeWithTexConfig(&encoded, img, "vehicle_co.paa", cfg); err != nil {
		panic(err)
	}

	fmt.Println(encoded.Len() > 0)

	// Output:
	// true
}

// ExampleDecodeToDDS shows converting a PAA stream to DDS metadata and blocks.
func ExampleDecodeToDDS() {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	noMips := false

	var encoded bytes.Buffer

	if err := paa.EncodeWithOptions(&encoded, img, &paa.EncodeOptions{
		Type:            paa.PaxARGB8,
		GenerateMipmaps: &noMips,
	}); err != nil {
		panic(err)
	}

	dds, err := paa.DecodeToDDS(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s %dx%d\n", dds.Format, dds.Width, dds.Height)

	// Output:
	// BGRA8 4x4
}

// ExampleEncoder_Encode shows reusing an encoder for multiple images.
func ExampleEncoder_Encode() {
	encoder := paa.NewEncoder()

	for _, size := range []int{4, 8} {
		img := image.NewNRGBA(image.Rect(0, 0, size, size))

		var encoded bytes.Buffer

		if err := encoder.Encode(&encoded, img); err != nil {
			panic(err)
		}

		fmt.Println(encoded.Len() > 0)
	}

	// Output:
	// true
	// true
}

// ExampleDecodeMetadataHeaders shows reading mip headers without decoding pixels.
func ExampleDecodeMetadataHeaders() {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 8))

	var encoded bytes.Buffer

	if err := paa.Encode(&encoded, img); err != nil {
		panic(err)
	}

	headers, err := paa.DecodeMetadataHeaders(bytes.NewReader(encoded.Bytes()))
	if err != nil {
		panic(err)
	}

	base := headers.MipHeaders[0]
	fmt.Printf("base mip: %dx%d\n", base.Width, base.Height)

	// Output:
	// base mip: 16x8
}
