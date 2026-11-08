// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// TestBuilder_BuildMatchesFixture compares generated entries with the binary fixture.
func TestBuilder_BuildMatchesFixture(t *testing.T) {
	t.Parallel()

	wantFile, err := ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatalf("filepath.Abs(../testdata) error: %v", err)
	}

	b := NewBuilder(BuildOptions{BaseDir: baseDir})

	for _, tex := range wantFile.Textures {
		absPath := filepath.Join(baseDir, stringsFromBackslashes(tex.PAAFile))
		if err = b.Append(absPath); err != nil {
			t.Fatalf("Append(%q) error: %v", absPath, err)
		}
	}

	got, err := b.Build()
	if err != nil {
		t.Fatalf("Build() error: %v", err)
	}

	wantMap := mapEntriesByPath(wantFile.Textures)
	gotMap := mapEntriesByPath(got.Textures)

	for path, wantEntry := range wantMap {
		gotEntry, ok := gotMap[path]
		if !ok {
			t.Fatalf("missing generated entry for %q", path)
		}

		if err = assertEntryEqual(path, wantEntry, gotEntry); err != nil {
			t.Fatalf("entry mismatch: %v", err)
		}
	}
}

// TestBuilder_SkipInvalid verifies invalid inputs are recorded and omitted when SkipInvalid is enabled.
func TestBuilder_SkipInvalid(t *testing.T) {
	t.Parallel()

	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatalf("filepath.Abs(../testdata) error: %v", err)
	}

	b := NewBuilder(BuildOptions{
		BaseDir:     baseDir,
		SkipInvalid: true,
	})

	if err = b.Append(filepath.Join(baseDir, "test_co.paa")); err != nil {
		t.Fatalf("Append(valid) error: %v", err)
	}

	invalidPath := filepath.Join(t.TempDir(), "not_a_texture.txt")
	if err = os.WriteFile(invalidPath, []byte("not a texture"), 0o600); err != nil {
		t.Fatalf("WriteFile(invalid fixture) error: %v", err)
	}

	if err = b.Append(invalidPath); err != nil {
		t.Fatalf("Append(invalid) error: %v", err)
	}

	got, err := b.Build()
	if err != nil {
		t.Fatalf("Build(skip invalid) error: %v", err)
	}

	if len(got.Textures) != 1 {
		t.Fatalf("textures = %d, want 1", len(got.Textures))
	}

	if len(b.Issues()) != 1 {
		t.Fatalf("issues = %d, want 1", len(b.Issues()))
	}
}

// TestBuilder_FailFastInvalid verifies invalid input errors are returned when SkipInvalid is disabled.
func TestBuilder_FailFastInvalid(t *testing.T) {
	t.Parallel()

	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatalf("filepath.Abs(../testdata) error: %v", err)
	}

	b := NewBuilder(BuildOptions{BaseDir: baseDir})

	invalid, err := os.CreateTemp(baseDir, "not-a-texture-*.txt")
	if err != nil {
		t.Fatalf("CreateTemp(invalid fixture) error: %v", err)
	}

	invalidPath := invalid.Name()
	if err = invalid.Close(); err != nil {
		t.Fatalf("Close(invalid fixture) error: %v", err)
	}

	t.Cleanup(func() {
		if err := os.Remove(invalidPath); err != nil {
			t.Errorf("Remove(invalid fixture) error: %v", err)
		}
	})

	if err = os.WriteFile(invalidPath, []byte("not a texture"), 0o600); err != nil {
		t.Fatalf("WriteFile(invalid fixture) error: %v", err)
	}

	if err = b.Append(invalidPath); err != nil {
		t.Fatalf("Append(invalid) error: %v", err)
	}

	_, err = b.Build()
	if !errors.Is(err, ErrUnsupportedInputFormat) {
		t.Fatalf("Build(fail fast) error = %v, want %v", err, ErrUnsupportedInputFormat)
	}
}

// TestBuilder_AppendMany verifies paths are appended in the supplied order.
func TestBuilder_AppendMany(t *testing.T) {
	t.Parallel()

	b := NewBuilder(BuildOptions{})
	if err := b.AppendMany("a.paa", "b.paa", "c.paa"); err != nil {
		t.Fatalf("AppendMany(valid) error: %v", err)
	}

	got := b.Inputs()
	if len(got) != 3 {
		t.Fatalf("inputs len = %d, want 3", len(got))
	}

	if got[0] != "a.paa" || got[1] != "b.paa" || got[2] != "c.paa" {
		t.Fatalf("inputs order mismatch: %#v", got)
	}
}

