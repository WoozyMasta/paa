// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package paa

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

// ggatEntry describes a GGAT tag header for synthetic PAA streams.
type ggatEntry struct {
	name string
	size uint32
}

// sizedReadSeeker simulates a reader with a logical size without allocating its contents.
type sizedReadSeeker struct {
	pos  int64
	size int64
}

// TestReadAllLimited checks input reads stop at the configured byte limit.
func TestReadAllLimited(t *testing.T) {
	data, err := readAllLimited(bytes.NewReader([]byte("1234")), 4)
	if err != nil {
		t.Fatalf("readAllLimited at limit: %v", err)
	}

	if string(data) != "1234" {
		t.Fatalf("data = %q, want %q", data, "1234")
	}

	_, err = readAllLimited(bytes.NewReader([]byte("12345")), 4)
	if !errors.Is(err, ErrInputTooLarge) {
		t.Fatalf("readAllLimited over limit error = %v, want ErrInputTooLarge", err)
	}
}

// TestEnsureSeekerRejectsOversizedInput rejects readers beyond the stream budget.
func TestEnsureSeekerRejectsOversizedInput(t *testing.T) {
	_, _, err := ensureSeeker(&sizedReadSeeker{size: maxPAAInputBytes + 1})
	if !errors.Is(err, ErrInputTooLarge) {
		t.Fatalf("ensureSeeker error = %v, want ErrInputTooLarge", err)
	}
}

// TestRemainingBytesUsesKnownReaderBounds checks lengths without moving the reader.
func TestRemainingBytesUsesKnownReaderBounds(t *testing.T) {
	t.Run("bytes.Reader", func(t *testing.T) {
		reader := bytes.NewReader([]byte("abcdef"))
		if _, err := reader.Seek(2, io.SeekStart); err != nil {
			t.Fatal(err)
		}

		remaining, known := remainingBytes(reader)
		if !known || remaining != 4 {
			t.Fatalf("remainingBytes() = (%d, %t), want (4, true)", remaining, known)
		}

		position, err := reader.Seek(0, io.SeekCurrent)
		if err != nil {
			t.Fatal(err)
		}

		if position != 2 {
			t.Fatalf("reader position = %d, want 2", position)
		}
	})
}

// TestDecodeRejectsOversizedGGATTag checks tag payload limits across decode paths.
func TestDecodeRejectsOversizedGGATTag(t *testing.T) {
	data := paaWithGGATs([]ggatEntry{{name: "LARG", size: maxGGATTagBytes + 1}})

	dec := NewDecoder()
	tests := []struct {
		name string
		fn   func() error
	}{
		{
			name: "Decode",
			fn:   func() error { _, err := Decode(bytes.NewReader(data)); return err },
		},
		{
			name: "Decoder",
			fn:   func() error { _, err := dec.Decode(bytes.NewReader(data)); return err },
		},
		{
			name: "DecodePAA",
			fn:   func() error { _, err := DecodePAA(bytes.NewReader(data)); return err },
		},
		{
			name: "Metadata",
			fn:   func() error { _, err := DecodeMetadata(bytes.NewReader(data)); return err },
		},
		{
			name: "MetadataHeaders",
			fn:   func() error { _, err := DecodeMetadataHeaders(bytes.NewReader(data)); return err },
		},
		{
			name: "DecoderMetadataHeaders",
			fn:   func() error { _, err := dec.DecodeMetadataHeaders(bytes.NewReader(data)); return err },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.fn(); !errors.Is(err, ErrTagTooLarge) {
				t.Fatalf("error = %v, want ErrTagTooLarge", err)
			}
		})
	}
}

// TestDecodeRejectsTooManyGGATTags checks the maximum tag count.
func TestDecodeRejectsTooManyGGATTags(t *testing.T) {
	tags := make([]ggatEntry, maxGGATTags+1)
	for i := range tags {
		tags[i].name = "JUNK"
	}

	_, err := DecodePAA(bytes.NewReader(paaWithGGATs(tags)))
	if !errors.Is(err, ErrTooManyTags) {
		t.Fatalf("DecodePAA error = %v, want ErrTooManyTags", err)
	}
}

