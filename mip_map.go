// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"runtime"

	"github.com/woozymasta/bcn"
	"github.com/woozymasta/lzo"
	"github.com/woozymasta/lzss"
)

// defaultDecodeWorkers caps the BCn decode worker count when the caller does not set one.
// PAA decode is dominated by the serial LZO step,
// so beyond ~4 workers the block-decode parallelism is outweighed by worker-pool overhead
// and decode gets slower; 4 is the measured sweet spot on many-core CPUs.
const defaultDecodeWorkers = 4

// MipMap holds one mip level: dimensions and raw decoded pixel/block data.
type MipMap struct {
	Data   []byte  // Raw decoded pixel/block data.
	Type   PaxType // Type is the PaxType of the mipmap.
	Width  uint16  // Width is the width of the mipmap.
	Height uint16  // Height is the height of the mipmap.
}

// resolveDecodeBCnOptions returns the BCn decode options to use,
// applying the default worker cap (min(GOMAXPROCS, defaultDecodeWorkers))
// when the caller did not request a specific worker count.
// An explicit non-zero Workers is respected.
func resolveDecodeBCnOptions(opts *DecodeOptions) *bcn.DecodeOptions {
	if opts != nil && opts.BCn != nil && opts.BCn.Workers != 0 {
		return opts.BCn
	}

	workers := min(runtime.GOMAXPROCS(0), defaultDecodeWorkers)

	out := bcn.DecodeOptions{Workers: workers}
	if opts != nil && opts.BCn != nil {
		out = *opts.BCn
		out.Workers = workers
	}

	return &out
}

// readMipMap reads one mipmap from r at the current position.
// Format: width (2), height (2), size (3 bytes LE), data (size bytes).
// For Arma2+ DXT, the top bit of width indicates LZO compression; it is masked for dimensions.
// Returns (nil, nil) for the dummy mip (width==0 && height==0).
func readMipMap(r io.Reader, paxType PaxType) (*MipMap, error) {
	return readMipMapWithLimit(r, paxType, maxDecodedMipBytes)
}

// readMipMapWithLimit reads one mipmap while bounding its decoded payload size.
func readMipMapWithLimit(r io.Reader, paxType PaxType, rawLimit int) (*MipMap, error) {
	var w, h uint16

	if err := binary.Read(r, binary.LittleEndian, &w); err != nil {
		return nil, err
	}

	if err := binary.Read(r, binary.LittleEndian, &h); err != nil {
		return nil, err
	}

	if w == 0 && h == 0 {
		return nil, nil
	}

	// Arma2+ LZO: for DXT only, top bit of width is compression flag.
	lzoFlag := isDXT(paxType) && (w&0x8000) != 0
	width := w

	if lzoFlag {
		width = w & 0x7FFF
	}

	height := h
	if err := validateMipDimensions(paxType, int(width), int(height)); err != nil {
		return nil, err
	}

	if err := checkMipBudget(int(width), int(height)); err != nil {
		return nil, err
	}

	var sizeBuf [3]byte

	if _, err := io.ReadFull(r, sizeBuf[:]); err != nil {
		return nil, err
	}

	storedSize := int(sizeBuf[0]) | int(sizeBuf[1])<<8 | int(sizeBuf[2])<<16
	expectedRaw := expectedMipSize(paxType, int(width), int(height))

	if expectedRaw < 0 {
		return nil, ErrUnsupportedPixelFmt
	}

	if expectedRaw > rawLimit {
		return nil, ErrImageTooLarge
	}

	// Reject a payload larger than the remaining stream before allocating.
	if rem, ok := remainingBytes(r); ok && int64(storedSize) > rem {
		return nil, errors.Join(ErrInsufficientData, fmt.Errorf("mip payload %d, %d remain", storedSize, rem))
	}

	payload := make([]byte, storedSize)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}

	var raw []byte

	switch {
	case isDXT(paxType):
		if !lzoFlag {
			if storedSize != expectedRaw {
				return nil, ErrInsufficientData
			}

			raw = payload

			break
		}

		lzoDst := make([]byte, expectedRaw)

		dec, nRead, err := lzo.DecompressNInto(payload, lzoDst)
		if err != nil {
			return nil, errors.Join(ErrLZODecompress, err)
		}

		if nRead != len(payload) {
			return nil, errors.Join(
				ErrLZODecompress,
				fmt.Errorf("%w: consumed %d of %d bytes", ErrLZOTrailingInput, nRead, len(payload)),
			)
		}

		if len(dec) != expectedRaw {
			return nil, errors.Join(ErrLZODecompress, fmt.Errorf("decoded %d bytes, want %d", len(dec), expectedRaw))
		}

		raw = dec

	default:
		decoded, err := decodeNonDXTMip(payload, nil, expectedRaw)
		if err != nil {
			return nil, err
		}

		raw = decoded
	}

	return &MipMap{
		Width:  width,
		Height: height,
		Data:   raw,
		Type:   paxType,
	}, nil
}

