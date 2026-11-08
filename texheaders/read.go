// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"unsafe"
)

// decoder is a reusable little-endian reader with shared scratch buffer.
type decoder struct {
	r      io.Reader     // r is the source stream.
	byteR  io.ByteReader // byteR avoids one-byte Read calls when available.
	tmp    [8]byte       // tmp holds fixed-width little-endian values.
	budget decodeBudget  // budget tracks retained decoded memory.
}

// decodeBudget tracks memory retained by the decoded model.
type decodeBudget struct {
	used int64 // used is the estimated retained allocation size.
}

// reserve adds n bytes to the retained-memory budget.
func (b *decodeBudget) reserve(n int64) error {
	if n < 0 || n > maxDecodedBytes-b.used {
		return fmt.Errorf("%w: requested=%d used=%d limit=%d", ErrDecodeLimit, n, b.used, maxDecodedBytes)
	}

	b.used += n

	return nil
}

// release removes n bytes after an old backing array becomes unreachable.
func (b *decodeBudget) release(n int64) {
	b.used -= n
}

// ReadFile decodes texHeaders.bin from file path.
func ReadFile(path string) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", path, err)
	}

	defer func() {
		_ = f.Close()
	}()

	file, err := Read(f)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}

	return file, nil
}

// Read decodes texHeaders.bin from stream.
func Read(r io.Reader) (*File, error) {
	if r == nil {
		return nil, errors.New("read texheaders: nil reader")
	}

	d := decoder{r: r}
	if br, ok := r.(io.ByteReader); ok {
		d.byteR = br
	}

	if _, err := io.ReadFull(d.r, d.tmp[:4]); err != nil {
		return nil, fmt.Errorf("read magic: %w", err)
	}

	magic := string(d.tmp[:4])
	if magic != FileMagic {
		return nil, fmt.Errorf("%w: got %q", ErrInvalidMagic, magic)
	}

	version, err := d.readU32()
	if err != nil {
		return nil, fmt.Errorf("read version: %w", err)
	}

	if version != SupportedVersion {
		return nil, fmt.Errorf("%w: got %d", ErrUnsupportedVersion, version)
	}

	textureCount, err := d.readU32()
	if err != nil {
		return nil, fmt.Errorf("read texture count: %w", err)
	}

	if textureCount > maxTextureEntries {
		return nil, fmt.Errorf("%w: texture count=%d limit=%d", ErrDecodeLimit, textureCount, maxTextureEntries)
	}

	remaining, remainingKnown, err := remainingBytes(d.r)
	if err != nil {
		return nil, fmt.Errorf("check texture count: %w", err)
	}

	if remainingKnown && (remaining < 0 || uint64(remaining) < uint64(textureCount)*minSerializedEntryBytes) {
		return nil, fmt.Errorf("validate texture count: %w", io.ErrUnexpectedEOF)
	}

	file := &File{
		Magic:   magic,
		Version: version,
	}

	if remainingKnown && textureCount > 0 {
		entryBytes := int64(textureCount) * int64(unsafe.Sizeof(TextureEntry{}))
		if err := d.budget.reserve(entryBytes); err != nil {
			return nil, fmt.Errorf("allocate texture entries: %w", err)
		}

		file.Textures = make([]TextureEntry, int(textureCount))
	}

	for i := range textureCount {
		entry, entryErr := d.readTextureEntry()
		if entryErr != nil {
			return nil, fmt.Errorf("read texture entry %d: %w", i, entryErr)
		}

		if remainingKnown {
			file.Textures[i] = entry
		} else if err := d.appendTexture(&file.Textures, entry, textureCount); err != nil {
			return nil, fmt.Errorf("allocate texture entry %d: %w", i, err)
		}
	}

	return file, nil
}

