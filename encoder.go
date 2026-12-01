// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import (
	"image"
	"io"
)

// mipBlock holds one encoded mip level's payload and dimensions.
type mipBlock struct {
	data  []byte
	w, h  int
	useLZ bool
}

// Encoder encodes images to PAA while reusing its internal buffers across calls,
// which avoids most per-image allocations in batch pipelines
// (e.g. converting many TGA/PNG files).
// Buffers grow to fit the largest image seen and are reused for smaller ones,
// so the steady-state allocation count drops to near zero.
// Input-image references are dropped when each encode call returns;
// generated mip buffers remain available for reuse.
//
// An Encoder is NOT safe for concurrent use; create one per worker goroutine
// (combine with BCn Workers=1 for the best batch throughput).
// The zero value is ready to use; NewEncoder is provided for clarity.
type Encoder struct {
	mipPool   []*image.NRGBA // reusable mip chain; index 0 temporarily aliases the encode input
	mipImages []image.Image  // temporary view of selected mip levels, cleared after each encode
	transform *image.NRGBA   // reusable per-mip normal-map/channel transform
	dxtBuf    []byte         // transient per-mip BCn output, reused each mip
	rawBuf    []byte         // reusable encoded pixel data for non-DXT mip levels
	payloads  [][]byte       // per-mip retained payloads (LZO/raw), reused across calls
	mips      []mipBlock     // reusable per-mip metadata
}

// NewEncoder returns a ready-to-use Encoder.
func NewEncoder() *Encoder {
	return &Encoder{}
}

// Reset releases all buffers retained by e. The zero value remains ready to use.
// Reset is not safe to call concurrently with other Encoder methods.
func (e *Encoder) Reset() {
	*e = Encoder{}
}

// Encode writes img as PAA using the package-level Encode defaults,
// including automatic format selection and mipmap generation.
func (e *Encoder) Encode(w io.Writer, img image.Image) error {
	return e.encodeWithOptions(w, img, nil, nil)
}

// EncodeWithOptions writes img as PAA using opts.
// See the package-level EncodeWithOptions for details.
func (e *Encoder) EncodeWithOptions(w io.Writer, img image.Image, opts *EncodeOptions) error {
	return e.encodeWithOptions(w, img, opts, nil)
}

// EncodeWithOptionsAndMetadataHeaders writes img as PAA
// and returns compact metadata headers collected during the same encode pass.
func (e *Encoder) EncodeWithOptionsAndMetadataHeaders(
	w io.Writer,
	img image.Image,
	opts *EncodeOptions,
) (*MetadataHeaders, error) {
	meta := &MetadataHeaders{}
	if err := e.encodeWithOptions(w, img, opts, meta); err != nil {
		return nil, err
	}

	return meta, nil
}

// payload returns the reusable retained-payload buffer for mip level i,
// growing the backing slice as needed.
func (e *Encoder) payload(i int) []byte {
	for i >= len(e.payloads) {
		e.payloads = append(e.payloads, nil)
	}

	return e.payloads[i]
}
