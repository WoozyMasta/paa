// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// encoder is a reusable little-endian writer with shared scratch buffer.
type encoder struct {
	w    io.Writer
	strW io.StringWriter
	tmp  [8]byte
}

// WriteFile encodes texHeaders.bin into file path.
func WriteFile(path string, f *File) error {
	if err := validateForWrite(f); err != nil {
		return err
	}

	out, err := os.CreateTemp(filepath.Dir(path), ".texheaders-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary file for %q: %w", path, err)
	}

	tempPath := out.Name()
	closed := false

	defer func() {
		if !closed {
			_ = out.Close()
		}

		_ = os.Remove(tempPath)
	}()

	if err := writeValidated(out, f); err != nil {
		closeErr := out.Close()
		closed = true

		if closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close temporary file: %w", closeErr))
		}

		return fmt.Errorf("write %q: %w", path, err)
	}

	if err := out.Sync(); err != nil {
		closeErr := out.Close()
		closed = true

		if closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close temporary file: %w", closeErr))
		}

		return fmt.Errorf("sync temporary file for %q: %w", path, err)
	}

	if err := out.Close(); err != nil {
		closed = true

		return fmt.Errorf("close temporary file for %q: %w", path, err)
	}

	closed = true

	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("publish %q: %w", path, err)
	}

	return nil
}

// Write encodes texHeaders.bin into stream.
func Write(w io.Writer, f *File) error {
	if w == nil {
		return errors.New("write texheaders: nil writer")
	}

	if err := validateForWrite(f); err != nil {
		return err
	}

	return writeValidated(w, f)
}

// validateForWrite checks structural invariants before any output is written.
func validateForWrite(f *File) error {
	if f == nil {
		return ErrNilFile
	}

	if f.Magic != "" && f.Magic != FileMagic {
		return fmt.Errorf("%w: got %q", ErrInvalidMagic, f.Magic)
	}

	if f.Version != 0 && f.Version != SupportedVersion {
		return fmt.Errorf("%w: got %d", ErrUnsupportedVersion, f.Version)
	}

	if len(f.Textures) > maxTextureEntries {
		return fmt.Errorf("%w: texture count=%d limit=%d", ErrTooManyTextures, len(f.Textures), maxTextureEntries)
	}

	for i := range f.Textures {
		entry := &f.Textures[i]
		if len(entry.PAAFile) > maxPAAPathBytes {
			return fmt.Errorf(
				"%w: texture[%d] path length=%d limit=%d",
				ErrDecodeLimit,
				i,
				len(entry.PAAFile),
				maxPAAPathBytes,
			)
		}

		if strings.IndexByte(entry.PAAFile, 0) >= 0 {
			return fmt.Errorf("%w: texture[%d] path contains NUL", ErrInvalidASCIIZ, i)
		}

		if len(entry.MipMaps) > maxMipMapsPerTexture {
			return fmt.Errorf(
				"%w: texture[%d] mipmap count=%d limit=%d",
				ErrDecodeLimit,
				i,
				len(entry.MipMaps),
				maxMipMapsPerTexture,
			)
		}

		if uint64(entry.MipMapCountCopy) != uint64(len(entry.MipMaps)) {
			return fmt.Errorf(
				"%w: texture[%d] mipmap_count_copy=%d len(mipmaps)=%d",
				ErrValidation,
				i,
				entry.MipMapCountCopy,
				len(entry.MipMaps),
			)
		}
	}

	return nil
}

// writeValidated encodes a model that passed validateForWrite.
func writeValidated(w io.Writer, f *File) error {
	e := encoder{w: w}
	if sw, ok := w.(io.StringWriter); ok {
		e.strW = sw
	}

	magic := f.Magic
	if magic == "" {
		magic = FileMagic
	}

	if err := e.writeString(magic); err != nil {
		return fmt.Errorf("write magic: %w", err)
	}

	version := f.Version
	if version == 0 {
		version = SupportedVersion
	}

	if err := e.writeU32(version); err != nil {
		return fmt.Errorf("write version: %w", err)
	}

	if err := e.writeU32FromInt(len(f.Textures)); err != nil {
		return fmt.Errorf("write texture count: %w", err)
	}

	for i := range f.Textures {
		if err := e.writeTextureEntry(&f.Textures[i]); err != nil {
			return fmt.Errorf("write texture entry %d: %w", i, err)
		}
	}

	return nil
}

