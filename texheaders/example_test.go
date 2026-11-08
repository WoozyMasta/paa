// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders_test

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/woozymasta/paa/texheaders"
)

// ExampleReadFile demonstrates decoding a texHeaders.bin file.
func ExampleReadFile() {
	file, err := texheaders.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		panic(err)
	}

	fmt.Printf("supported version: %t\n", file.Version == texheaders.SupportedVersion)
	fmt.Printf("has textures: %t\n", len(file.Textures) > 0)

	// Output:
	// supported version: true
	// has textures: true
}

// ExampleWriteFile demonstrates writing and reading a texHeaders.bin file.
func ExampleWriteFile() {
	tempDir, err := os.MkdirTemp("", "texheaders-write-example-")
	if err != nil {
		panic(err)
	}

	defer func() { _ = os.RemoveAll(tempDir) }()

	path := filepath.Join(tempDir, "texHeaders.bin")
	file := &texheaders.File{
		Magic:   texheaders.FileMagic,
		Version: texheaders.SupportedVersion,
	}

	if err := texheaders.WriteFile(path, file); err != nil {
		panic(err)
	}

	got, err := texheaders.ReadFile(path)
	if err != nil {
		panic(err)
	}

	fmt.Printf("%s v%d textures=%d\n", got.Magic, got.Version, len(got.Textures))

	// Output:
	// 0DHT v1 textures=0
}

// ExampleNewBuilder demonstrates building entries from PAA files.
func ExampleNewBuilder() {
	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		panic(err)
	}

	builder := texheaders.NewBuilder(texheaders.BuildOptions{BaseDir: baseDir})
	if err := builder.AppendMany(
		filepath.Join(baseDir, "test_co.paa"),
		filepath.Join(baseDir, "test_nohq.paa"),
	); err != nil {
		panic(err)
	}

	file, err := builder.Build()
	if err != nil {
		panic(err)
	}

	fmt.Printf("textures: %d\n", len(file.Textures))

	for _, texture := range file.Textures {
		fmt.Println(texture.PAAFile)
	}

	// Output:
	// textures: 2
	// test_co.paa
	// test_nohq.paa
}

// ExampleBuilder demonstrates skipping unsupported input files.
func ExampleBuilder() {
	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		panic(err)
	}

	tempDir, err := os.MkdirTemp("", "texheaders-invalid-example-")
	if err != nil {
		panic(err)
	}

	defer func() { _ = os.RemoveAll(tempDir) }()

	invalidPath := filepath.Join(tempDir, "not_texture.txt")
	if err := os.WriteFile(invalidPath, []byte("not a texture"), 0o600); err != nil {
		panic(err)
	}

	builder := texheaders.NewBuilder(texheaders.BuildOptions{
		BaseDir:     baseDir,
		SkipInvalid: true,
	})
	if err := builder.AppendMany(
		filepath.Join(baseDir, "test_co.paa"),
		invalidPath,
	); err != nil {
		panic(err)
	}

	file, err := builder.Build()
	if err != nil {
		panic(err)
	}

	fmt.Printf("textures=%d skipped=%d\n", len(file.Textures), len(builder.Issues()))

	// Output:
	// textures=1 skipped=1
}