// TestBuilder_AppendManyFailFastOnInvalid verifies appending stops at the first invalid path.
func TestBuilder_AppendManyFailFastOnInvalid(t *testing.T) {
	t.Parallel()

	b := NewBuilder(BuildOptions{})

	err := b.AppendMany("ok.paa", " ", "never-added.paa")
	if err == nil {
		t.Fatalf("AppendMany(invalid) error = nil, want error")
	}

	got := b.Inputs()
	if len(got) != 1 {
		t.Fatalf("inputs len = %d, want 1", len(got))
	}

	if got[0] != "ok.paa" {
		t.Fatalf("first input = %q, want %q", got[0], "ok.paa")
	}
}

// TestBuilder_ParallelParity checks parallel and serial builds produce matching entries.
func TestBuilder_ParallelParity(t *testing.T) {
	t.Parallel()

	wantFile, err := ReadFile("../testdata/texHeaders.bin")
	if err != nil {
		t.Fatalf("ReadFile(../testdata/texHeaders.bin) error: %v", err)
	}

	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatalf("filepath.Abs(../testdata) error: %v", err)
	}

	serial := NewBuilder(BuildOptions{BaseDir: baseDir, Workers: 1})
	parallel := NewBuilder(BuildOptions{BaseDir: baseDir, Workers: 4})

	for _, tex := range wantFile.Textures {
		absPath := filepath.Join(baseDir, stringsFromBackslashes(tex.PAAFile))
		if err = serial.Append(absPath); err != nil {
			t.Fatalf("serial Append(%q) error: %v", absPath, err)
		}

		if err = parallel.Append(absPath); err != nil {
			t.Fatalf("parallel Append(%q) error: %v", absPath, err)
		}
	}

	serialOut, err := serial.Build()
	if err != nil {
		t.Fatalf("serial Build() error: %v", err)
	}

	parallelOut, err := parallel.Build()
	if err != nil {
		t.Fatalf("parallel Build() error: %v", err)
	}

	if len(serialOut.Textures) != len(parallelOut.Textures) {
		t.Fatalf("textures length mismatch: serial=%d parallel=%d", len(serialOut.Textures), len(parallelOut.Textures))
	}

	for i := range serialOut.Textures {
		if err = assertEntryEqual(
			serialOut.Textures[i].PAAFile,
			serialOut.Textures[i],
			parallelOut.Textures[i],
		); err != nil {
			t.Fatalf("parallel parity mismatch: %v", err)
		}
	}
}

// TestBuilderRejectsInputOutsideBaseDir prevents output paths from escaping the game root.
func TestBuilderRejectsInputOutsideBaseDir(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	baseDir := filepath.Join(root, "base")
	outsideDir := filepath.Join(root, "outside")

	if err := os.Mkdir(baseDir, 0o700); err != nil {
		t.Fatalf("Mkdir(base) error: %v", err)
	}

	if err := os.Mkdir(outsideDir, 0o700); err != nil {
		t.Fatalf("Mkdir(outside) error: %v", err)
	}

	paths := []string{
		filepath.Join("..", "outside", "texture.paa"),
		filepath.Join(outsideDir, "texture.paa"),
	}
	for _, path := range paths {
		b := NewBuilder(BuildOptions{BaseDir: baseDir})
		if err := b.Append(path); err != nil {
			t.Fatalf("Append(outside path) error: %v", err)
		}

		_, err := b.Build()
		if !errors.Is(err, ErrPathOutsideBase) {
			t.Fatalf("Build(%q) error = %v, want %v", path, err, ErrPathOutsideBase)
		}
	}
}