// writeTextureEntry encodes one texture entry.
func (e *encoder) writeTextureEntry(entry *TextureEntry) error {
	if err := e.writeU32(entry.ColorPaletteCount); err != nil {
		return fmt.Errorf("write color palette count: %w", err)
	}

	if err := e.writeU32(entry.PalettePtr); err != nil {
		return fmt.Errorf("write palette ptr: %w", err)
	}

	for i := range entry.AverageColorF {
		if err := e.writeF32(entry.AverageColorF[i]); err != nil {
			return fmt.Errorf("write average float color[%d]: %w", i, err)
		}
	}

	if err := e.writeBytes(entry.AverageColor[:]); err != nil {
		return fmt.Errorf("write average color bytes: %w", err)
	}

	if err := e.writeBytes(entry.MaxColor[:]); err != nil {
		return fmt.Errorf("write max color bytes: %w", err)
	}

	if err := e.writeU32(entry.ClampFlags); err != nil {
		return fmt.Errorf("write clamp flags: %w", err)
	}

	if err := e.writeU32(entry.TransparentColor); err != nil {
		return fmt.Errorf("write transparent color: %w", err)
	}

	if err := e.writeBool8(entry.HasMaxCtagg); err != nil {
		return fmt.Errorf("write has_max_ctagg: %w", err)
	}

	if err := e.writeBool8(entry.IsAlpha); err != nil {
		return fmt.Errorf("write is_alpha: %w", err)
	}

	if err := e.writeBool8(entry.IsTransparent); err != nil {
		return fmt.Errorf("write is_transparent: %w", err)
	}

	if err := e.writeBool8(entry.IsAlphaNonOpaque); err != nil {
		return fmt.Errorf("write is_alpha_non_opaque: %w", err)
	}

	if err := e.writeU32(entry.MipMapCount); err != nil {
		return fmt.Errorf("write mip count: %w", err)
	}

	if err := e.writeU32(entry.PaxFormat); err != nil {
		return fmt.Errorf("write pax format: %w", err)
	}

	if err := e.writeBool8(entry.LittleEndian); err != nil {
		return fmt.Errorf("write little_endian: %w", err)
	}

	if err := e.writeBool8(entry.IsPAA); err != nil {
		return fmt.Errorf("write is_paa: %w", err)
	}

	if err := e.writeASCIIZ(entry.PAAFile); err != nil {
		return fmt.Errorf("write paa path: %w", err)
	}

	if err := e.writeU32(entry.PaxSuffixType); err != nil {
		return fmt.Errorf("write pax suffix type: %w", err)
	}

	if err := e.writeU32(entry.MipMapCountCopy); err != nil {
		return fmt.Errorf("write mip count copy: %w", err)
	}

	for i := range entry.MipMaps {
		if err := e.writeMipMap(&entry.MipMaps[i]); err != nil {
			return fmt.Errorf("write mipmap %d: %w", i, err)
		}
	}

	if err := e.writeU32(entry.PaxFileSize); err != nil {
		return fmt.Errorf("write pax file size: %w", err)
	}

	return nil
}

// writeMipMap encodes one mip descriptor.
func (e *encoder) writeMipMap(m *MipMap) error {
	if err := e.writeU16(m.Width); err != nil {
		return fmt.Errorf("write width: %w", err)
	}

	if err := e.writeU16(m.Height); err != nil {
		return fmt.Errorf("write height: %w", err)
	}

	if err := e.writeU16(m.AlwaysZero); err != nil {
		return fmt.Errorf("write always zero: %w", err)
	}

	if err := e.writeU8(m.PaxFormat); err != nil {
		return fmt.Errorf("write mip pax format: %w", err)
	}

	if err := e.writeU8(m.AlwaysThree); err != nil {
		return fmt.Errorf("write always three: %w", err)
	}

	if err := e.writeU32(m.DataOffset); err != nil {
		return fmt.Errorf("write data offset: %w", err)
	}

	return nil
}

// writeASCIIZ writes zero-terminated string.
func (e *encoder) writeASCIIZ(s string) error {
	if err := e.writeString(s); err != nil {
		return err
	}

	if err := e.writeU8(0); err != nil {
		return err
	}

	return nil
}

// writeString writes plain string bytes.
func (e *encoder) writeString(s string) error {
	if e.strW != nil {
		n, err := e.strW.WriteString(s)
		if err != nil {
			return err
		}

		if n != len(s) {
			return io.ErrShortWrite
		}

		return nil
	}

	n, err := e.w.Write([]byte(s))
	if err != nil {
		return err
	}

	if n != len(s) {
		return io.ErrShortWrite
	}

	return nil
}

// writeBytes writes a complete byte slice or returns io.ErrShortWrite.
func (e *encoder) writeBytes(p []byte) error {
	n, err := e.w.Write(p)
	if err != nil {
		return err
	}

	if n != len(p) {
		return io.ErrShortWrite
	}

	return nil
}

// writeU8 writes one byte.
func (e *encoder) writeU8(v uint8) error {
	e.tmp[0] = v

	return e.writeBytes(e.tmp[:1])
}

// writeBool8 writes bool as one byte (0 or 1).
func (e *encoder) writeBool8(v bool) error {
	if v {
		return e.writeU8(1)
	}

	return e.writeU8(0)
}

// writeU16 writes little-endian uint16.
func (e *encoder) writeU16(v uint16) error {
	binary.LittleEndian.PutUint16(e.tmp[:2], v)

	return e.writeBytes(e.tmp[:2])
}

// writeU32 writes little-endian uint32.
func (e *encoder) writeU32(v uint32) error {
	binary.LittleEndian.PutUint32(e.tmp[:4], v)

	return e.writeBytes(e.tmp[:4])
}

// writeF32 writes little-endian IEEE754 float32.
func (e *encoder) writeF32(v float32) error {
	return e.writeU32(math.Float32bits(v))
}

// writeU32FromInt writes a uint32 field from int with strict bounds check.
func (e *encoder) writeU32FromInt(v int) error {
	u32, err := intToU32Strict(v)
	if err != nil {
		return fmt.Errorf("%w: %d", ErrTooManyTextures, v)
	}

	return e.writeU32(u32)
}
