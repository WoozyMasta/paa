// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import "errors"

// PAA decode/encode errors. Use errors.Is to check.
var (
	// ErrNilPAA is returned when PAA pointer is nil.
	ErrNilPAA = errors.New("paa: nil PAA")
	// ErrNoMipmaps is returned when no mipmaps are found in the PAA file.
	ErrNoMipmaps = errors.New("paa: no mipmaps found")
	// ErrNilMipMap is returned when a PAA mip chain contains a nil mipmap.
	ErrNilMipMap = errors.New("paa: nil mipmap")
	// ErrInvalidMagic is returned when the magic/format is invalid.
	ErrInvalidMagic = errors.New("paa: invalid magic/format")
	// ErrMissingSFFO is returned when the SFFO tag is missing.
	ErrMissingSFFO = errors.New("paa: missing SFFO tag")
	// ErrInvalidSFFO is returned when the SFFO offset table has an invalid size.
	ErrInvalidSFFO = errors.New("paa: invalid SFFO offset table")
	// ErrInsufficientData is returned when there is not enough data for ARGB8.
	ErrInsufficientData = errors.New("paa: not enough data for ARGB8")
	// ErrUnsupportedPixelFmt is returned when the pixel format is unsupported for decode.
	ErrUnsupportedPixelFmt = errors.New("paa: unsupported pixel format for decode")
	// ErrUnsupportedFormat is returned when the format is unsupported for conversion.
	ErrUnsupportedFormat = errors.New("paa: unsupported format for conversion")
	// ErrLZODecompress is returned when LZO decompression failed.
	ErrLZODecompress = errors.New("paa: LZO decompression failed")
	// ErrLZOTrailingInput is returned when LZO decoder did not consume full compressed payload.
	ErrLZOTrailingInput = errors.New("paa: LZO payload has trailing input")
	// ErrLZSSDecompress is returned when LZSS decompression failed.
	ErrLZSSDecompress = errors.New("paa: LZSS decompression failed")
	// ErrDXTDecode is returned when DXT decode failed.
	ErrDXTDecode = errors.New("paa: DXT decode failed")
	// ErrInvalidDimensions is returned when mip dimensions are zero or outside the supported PAA range.
	ErrInvalidDimensions = errors.New("paa: dimensions exceed PAA uint16 range (0-65535)")
	// ErrMipDataTooLarge is returned when one mip payload exceeds 24-bit size field capacity.
	ErrMipDataTooLarge = errors.New("paa: mip payload exceeds 24-bit size field")
	// ErrTooManyMipmaps is returned when a mip chain exceeds the SFFO offset table.
	ErrTooManyMipmaps = errors.New("paa: too many mipmaps")
	// ErrTagSizeExceedsInput is returned when a GGAT tag (or its payload)
	// claims more bytes than remain in the stream.
	ErrTagSizeExceedsInput = errors.New("paa: tag size exceeds remaining input")
	// ErrInputTooLarge is returned when the PAA input exceeds the safety limit.
	ErrInputTooLarge = errors.New("paa: input exceeds safety limit")
	// ErrTagTooLarge is returned when a GGAT tag exceeds the safety limit.
	ErrTagTooLarge = errors.New("paa: tag exceeds safety limit")
	// ErrTooManyTags is returned when a PAA contains more GGAT tags than supported.
	ErrTooManyTags = errors.New("paa: too many GGAT tags")
	// ErrImageTooLarge is returned when a mip's decoded size exceeds the safety limit.
	ErrImageTooLarge = errors.New("paa: mip decoded size exceeds limit")
)