// decodeNonDXTMip decodes LZSS payloads and preserves legacy raw payloads.
func decodeNonDXTMip(payload, dst []byte, expectedRaw int) ([]byte, error) {
	legacyRaw := len(payload) == expectedRaw
	opts := lzss.SignedLenientOptions()

	if legacyRaw {
		// Equal-size payloads are ambiguous; accept LZSS only with its signed checksum verified.
		opts = &lzss.Options{Checksum: lzss.ChecksumSigned, VerifyChecksum: true}
	}

	if dst == nil {
		decoded, err := lzss.Decompress(payload, expectedRaw, opts)
		if err != nil {
			if legacyRaw {
				return payload, nil
			}

			return nil, errors.Join(ErrLZSSDecompress, err)
		}

		return decoded, nil
	}

	nRead, err := lzss.DecompressInto(dst, payload, opts)
	if err != nil {
		if legacyRaw {
			return payload, nil
		}

		return nil, errors.Join(ErrLZSSDecompress, err)
	}

	if nRead != len(payload) {
		if legacyRaw {
			return payload, nil
		}

		return nil, errors.Join(
			ErrLZSSDecompress,
			fmt.Errorf("%w: consumed %d of %d bytes", lzss.ErrTrailingData, nRead, len(payload)),
		)
	}

	return dst, nil
}

// expectedMipSize returns the expected raw byte size for this mip (decoded/encoded size).
// Returns -1 for unsupported format.
func expectedMipSize(paxType PaxType, width, height int) int {
	if width <= 0 || height <= 0 {
		return 0
	}

	switch paxType {
	case PaxDXT1:
		return ((width + 3) / 4) * ((height + 3) / 4) * 8

	case PaxDXT2, PaxDXT3, PaxDXT4, PaxDXT5:
		return ((width + 3) / 4) * ((height + 3) / 4) * 16

	case PaxARGB8:
		return width * height * 4

	case PaxARGBA5, PaxARGB4:
		return width * height * 2

	case PaxGRAYA:
		return width * height * 2

	default:
		return -1
	}
}

// Image decodes the mipmap into an image.Image (NRGBA for non-DXT, DXT decoded via bcn).
func (m *MipMap) Image() (image.Image, error) {
	return m.ImageWithOptions(nil)
}

// ImageWithOptions decodes the mipmap into an image.Image with optional BCn decode options.
func (m *MipMap) ImageWithOptions(opts *DecodeOptions) (image.Image, error) {
	if m == nil {
		return nil, ErrNilMipMap
	}

	w, h := int(m.Width), int(m.Height)
	if err := validateMipDimensions(m.Type, w, h); err != nil {
		return nil, err
	}

	if err := checkMipBudget(w, h); err != nil {
		return nil, err
	}

	expected := expectedMipSize(m.Type, w, h)
	if expected < 0 {
		return nil, ErrUnsupportedPixelFmt
	}

	if len(m.Data) != expected {
		return nil, fmt.Errorf("%w: mip payload %d, want %d", ErrInsufficientData, len(m.Data), expected)
	}

	if isDXT(m.Type) {
		bf := paxToBcnFormat(m.Type)
		if bf == bcn.FormatUnknown {
			return nil, ErrUnsupportedPixelFmt
		}

		bcnOpts := resolveDecodeBCnOptions(opts)

		img, err := bcn.DecodeImageWithOptions(m.Data, w, h, bf, bcnOpts)
		if err != nil {
			return nil, errors.Join(ErrDXTDecode, err)
		}

		return img, nil
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	if err := decodePixelFormat(m.Type, m.Data, w, h, img); err != nil {
		return nil, err
	}

	return img, nil
}

// paxToBcnFormat maps PAA pixel types to the corresponding BCn format.
func paxToBcnFormat(p PaxType) bcn.Format {
	switch p {
	case PaxDXT1:
		return bcn.FormatDXT1

	case PaxDXT3:
		return bcn.FormatDXT3

	case PaxDXT5:
		return bcn.FormatDXT5

	case PaxDXT2:
		return bcn.FormatDXT3

	case PaxDXT4:
		return bcn.FormatDXT5

	case PaxARGBA5:
		return bcn.FormatRGBA5551

	case PaxARGB8:
		return bcn.FormatBGRA8

	default:
		return bcn.FormatUnknown
	}
}
