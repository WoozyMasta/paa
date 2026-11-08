// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import "errors"

var (
	// ErrInvalidMagic means the file signature is not "0DHT".
	ErrInvalidMagic = errors.New("invalid texheaders magic")
	// ErrUnsupportedVersion means version is not supported by decoder.
	ErrUnsupportedVersion = errors.New("unsupported texheaders version")
	// ErrInvalidASCIIZ means string payload is missing zero terminator.
	ErrInvalidASCIIZ = errors.New("invalid ASCIIZ payload")
	// ErrTooManyTextures means the entry count exceeds the writer's safety limit.
	ErrTooManyTextures = errors.New("too many texture entries")
	// ErrDecodeLimit means decoding would exceed a package safety limit.
	ErrDecodeLimit = errors.New("texheaders decode limit exceeded")
	// ErrUnsupportedInputFormat means source texture extension is not supported.
	ErrUnsupportedInputFormat = errors.New("unsupported input texture format")
	// ErrPACUnsupported means .pac source support is not implemented yet.
	ErrPACUnsupported = errors.New(".pac source is not supported")
	// ErrEmptyInputPath means builder input path is empty or whitespace.
	ErrEmptyInputPath = errors.New("empty input path")
	// ErrPathOutsideBase means an input does not resolve beneath the builder base directory.
	ErrPathOutsideBase = errors.New("input path is outside base directory")
	// ErrDuplicatePath means multiple inputs resolve to the same canonical game path.
	ErrDuplicatePath = errors.New("duplicate normalized output path")
	// ErrInvalidBuildOptions means builder options cannot be normalized safely.
	ErrInvalidBuildOptions = errors.New("invalid build options")
	// ErrNilFile means Write received a nil file model.
	ErrNilFile = errors.New("file is nil")
	// ErrValidation means semantic model validation failed.
	ErrValidation = errors.New("texheaders validation failed")
)
