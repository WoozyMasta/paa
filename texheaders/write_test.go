// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// errorWriter returns a configured error for every write.
type errorWriter struct {
	err error // err is the failure returned to the encoder.
}

// shortWriter reports a short write without an error.
type shortWriter struct{}

// Write implements io.Writer and reports a short write without an error.
func (shortWriter) Write(p []byte) (int, error) {
	return max(0, len(p)-1), nil
}

// Write implements io.Writer and returns the configured error.
func (w errorWriter) Write([]byte) (int, error) {
	return 0, w.err
}

// TestReadWriteRead_RoundTripModel verifies a decoded model survives write and read unchanged.
func TestReadWriteRead_RoundTripModel(t *testing.T) {
	t.Parallel()

	in, err := ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	var out bytes.Buffer

	if err = Write(&out, in); err != nil {
		t.Fatalf("Write(roundtrip) error: %v", err)
	}

	got, err := Read(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatalf("Read(roundtrip bytes) error: %v", err)
	}

	if !reflect.DeepEqual(in, got) {
		t.Fatalf("roundtrip model mismatch")
	}
}

// TestReadWrite_BytesEqualFixture checks encoding reproduces the fixture bytes exactly.
func TestReadWrite_BytesEqualFixture(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	in, err := Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("Read(fixture bytes) error: %v", err)
	}

	var out bytes.Buffer

	if err = Write(&out, in); err != nil {
		t.Fatalf("Write(bytes parity) error: %v", err)
	}

	if !bytes.Equal(raw, out.Bytes()) {
		t.Fatalf("encoded bytes differ from fixture: got=%d want=%d", out.Len(), len(raw))
	}
}

// TestWritePreservesUnknownOpaqueValues preserves fields without verified semantics.
func TestWritePreservesUnknownOpaqueValues(t *testing.T) {
	t.Parallel()

	file, err := ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(fixture) error: %v", err)
	}

	entry := &file.Textures[0]
	entry.PAAFile = `Mixed\Path.PAA`
	entry.MipMapCount = 0xDEADBEEF
	entry.PaxFormat = 0xFEDCBA98
	entry.PaxSuffixType = 0x87654321
	entry.MipMaps[0].AlwaysZero = 7
	entry.MipMaps[0].AlwaysThree = 9
	entry.MipMaps[0].PaxFormat = 0xFE

	var output bytes.Buffer

	if err = Write(&output, file); err != nil {
		t.Fatalf("Write(unknown values) error: %v", err)
	}

	got, err := Read(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatalf("Read(unknown values) error: %v", err)
	}

	if !reflect.DeepEqual(file, got) {
		t.Fatal("binary round trip changed unknown values")
	}
}

// TestWritePreflightRejectsInvalidModelsBeforeOutput checks structural model errors are atomic.
func TestWritePreflightRejectsInvalidModelsBeforeOutput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		file *File
		want error
	}{
		{name: "nil", want: ErrNilFile},
		{name: "magic", file: &File{Magic: "BAD!"}, want: ErrInvalidMagic},
		{name: "version", file: &File{Version: SupportedVersion + 1}, want: ErrUnsupportedVersion},
		{
			name: "mipmap count",
			file: &File{Textures: []TextureEntry{{MipMapCountCopy: 1}}},
			want: ErrValidation,
		},
		{
			name: "embedded NUL",
			file: &File{Textures: []TextureEntry{{PAAFile: "bad\x00path"}}},
			want: ErrInvalidASCIIZ,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer

			err := Write(&out, tt.file)

			if !errors.Is(err, tt.want) {
				t.Fatalf("Write() error = %v, want %v", err, tt.want)
			}

			if out.Len() != 0 {
				t.Fatalf("Write() wrote %d bytes before rejecting model", out.Len())
			}
		})
	}
}

// TestWritePropagatesShortWrites checks writers that violate the full-write contract.
func TestWritePropagatesShortWrites(t *testing.T) {
	t.Parallel()

	err := Write(shortWriter{}, &File{})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("Write(short writer) error = %v, want %v", err, io.ErrShortWrite)
	}
}

// TestWritePropagatesWriterErrors checks underlying writer errors remain identifiable.
func TestWritePropagatesWriterErrors(t *testing.T) {
	t.Parallel()

	want := errors.New("writer failed")
	err := Write(errorWriter{err: want}, &File{})

	if !errors.Is(err, want) {
		t.Fatalf("Write(error writer) error = %v, want %v", err, want)
	}
}

// TestWriteFilePreservesDestinationOnInvalidModel verifies preflight precedes publication.
func TestWriteFilePreservesDestinationOnInvalidModel(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "texHeaders.bin")
	want := []byte("existing destination")

	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatalf("WriteFile(existing destination) error: %v", err)
	}

	err := WriteFile(path, &File{Textures: []TextureEntry{{PAAFile: "bad\x00path"}}})
	if !errors.Is(err, ErrInvalidASCIIZ) {
		t.Fatalf("WriteFile(invalid model) error = %v, want %v", err, ErrInvalidASCIIZ)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(destination) error: %v", err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf("destination changed: got %q, want %q", got, want)
	}
}

// TestWriteFileReplacesDestination verifies same-directory temporary publication.
func TestWriteFileReplacesDestination(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "texHeaders.bin")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatalf("WriteFile(old destination) error: %v", err)
	}

	if err := WriteFile(path, &File{}); err != nil {
		t.Fatalf("WriteFile(replace destination) error: %v", err)
	}

	got, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(replaced destination) error: %v", err)
	}

	if got.Magic != FileMagic || got.Version != SupportedVersion {
		t.Fatalf("replaced file header = %q v%d", got.Magic, got.Version)
	}
}
