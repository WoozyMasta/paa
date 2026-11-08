// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

const (
	// maxTextureEntries bounds file-controlled entry counts.
	maxTextureEntries = 262_144
	// maxMipMapsPerTexture bounds file-controlled descriptor counts.
	maxMipMapsPerTexture = 32
	// maxPAAPathBytes bounds file-controlled ASCIIZ paths.
	maxPAAPathBytes = 4_096
	// maxDecodedBytes bounds retained model memory while decoding.
	maxDecodedBytes = 128 << 20
	// minSerializedEntryBytes includes fixed fields, an empty path and no mipmaps.
	minSerializedEntryBytes = 67
	// serializedMipMapBytes is the on-disk size of one mip descriptor.
	serializedMipMapBytes = 12
)
