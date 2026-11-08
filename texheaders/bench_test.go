// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkDecodeFixture measures decoding the binary fixture from memory.
func BenchmarkDecodeFixture(b *testing.B) {
	raw, err := os.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		b.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	b.SetBytes(int64(len(raw)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		if _, err = Read(bytes.NewReader(raw)); err != nil {
			b.Fatalf("Read(fixture) error: %v", err)
		}
	}
}

// BenchmarkEncodeDecodedFixture measures encoding a decoded fixture to memory.
func BenchmarkEncodeDecodedFixture(b *testing.B) {
	raw, err := os.ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		b.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	f, err := Read(bytes.NewReader(raw))
	if err != nil {
		b.Fatalf("Read(fixture) error: %v", err)
	}

	b.SetBytes(int64(len(raw)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		var out bytes.Buffer

		if err = Write(&out, f); err != nil {
			b.Fatalf("Write(decoded fixture) error: %v", err)
		}
	}
}

// BenchmarkBuildFromAppendedFiles measures serial builds from fixture PAA files.
func BenchmarkBuildFromAppendedFiles(b *testing.B) {
	baseDir, inputs := prepareBuildBenchmarkInputs(b)

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		builder := NewBuilder(BuildOptions{
			BaseDir: baseDir,
		})

		for _, in := range inputs {
			if err := builder.Append(in); err != nil {
				b.Fatalf("Append(%q) error: %v", in, err)
			}
		}

		if _, err := builder.Build(); err != nil {
			b.Fatalf("Build() error: %v", err)
		}
	}
}

// BenchmarkBuildFromAppendedFilesWorkers measures builds across worker counts.
func BenchmarkBuildFromAppendedFilesWorkers(b *testing.B) {
	baseDir, inputs := prepareBuildBenchmarkInputs(b)
	workerCases := []int{0, 4, 8, 16}

	for _, workers := range workerCases {
		b.Run(fmt.Sprintf("Workers=%d", workers), func(b *testing.B) {
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				builder := NewBuilder(BuildOptions{
					BaseDir: baseDir,
					Workers: workers,
				})

				for _, in := range inputs {
					if err := builder.Append(in); err != nil {
						b.Fatalf("Append(%q) error: %v", in, err)
					}
				}

				if _, err := builder.Build(); err != nil {
					b.Fatalf("Build() error: %v", err)
				}
			}
		})
	}
}

// prepareBuildBenchmarkInputs resolves fixture PAA paths for build benchmarks.
func prepareBuildBenchmarkInputs(b *testing.B) (baseDir string, inputs []string) {
	b.Helper()

	fixture, err := ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		b.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	baseDir, err = filepath.Abs("../testdata")
	if err != nil {
		b.Fatalf("filepath.Abs(../testdata) error: %v", err)
	}

	inputs = make([]string, 0, len(fixture.Textures))
	for _, tex := range fixture.Textures {
		inputs = append(inputs, filepath.Join(baseDir, filepath.FromSlash(strings.ReplaceAll(tex.PAAFile, "\\", "/"))))
	}

	return baseDir, inputs
}