// TestReadMipMapWithLimitRejectsBeforePayloadAllocation checks early size validation.
func TestReadMipMapWithLimitRejectsBeforePayloadAllocation(t *testing.T) {
	var data [7]byte

	binary.LittleEndian.PutUint16(data[0:2], 2)
	binary.LittleEndian.PutUint16(data[2:4], 2)

	data[4], data[5], data[6] = 16, 0, 0

	_, err := readMipMapWithLimit(bytes.NewReader(data[:]), PaxARGB8, 15)
	if !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("readMipMapWithLimit error = %v, want ErrImageTooLarge", err)
	}
}

// TestDecodeRejectsZeroWidthAfterLZOMask ensures invalid dimensions fail before payload allocation.
func TestDecodeRejectsZeroWidthAfterLZOMask(t *testing.T) {
	var sffo [maxSFFOBytes]byte

	const mipOffset = 2 + 12 + maxSFFOBytes + 4

	binary.LittleEndian.PutUint32(sffo[:4], uint32(mipOffset))

	data := paaWithSFFO(sffo[:])

	var mip [8]byte

	binary.LittleEndian.PutUint16(mip[:2], 0x8000)
	binary.LittleEndian.PutUint16(mip[2:4], 4)

	mip[4] = 1
	data = append(data, mip[:]...)

	if _, err := DecodeConfig(bytes.NewReader(data)); !errors.Is(err, ErrInvalidDimensions) {
		t.Fatalf("DecodeConfig error = %v, want %v", err, ErrInvalidDimensions)
	}

	if _, err := Decode(bytes.NewReader(data)); !errors.Is(err, ErrInvalidDimensions) {
		t.Fatalf("Decode error = %v, want %v", err, ErrInvalidDimensions)
	}

	dec := NewDecoder()
	if _, err := dec.Decode(bytes.NewReader(data)); !errors.Is(err, ErrInvalidDimensions) {
		t.Fatalf("Decoder.Decode error = %v, want %v", err, ErrInvalidDimensions)
	}

	if len(dec.payload) != 0 || len(dec.raw) != 0 {
		t.Fatalf(
			"decoder buffers allocated before rejecting dimensions: payload=%d raw=%d",
			len(dec.payload), len(dec.raw),
		)
	}
}

// TestReadFirstMipTags checks the optimized first-mip tag parser.
func TestReadFirstMipTags(t *testing.T) {
	var sffo [64]byte

	binary.LittleEndian.PutUint32(sffo[0:4], 96)
	binary.LittleEndian.PutUint32(sffo[4:8], 128)

	var data bytes.Buffer

	writeGGAT := func(name string, payload []byte) {
		data.WriteString("GGAT")
		data.WriteString(name)

		var size [4]byte

		//nolint:gosec // G115: fixture payload is bounded.
		binary.LittleEndian.PutUint32(size[:], uint32(len(payload)))
		data.Write(size[:])
		data.Write(payload)
	}
	writeGGAT("ZIWS", []byte{0x05, 0x04, 0x02, 0x03})
	writeGGAT("JUNK", []byte{1, 2, 3})
	writeGGAT("SFFO", sffo[:])
	data.Write([]byte{0, 0, 0, 0})

	tags, err := readFirstMipTags(bytes.NewReader(data.Bytes()))
	if err != nil {
		t.Fatalf("readFirstMipTags: %v", err)
	}

	if !tags.hasSwizzle || tags.swizzle != [4]byte{0x05, 0x04, 0x02, 0x03} {
		t.Fatalf("ZIWS = %v, has=%v", tags.swizzle, tags.hasSwizzle)
	}

	if tags.offsetCount != 2 || tags.offsets[0] != 96 || tags.offsets[1] != 128 {
		t.Fatalf("SFFO offsets = %v, count=%d", tags.offsets, tags.offsetCount)
	}
}