// readTextureEntry decodes one texture entry block.
func (d *decoder) readTextureEntry() (TextureEntry, error) {
	var entry TextureEntry

	count, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read color palette count: %w", err)
	}

	entry.ColorPaletteCount = count

	palettePtr, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read palette ptr: %w", err)
	}

	entry.PalettePtr = palettePtr

	for i := range entry.AverageColorF {
		v, floatErr := d.readF32()
		if floatErr != nil {
			return entry, fmt.Errorf("read average float color[%d]: %w", i, floatErr)
		}

		entry.AverageColorF[i] = v
	}

	if _, err = io.ReadFull(d.r, entry.AverageColor[:]); err != nil {
		return entry, fmt.Errorf("read average color bytes: %w", err)
	}

	if _, err = io.ReadFull(d.r, entry.MaxColor[:]); err != nil {
		return entry, fmt.Errorf("read max color bytes: %w", err)
	}

	clampFlags, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read clamp flags: %w", err)
	}

	entry.ClampFlags = clampFlags

	transparentColor, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read transparent color: %w", err)
	}

	entry.TransparentColor = transparentColor

	if entry.HasMaxCtagg, err = d.readBool8(); err != nil {
		return entry, fmt.Errorf("read has_max_ctagg: %w", err)
	}

	if entry.IsAlpha, err = d.readBool8(); err != nil {
		return entry, fmt.Errorf("read is_alpha: %w", err)
	}

	if entry.IsTransparent, err = d.readBool8(); err != nil {
		return entry, fmt.Errorf("read is_transparent: %w", err)
	}

	if entry.IsAlphaNonOpaque, err = d.readBool8(); err != nil {
		return entry, fmt.Errorf("read is_alpha_non_opaque: %w", err)
	}

	mipCount, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read mip count: %w", err)
	}

	entry.MipMapCount = mipCount

	paxFormat, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read pax format: %w", err)
	}

	entry.PaxFormat = paxFormat

	if entry.LittleEndian, err = d.readBool8(); err != nil {
		return entry, fmt.Errorf("read little_endian: %w", err)
	}

	if entry.IsPAA, err = d.readBool8(); err != nil {
		return entry, fmt.Errorf("read is_paa: %w", err)
	}

	paaFile, err := d.readASCIIZ()
	if err != nil {
		return entry, fmt.Errorf("read paa path: %w", err)
	}

	entry.PAAFile = paaFile

	paxSuffixType, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read pax suffix type: %w", err)
	}

	entry.PaxSuffixType = paxSuffixType

	mipCountCopy, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read mip count copy: %w", err)
	}

	entry.MipMapCountCopy = mipCountCopy
	if mipCountCopy > maxMipMapsPerTexture {
		return entry, fmt.Errorf(
			"%w: mipmap count=%d limit=%d",
			ErrDecodeLimit,
			mipCountCopy,
			maxMipMapsPerTexture,
		)
	}

	if err := d.requireRemaining(uint64(mipCountCopy)*serializedMipMapBytes + 4); err != nil {
		return entry, fmt.Errorf("validate mipmap count: %w", err)
	}

	mipBytes := int64(mipCountCopy) * int64(unsafe.Sizeof(MipMap{}))
	if err := d.budget.reserve(mipBytes); err != nil {
		return entry, fmt.Errorf("allocate mipmaps: %w", err)
	}

	entry.MipMaps = make([]MipMap, int(mipCountCopy))

	for i := range mipCountCopy {
		m, mipErr := d.readMipMap()
		if mipErr != nil {
			return entry, fmt.Errorf("read mipmap %d: %w", i, mipErr)
		}

		entry.MipMaps[i] = m
	}

	paxFileSize, err := d.readU32()
	if err != nil {
		return entry, fmt.Errorf("read pax file size: %w", err)
	}

	entry.PaxFileSize = paxFileSize

	return entry, nil
}

// readMipMap decodes one mip descriptor.
func (d *decoder) readMipMap() (MipMap, error) {
	var m MipMap

	width, err := d.readU16()
	if err != nil {
		return m, fmt.Errorf("read width: %w", err)
	}

	m.Width = width

	height, err := d.readU16()
	if err != nil {
		return m, fmt.Errorf("read height: %w", err)
	}

	m.Height = height

	alwaysZero, err := d.readU16()
	if err != nil {
		return m, fmt.Errorf("read always zero: %w", err)
	}

	m.AlwaysZero = alwaysZero

	paxFormat, err := d.readU8()
	if err != nil {
		return m, fmt.Errorf("read mip pax format: %w", err)
	}

	m.PaxFormat = paxFormat

	alwaysThree, err := d.readU8()
	if err != nil {
		return m, fmt.Errorf("read always three: %w", err)
	}

	m.AlwaysThree = alwaysThree

	dataOffset, err := d.readU32()
	if err != nil {
		return m, fmt.Errorf("read data offset: %w", err)
	}

	m.DataOffset = dataOffset

	return m, nil
}