// TestBuilderRejectsDifferentVolumes verifies filepath.Rel failures are exposed on Windows.
func TestBuilderRejectsDifferentVolumes(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "windows" {
		t.Skip("volume mismatch behavior is specific to Windows paths")
	}

	baseDir := t.TempDir()
	baseVolume := filepath.VolumeName(baseDir)
	otherVolume := "Z:"

	if strings.EqualFold(baseVolume, otherVolume) {
		otherVolume = "Y:"
	}

	b := NewBuilder(BuildOptions{BaseDir: baseDir})
	if err := b.Append(otherVolume + `\outside\texture.paa`); err != nil {
		t.Fatalf("Append(different volume) error: %v", err)
	}

	_, err := b.Build()
	if !errors.Is(err, ErrPathOutsideBase) {
		t.Fatalf("Build(different volume) error = %v, want %v", err, ErrPathOutsideBase)
	}
}

// TestBuilderDetectsCanonicalPathCollisions applies case-insensitive game-path uniqueness everywhere.
func TestBuilderDetectsCanonicalPathCollisions(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("../testdata/test_co.paa")
	if err != nil {
		t.Fatalf("ReadFile(test_co.paa) error: %v", err)
	}

	baseDir := t.TempDir()
	uppercasePath := filepath.Join(baseDir, "TEST_CO.PAA")
	//nolint:gosec // G703: baseDir comes from t.TempDir, so this path cannot escape the test root.
	if err = os.WriteFile(
		uppercasePath,
		raw,
		0o600,
	); err != nil {
		t.Fatalf("WriteFile(uppercase fixture) error: %v", err)
	}

	b := NewBuilder(BuildOptions{BaseDir: baseDir})
	if err = b.AppendMany("TEST_CO.PAA", "test_co.paa"); err != nil {
		t.Fatalf("AppendMany(case-colliding paths) error: %v", err)
	}

	_, err = b.Build()
	if !errors.Is(err, ErrDuplicatePath) {
		t.Fatalf("Build(case-colliding paths) error = %v, want %v", err, ErrDuplicatePath)
	}
}

// TestBuilderCopiesAndNormalizesSuffixOverrides verifies options are privately owned and canonicalized.
func TestBuilderCopiesAndNormalizesSuffixOverrides(t *testing.T) {
	t.Parallel()

	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatalf("filepath.Abs(testdata) error: %v", err)
	}

	overrides := map[string]uint32{`TEST_NOHQ.PAA`: 77}
	b := NewBuilder(BuildOptions{BaseDir: baseDir, SuffixOverrides: overrides})
	overrides[`TEST_NOHQ.PAA`] = 88

	if err = b.Append("test_nohq.paa"); err != nil {
		t.Fatalf("Append(texture) error: %v", err)
	}

	file, err := b.Build()
	if err != nil {
		t.Fatalf("Build() error: %v", err)
	}

	if got := file.Textures[0].PaxSuffixType; got != 77 {
		t.Fatalf("PaxSuffixType = %d, want copied override 77", got)
	}
}

// TestBuilderRejectsSuffixOverrideCollisions catches ambiguous normalized option keys.
func TestBuilderRejectsSuffixOverrideCollisions(t *testing.T) {
	t.Parallel()

	b := NewBuilder(BuildOptions{SuffixOverrides: map[string]uint32{
		`foo\bar.paa`: 1,
		"FOO/BAR.PAA": 2,
	}})
	if _, err := b.Build(); !errors.Is(err, ErrInvalidBuildOptions) {
		t.Fatalf("Build(colliding override keys) error = %v, want %v", err, ErrInvalidBuildOptions)
	}
}

// TestBuilderSerialParallelSkipParity preserves both output and issue order.
func TestBuilderSerialParallelSkipParity(t *testing.T) {
	t.Parallel()

	baseDir, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatalf("filepath.Abs(testdata) error: %v", err)
	}

	invalid, err := os.CreateTemp(baseDir, "invalid-build-*.txt")
	if err != nil {
		t.Fatalf("CreateTemp(invalid input) error: %v", err)
	}

	invalidPath := invalid.Name()
	if err = invalid.Close(); err != nil {
		t.Fatalf("Close(invalid input) error: %v", err)
	}

	t.Cleanup(func() {
		if err := os.Remove(invalidPath); err != nil {
			t.Errorf("Remove(invalid input) error: %v", err)
		}
	})

	build := func(workers int) (*File, []BuildIssue) {
		t.Helper()

		b := NewBuilder(BuildOptions{BaseDir: baseDir, SkipInvalid: true, Workers: workers})
		if err := b.AppendMany(invalidPath, filepath.Join(baseDir, "test_co.paa")); err != nil {
			t.Fatalf("AppendMany() error: %v", err)
		}

		file, err := b.Build()
		if err != nil {
			t.Fatalf("Build(workers=%d) error: %v", workers, err)
		}

		return file, b.Issues()
	}

	serial, serialIssues := build(1)
	parallel, parallelIssues := build(4)

	if !reflect.DeepEqual(serial, parallel) {
		t.Fatal("serial and parallel output differ")
	}

	if !reflect.DeepEqual(serialIssues, parallelIssues) {
		t.Fatalf("serial and parallel issues differ: %#v != %#v", serialIssues, parallelIssues)
	}
}