// TestSFFOParsersEnforceCanonicalSize checks the common 16-entry SFFO limit.
func TestSFFOParsersEnforceCanonicalSize(t *testing.T) {
	var validSFFO [maxSFFOBytes]byte

	for i := range maxSFFOOffsets {
		binary.LittleEndian.PutUint32(validSFFO[i*4:], uint32(128+i*4))
	}

	validData := paaWithSFFO(validSFFO[:])

	tags, err := readFirstMipTags(bytes.NewReader(validData[2:]))
	if err != nil {
		t.Fatalf("readFirstMipTags with 16 offsets: %v", err)
	}

	if tags.offsetCount != maxSFFOOffsets {
		t.Fatalf("offset count = %d, want %d", tags.offsetCount, maxSFFOOffsets)
	}

	invalidCases := []struct {
		name string
		data []byte
		want error
	}{
		{name: "oversized", data: make([]byte, maxSFFOBytes+4), want: ErrTagTooLarge},
		{name: "misaligned", data: make([]byte, maxSFFOBytes-1), want: ErrInvalidSFFO},
	}
	for _, tt := range invalidCases {
		t.Run(tt.name, func(t *testing.T) {
			data := paaWithSFFO(tt.data)
			if _, err := readFirstMipTags(bytes.NewReader(data[2:])); !errors.Is(err, tt.want) {
				t.Fatalf("readFirstMipTags error = %v, want %v", err, tt.want)
			}

			if _, err := DecodeMetadata(bytes.NewReader(data)); !errors.Is(err, tt.want) {
				t.Fatalf("DecodeMetadata error = %v, want %v", err, tt.want)
			}

			if _, err := DecodeMetadataHeaders(bytes.NewReader(data)); !errors.Is(err, tt.want) {
				t.Fatalf("DecodeMetadataHeaders error = %v, want %v", err, tt.want)
			}

			if _, err := Decode(bytes.NewReader(data)); !errors.Is(err, tt.want) {
				t.Fatalf("Decode error = %v, want %v", err, tt.want)
			}

			dec := NewDecoder()
			if _, err := dec.DecodeMetadataHeaders(bytes.NewReader(data)); !errors.Is(err, tt.want) {
				t.Fatalf("Decoder.DecodeMetadataHeaders error = %v, want %v", err, tt.want)
			}

			if cap(dec.sffo) > maxSFFOBytes || len(dec.sffo) != 0 {
				t.Fatalf("reusable SFFO buffer grew before rejection: len=%d cap=%d", len(dec.sffo), cap(dec.sffo))
			}
		})
	}
}

// Read returns zero-filled bytes up to the reader's logical end.
func (r *sizedReadSeeker) Read([]byte) (int, error) {
	return 0, io.EOF
}

// Seek updates the logical offset while enforcing the supported seek origins.
func (r *sizedReadSeeker) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		r.pos = offset

	case io.SeekCurrent:
		r.pos += offset

	case io.SeekEnd:
		r.pos = r.size + offset

	default:
		return 0, errors.New("invalid whence")
	}

	return r.pos, nil
}

// paaWithGGATs builds a PAA header from GGAT tag names and declared sizes.
func paaWithGGATs(tags []ggatEntry) []byte {
	var out bytes.Buffer

	out.Write(PaxDXT1.Bytes())

	for _, tag := range tags {
		out.WriteString("GGAT")
		out.WriteString(tag.name)

		var size [4]byte

		binary.LittleEndian.PutUint32(size[:], tag.size)
		out.Write(size[:])
	}

	out.Write([]byte{0, 0, 0, 0})

	return out.Bytes()
}

// paaWithSFFO builds a minimal PAA header with one SFFO tag for parser tests.
func paaWithSFFO(payload []byte) []byte {
	var out bytes.Buffer

	out.Write(PaxDXT1.Bytes())
	out.WriteString("GGAT")
	out.WriteString("SFFO")

	var size [4]byte

	//nolint:gosec // G115: fixture payload is bounded.
	binary.LittleEndian.PutUint32(size[:], uint32(len(payload)))
	out.Write(size[:])
	out.Write(payload)
	out.Write([]byte{0, 0, 0, 0})

	return out.Bytes()
}