// readASCIIZ reads zero-terminated UTF-8/byte string.
func (d *decoder) readASCIIZ() (string, error) {
	var buf [maxPAAPathBytes]byte

	size := 0

	for {
		b, err := d.readU8()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return "", ErrInvalidASCIIZ
			}

			return "", err
		}

		if b == 0 {
			if err := d.budget.reserve(int64(size)); err != nil {
				return "", fmt.Errorf("allocate path: %w", err)
			}

			return string(buf[:size]), nil
		}

		if size == len(buf) {
			return "", fmt.Errorf("%w: path length exceeds %d bytes", ErrDecodeLimit, maxPAAPathBytes)
		}

		buf[size] = b
		size++
	}
}

// appendTexture grows the entry array with budgeted capacity instead of trusting the declared count.
func (d *decoder) appendTexture(textures *[]TextureEntry, entry TextureEntry, count uint32) error {
	if len(*textures) == cap(*textures) {
		oldCap := cap(*textures)
		newCap := 16

		if oldCap > 0 {
			newCap = oldCap * 2
		}

		if uint64(newCap) > uint64(count) {
			newCap = int(count)
		}

		entryBytes := int64(unsafe.Sizeof(TextureEntry{}))
		if err := d.budget.reserve(int64(newCap) * entryBytes); err != nil {
			return fmt.Errorf("grow entries: %w", err)
		}

		grown := make([]TextureEntry, len(*textures), newCap)
		copy(grown, *textures)

		*textures = grown

		d.budget.release(int64(oldCap) * entryBytes)
	}

	*textures = append(*textures, entry)

	return nil
}

// requireRemaining rejects impossible records when the reader can report its remaining length.
func (d *decoder) requireRemaining(required uint64) error {
	remaining, known, err := remainingBytes(d.r)
	if err != nil {
		return err
	}

	if known && (remaining < 0 || uint64(remaining) < required) {
		return io.ErrUnexpectedEOF
	}

	return nil
}

// remainingBytes reports bytes after the current position when the reader can seek.
func remainingBytes(r io.Reader) (int64, bool, error) {
	switch lengthReader := r.(type) {
	case *bytes.Reader:
		return int64(lengthReader.Len()), true, nil

	case *bytes.Buffer:
		return int64(lengthReader.Len()), true, nil
	}

	seeker, ok := r.(io.Seeker)
	if !ok {
		return 0, false, nil
	}

	position, err := seeker.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, false, fmt.Errorf("query reader position: %w", err)
	}

	end, err := seeker.Seek(0, io.SeekEnd)
	if err != nil {
		if _, restoreErr := seeker.Seek(position, io.SeekStart); restoreErr != nil {
			return 0, false, errors.Join(
				fmt.Errorf("seek reader end: %w", err),
				fmt.Errorf("restore reader position: %w", restoreErr),
			)
		}

		return 0, false, fmt.Errorf("seek reader end: %w", err)
	}

	if _, err := seeker.Seek(position, io.SeekStart); err != nil {
		return 0, false, fmt.Errorf("restore reader position: %w", err)
	}

	return end - position, true, nil
}

// readU8 reads one byte as uint8.
func (d *decoder) readU8() (uint8, error) {
	if d.byteR != nil {
		v, err := d.byteR.ReadByte()
		if err != nil {
			return 0, err
		}

		return v, nil
	}

	if _, err := io.ReadFull(d.r, d.tmp[:1]); err != nil {
		return 0, err
	}

	return d.tmp[0], nil
}

// readBool8 reads one byte and maps it to bool.
func (d *decoder) readBool8() (bool, error) {
	v, err := d.readU8()
	if err != nil {
		return false, err
	}

	return v != 0, nil
}

// readU16 reads little-endian uint16.
func (d *decoder) readU16() (uint16, error) {
	if _, err := io.ReadFull(d.r, d.tmp[:2]); err != nil {
		return 0, err
	}

	return binary.LittleEndian.Uint16(d.tmp[:2]), nil
}

// readU32 reads little-endian uint32.
func (d *decoder) readU32() (uint32, error) {
	if _, err := io.ReadFull(d.r, d.tmp[:4]); err != nil {
		return 0, err
	}

	return binary.LittleEndian.Uint32(d.tmp[:4]), nil
}

// readF32 reads little-endian IEEE754 float32.
func (d *decoder) readF32() (float32, error) {
	u, err := d.readU32()
	if err != nil {
		return 0, err
	}

	return math.Float32frombits(u), nil
}