// TestResolveBuildWorkers checks requested worker counts are resolved and capped correctly.
func TestResolveBuildWorkers(t *testing.T) {
	oldProcs := runtime.GOMAXPROCS(0)
	runtime.GOMAXPROCS(20)

	defer runtime.GOMAXPROCS(oldProcs)

	tests := []struct {
		name      string
		requested int
		fileCount int
		want      int
	}{
		{name: "default serial", requested: 0, fileCount: 100, want: 1},
		{name: "explicit serial", requested: 1, fileCount: 100, want: 1},
		{name: "explicit cap by files", requested: 8, fileCount: 3, want: 3},
		{name: "auto large set", requested: WorkersAuto, fileCount: 100, want: 4}, // 20/4=5 -> floorPow2=4
		{name: "auto small set", requested: WorkersAuto, fileCount: 3, want: 2},
		{name: "single file always serial", requested: WorkersAuto, fileCount: 1, want: 1},
	}

	for _, tt := range tests {
		got := resolveBuildWorkers(tt.requested, tt.fileCount)
		if got != tt.want {
			t.Fatalf("%s: resolveBuildWorkers(%d, %d)=%d, want %d", tt.name, tt.requested, tt.fileCount, got, tt.want)
		}
	}
}

// mapEntriesByPath indexes entries by their stored PAA paths.
func mapEntriesByPath(in []TextureEntry) map[string]TextureEntry {
	out := make(map[string]TextureEntry, len(in))
	for _, e := range in {
		out[e.PAAFile] = e
	}

	return out
}

// stringsFromBackslashes converts Windows-style separators for the host OS.
func stringsFromBackslashes(in string) string {
	return filepath.FromSlash(strings.ReplaceAll(in, "\\", "/"))
}

// assertEntryEqual compares entry fields and identifies the first mismatch.
func assertEntryEqual(path string, want, got TextureEntry) error {
	if want.PAAFile != got.PAAFile ||
		want.ColorPaletteCount != got.ColorPaletteCount ||
		want.PalettePtr != got.PalettePtr ||
		want.ClampFlags != got.ClampFlags ||
		want.TransparentColor != got.TransparentColor ||
		want.HasMaxCtagg != got.HasMaxCtagg ||
		want.IsAlpha != got.IsAlpha ||
		want.IsTransparent != got.IsTransparent ||
		want.IsAlphaNonOpaque != got.IsAlphaNonOpaque ||
		want.MipMapCount != got.MipMapCount ||
		want.PaxFormat != got.PaxFormat ||
		want.LittleEndian != got.LittleEndian ||
		want.IsPAA != got.IsPAA ||
		want.PaxSuffixType != got.PaxSuffixType ||
		want.MipMapCountCopy != got.MipMapCountCopy ||
		want.PaxFileSize != got.PaxFileSize ||
		want.AverageColor != got.AverageColor ||
		want.MaxColor != got.MaxColor {
		return errors.New(path + ": non-float entry field mismatch")
	}

	for i := range want.AverageColorF {
		if !float32Near(want.AverageColorF[i], got.AverageColorF[i], 1e-6) {
			return errors.New(path + ": average_color_f mismatch")
		}
	}

	if len(want.MipMaps) != len(got.MipMaps) {
		return errors.New(path + ": mipmaps length mismatch")
	}

	for i := range want.MipMaps {
		if want.MipMaps[i] != got.MipMaps[i] {
			return errors.New(path + ": mipmap mismatch")
		}
	}

	return nil
}

// float32Near reports whether two values differ by no more than eps.
func float32Near(a, b, eps float32) bool {
	return float32(math.Abs(float64(a-b))) <= eps
}
