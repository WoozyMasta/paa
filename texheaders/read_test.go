// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"testing"
)

// nonSeekReader hides the seek methods of the wrapped reader.
type nonSeekReader struct {
	io.Reader
}

// TestReadFile_Fixture verifies decoded metadata from the canonical fixture.
func TestReadFile_Fixture(t *testing.T) {
	t.Parallel()

	f, err := ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	if f.Magic != FileMagic {
		t.Fatalf("magic = %q, want %q", f.Magic, FileMagic)
	}

	if f.Version != SupportedVersion {
		t.Fatalf("version = %d, want %d", f.Version, SupportedVersion)
	}

	if len(f.Textures) != 46 {
		t.Fatalf("textures = %d, want 46", len(f.Textures))
	}

	first := f.Textures[0]
	if first.PAAFile == "" {
		t.Fatalf("first texture path is empty")
	}

	if first.MipMapCount == 0 || len(first.MipMaps) == 0 {
		t.Fatalf("first texture mipmaps are empty")
	}
}

// TestRead_InvalidMagic verifies the decoder rejects an unrecognized file signature.
func TestRead_InvalidMagic(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	raw[0] = 'X'

	_, readErr := Read(bytes.NewReader(raw))
	if !errors.Is(readErr, ErrInvalidMagic) {
		t.Fatalf("Read(invalid magic) error = %v, want %v", readErr, ErrInvalidMagic)
	}
}

// TestRead_UnsupportedVersion verifies the decoder rejects unsupported file versions.
func TestRead_UnsupportedVersion(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	// version at offsets [4:8]
	raw[4] = 2
	raw[5] = 0
	raw[6] = 0
	raw[7] = 0

	_, readErr := Read(bytes.NewReader(raw))
	if !errors.Is(readErr, ErrUnsupportedVersion) {
		t.Fatalf("Read(unsupported version) error = %v, want %v", readErr, ErrUnsupportedVersion)
	}
}

// TestRead_Truncated verifies the decoder reports an error for incomplete input.
func TestRead_Truncated(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	raw = raw[:100]

	_, readErr := Read(bytes.NewReader(raw))
	if readErr == nil {
		t.Fatalf("Read(truncated) error = nil, want non-nil")
	}
}

// TestReadRejectsExcessTextureCount rejects malicious entry counts before allocating.
func TestReadRejectsExcessTextureCount(t *testing.T) {
	t.Parallel()

	raw := []byte(FileMagic)
	raw = append(raw, 1, 0, 0, 0)
	raw = binary.LittleEndian.AppendUint32(raw, uint32(maxTextureEntries+1))

	_, err := Read(bytes.NewReader(raw))
	if !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("Read(excess texture count) error = %v, want %v", err, ErrDecodeLimit)
	}
}

// TestReadRejectsExcessMipCount rejects descriptor counts before allocating.
func TestReadRejectsExcessMipCount(t *testing.T) {
	t.Parallel()

	raw := minimalTexHeaders([]byte{0}, maxMipMapsPerTexture+1)
	_, err := Read(bytes.NewReader(raw))

	if !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("Read(excess mipmap count) error = %v, want %v", err, ErrDecodeLimit)
	}
}

// TestReadBoundsUnterminatedPath rejects a path exceeding its fixed decoding buffer.
func TestReadBoundsUnterminatedPath(t *testing.T) {
	t.Parallel()

	path := bytes.Repeat([]byte{'a'}, maxPAAPathBytes+1)
	_, err := Read(bytes.NewReader(minimalTexHeaders(path, 0)))

	if !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("Read(oversized unterminated path) error = %v, want %v", err, ErrDecodeLimit)
	}
}

// TestReadAcceptsPathAtLimit covers the maximum supported ASCIIZ payload.
func TestReadAcceptsPathAtLimit(t *testing.T) {
	t.Parallel()

	path := append(bytes.Repeat([]byte{'a'}, maxPAAPathBytes), 0)

	got, err := Read(bytes.NewReader(minimalTexHeaders(path, 0)))
	if err != nil {
		t.Fatalf("Read(maximum path) error: %v", err)
	}

	if len(got.Textures[0].PAAFile) != maxPAAPathBytes {
		t.Fatalf("path length = %d, want %d", len(got.Textures[0].PAAFile), maxPAAPathBytes)
	}
}

// TestDecodeBudgetRejectsOverLimit checks the aggregate decoded-memory boundary.
func TestDecodeBudgetRejectsOverLimit(t *testing.T) {
	t.Parallel()

	var budget decodeBudget

	if err := budget.reserve(maxDecodedBytes); err != nil {
		t.Fatalf("reserve(limit) error: %v", err)
	}

	if err := budget.reserve(1); !errors.Is(err, ErrDecodeLimit) {
		t.Fatalf("reserve(over limit) error = %v, want %v", err, ErrDecodeLimit)
	}
}

// TestReadChecksRemainingSize rejects impossible declared counts for seekable input.
func TestReadChecksRemainingSize(t *testing.T) {
	t.Parallel()

	raw := []byte(FileMagic)
	raw = append(raw, 1, 0, 0, 0)
	raw = binary.LittleEndian.AppendUint32(raw, 1)

	_, err := Read(bytes.NewReader(raw))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Read(truncated entry) error = %v, want %v", err, io.ErrUnexpectedEOF)
	}
}

// TestReadStreamingReaderDoesNotRequireSeek covers ordinary non-seekable readers.
func TestReadStreamingReaderDoesNotRequireSeek(t *testing.T) {
	t.Parallel()

	raw := []byte(FileMagic)
	raw = append(raw, 1, 0, 0, 0)
	raw = binary.LittleEndian.AppendUint32(raw, 1)

	_, err := Read(nonSeekReader{Reader: bytes.NewReader(raw)})
	if err == nil {
		t.Fatal("Read(truncated stream) error = nil, want non-nil")
	}
}

// FuzzRead verifies arbitrary inputs never panic in the decoder.
func FuzzRead(f *testing.F) {
	raw, err := os.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		f.Fatal(err)
	}

	f.Add(raw)
	f.Add([]byte(FileMagic))

	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = Read(bytes.NewReader(data))
	})
}

// minimalTexHeaders creates one entry prefix for bounded decoder tests.
func minimalTexHeaders(path []byte, mipCount uint32) []byte {
	raw := []byte(FileMagic)
	raw = append(raw, 1, 0, 0, 0)
	raw = binary.LittleEndian.AppendUint32(raw, 1)
	raw = binary.LittleEndian.AppendUint32(raw, 0)
	raw = binary.LittleEndian.AppendUint32(raw, 0)
	raw = append(raw, make([]byte, 16+8+8+4)...)
	raw = append(raw, make([]byte, 10)...)
	raw = append(raw, path...)
	raw = binary.LittleEndian.AppendUint32(raw, 0)
	raw = binary.LittleEndian.AppendUint32(raw, mipCount)
	raw = binary.LittleEndian.AppendUint32(raw, 0)

	return raw
}
