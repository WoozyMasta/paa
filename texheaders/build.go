// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/paa

package texheaders

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/woozymasta/paa"
)

// WorkersAuto enables automatic worker selection for BuildOptions.Workers.
const WorkersAuto = -1

// BuildOptions controls builder behavior.
type BuildOptions struct {
	// SuffixOverrides maps canonical lowercase, backslash-separated game paths to suffix values.
	SuffixOverrides map[string]uint32 `json:"suffix_overrides,omitempty" yaml:"suffix_overrides,omitempty"`

	// BaseDir resolves relative inputs and defines the root for stored game paths.
	// When empty, the current working directory is captured by NewBuilder.
	BaseDir string `json:"base_dir,omitempty" yaml:"base_dir,omitempty"`

	// SkipInvalid keeps building when one input fails.
	SkipInvalid bool `json:"skip_invalid,omitempty" yaml:"skip_invalid,omitempty"`

	// LowercasePaths is retained for compatibility; game paths are always lowercase.
	//
	// Deprecated: Builder always stores lowercase game paths.
	LowercasePaths bool `json:"lowercase_paths,omitempty" yaml:"lowercase_paths,omitempty"`

	// BackslashPaths is retained for compatibility; game paths always use backslashes.
	//
	// Deprecated: Builder always stores backslash-separated game paths.
	BackslashPaths bool `json:"backslash_paths,omitempty" yaml:"backslash_paths,omitempty"`

	// Workers controls parallelism in Build.
	//  - Workers <= 1 disables parallel build (default, no worker overhead).
	//  - Workers == WorkersAuto selects workers automatically from host CPU count.
	//  - Workers > 1 enables parallel entry build with that worker count.
	Workers int `json:"workers,omitempty" yaml:"workers,omitempty"`
}

// BuildIssue reports one skipped input in lenient mode.
type BuildIssue struct {
	// Path is the path of the skipped input.
	Path string `json:"path,omitempty" yaml:"path,omitempty"`

	// Error is the error message of the skipped input.
	Error string `json:"error,omitempty" yaml:"error,omitempty"`
}

// Builder builds texheaders file from source texture files.
type Builder struct {
	optionErr error        // optionErr records NewBuilder normalization errors.
	baseDir   string       // baseDir is the absolute lexical root for input paths.
	inputs    []string     // inputs is the list of source texture paths.
	issues    []BuildIssue // issues is the list of skipped inputs.
	opts      BuildOptions // opts is the normalized, privately owned options.
}

// buildInput keeps physical source paths separate from serialized virtual paths.
type buildInput struct {
	err         error  // err stores path validation or build errors for this input.
	inputPath   string // inputPath is the path supplied by the caller.
	virtualPath string // virtualPath is the canonical game path stored in the output.
}

// NewBuilder creates a new builder with options.
func NewBuilder(opts BuildOptions) *Builder {
	opts.LowercasePaths = true
	opts.BackslashPaths = true

	baseDir := opts.BaseDir

	var optionErr error

	if baseDir == "" {
		baseDir, optionErr = os.Getwd()
	} else {
		baseDir, optionErr = filepath.Abs(baseDir)
	}

	if optionErr != nil {
		optionErr = fmt.Errorf("%w: resolve base directory: %w", ErrInvalidBuildOptions, optionErr)
	}

	var overrides map[string]uint32

	if len(opts.SuffixOverrides) > 0 {
		overrides = make(map[string]uint32, len(opts.SuffixOverrides))
		overrideKeys := make([]string, 0, len(opts.SuffixOverrides))

		for key := range opts.SuffixOverrides {
			overrideKeys = append(overrideKeys, key)
		}

		sort.Strings(overrideKeys)

		for _, key := range overrideKeys {
			value := opts.SuffixOverrides[key]

			normalized, err := normalizeOverrideKey(key)
			if err != nil {
				optionErr = errors.Join(
					optionErr,
					fmt.Errorf("%w: suffix override %q: %w", ErrInvalidBuildOptions, key, err),
				)

				continue
			}

			if _, exists := overrides[normalized]; exists {
				optionErr = errors.Join(
					optionErr,
					fmt.Errorf("%w: suffix override keys normalize to %q", ErrInvalidBuildOptions, normalized),
				)

				continue
			}

			overrides[normalized] = value
		}
	}

	opts.SuffixOverrides = overrides

	return &Builder{
		opts:      opts,
		baseDir:   baseDir,
		inputs:    make([]string, 0, 16),
		issues:    make([]BuildIssue, 0),
		optionErr: optionErr,
	}
}

// Append registers one source texture path for build.
func (b *Builder) Append(path string) error {
	if strings.TrimSpace(path) == "" {
		return ErrEmptyInputPath
	}

	b.inputs = append(b.inputs, path)

	return nil
}

// AppendMany registers multiple source texture paths for build.
func (b *Builder) AppendMany(paths ...string) error {
	for _, path := range paths {
		if err := b.Append(path); err != nil {
			return err
		}
	}

	return nil
}

// Inputs returns a copy of currently appended paths.
func (b *Builder) Inputs() []string {
	out := make([]string, len(b.inputs))
	copy(out, b.inputs)

	return out
}

// Issues returns skipped input issues collected during Build with SkipInvalid=true.
func (b *Builder) Issues() []BuildIssue {
	out := make([]BuildIssue, len(b.issues))
	copy(out, b.issues)

	return out
}

// Build compiles appended source files into texheaders model.
func (b *Builder) Build() (*File, error) {
	if b.optionErr != nil {
		return nil, b.optionErr
	}

	b.issues = b.issues[:0]

	file := &File{
		Magic:    FileMagic,
		Version:  SupportedVersion,
		Textures: make([]TextureEntry, len(b.inputs)),
	}

	if len(b.inputs) == 0 {
		return file, nil
	}

	work := make([]buildInput, len(b.inputs))

	for i, in := range b.inputs {
		virtualPath, err := b.normalizePath(in)
		work[i] = buildInput{inputPath: in, virtualPath: virtualPath, err: err}
	}

	sort.Slice(work, func(i, j int) bool {
		if work[i].virtualPath == work[j].virtualPath {
			return work[i].inputPath < work[j].inputPath
		}

		return work[i].virtualPath < work[j].virtualPath
	})

	for i := 1; i < len(work); i++ {
		if work[i].err == nil && work[i].virtualPath == work[i-1].virtualPath {
			work[i].err = fmt.Errorf("%w: %q", ErrDuplicatePath, work[i].inputPath)
		}
	}

	if !b.opts.SkipInvalid {
		for i := range work {
			if work[i].err != nil {
				return nil, fmt.Errorf("build %q: %w", work[i].inputPath, work[i].err)
			}
		}
	}

	workers := resolveBuildWorkers(b.opts.Workers, len(b.inputs))
	if workers <= 1 {
		decoder := paa.NewDecoder()

		for i := range work {
			if work[i].err != nil {
				continue
			}

			file.Textures[i], work[i].err = b.buildEntry(work[i], decoder)
			if work[i].err != nil && !b.opts.SkipInvalid {
				return nil, fmt.Errorf("build %q: %w", work[i].inputPath, work[i].err)
			}
		}
	} else {
		jobs := make(chan int, workers)

		var wg sync.WaitGroup

		wg.Add(workers)

		for range workers {
			go func() {
				defer wg.Done()

				decoder := paa.NewDecoder()

				for i := range jobs {
					if work[i].err != nil {
						continue
					}

					file.Textures[i], work[i].err = b.buildEntry(work[i], decoder)
				}
			}()
		}

		for i := range work {
			if work[i].err == nil {
				jobs <- i
			}
		}

		close(jobs)
		wg.Wait()
	}

	textureCount := 0

	for i := range work {
		if work[i].err != nil {
			if !b.opts.SkipInvalid {
				return nil, fmt.Errorf("build %q: %w", work[i].inputPath, work[i].err)
			}

			b.issues = append(b.issues, BuildIssue{
				Path:  work[i].inputPath,
				Error: work[i].err.Error(),
			})

			continue
		}

		file.Textures[textureCount] = file.Textures[i]
		textureCount++
	}

	file.Textures = file.Textures[:textureCount]

	return file, nil
}

// Write builds and writes texheaders model to stream.
func (b *Builder) Write(w io.Writer) error {
	f, err := b.Build()
	if err != nil {
		return err
	}

	if err := Write(w, f); err != nil {
		return err
	}

	return nil
}

// WriteFile builds and writes texheaders model to file.
func (b *Builder) WriteFile(path string) error {
	f, err := b.Build()
	if err != nil {
		return err
	}

	if err := WriteFile(path, f); err != nil {
		return err
	}

	return nil
}

// buildEntry builds one texture entry from one source file.
func (b *Builder) buildEntry(input buildInput, decoder *paa.Decoder) (TextureEntry, error) {
	var entry TextureEntry

	sourcePath := input.inputPath
	if !filepath.IsAbs(sourcePath) {
		sourcePath = filepath.Join(b.baseDir, sourcePath)
	}

	ext := strings.ToLower(filepath.Ext(sourcePath))
	switch ext {
	case ".paa":
	case ".pac":
		return entry, fmt.Errorf("%w: %s", ErrPACUnsupported, sourcePath)

	default:
		return entry, fmt.Errorf("%w: %s", ErrUnsupportedInputFormat, sourcePath)
	}

	fh, err := os.Open(sourcePath)
	if err != nil {
		return entry, fmt.Errorf("open source: %w", err)
	}

	defer func() {
		_ = fh.Close()
	}()

	info, err := fh.Stat()
	if err != nil {
		return entry, fmt.Errorf("stat source: %w", err)
	}

	meta, err := decoder.DecodeMetadataHeaders(fh)
	if err != nil {
		return entry, fmt.Errorf("scan paa metadata: %w", err)
	}

	if err := validateMipSpans(meta.MipHeaders, info.Size()); err != nil {
		return entry, fmt.Errorf("validate PAA mip metadata: %w", err)
	}

	paxFormat, err := paxTypeToU8(meta.Type)
	if err != nil {
		return entry, err
	}

	entry.ColorPaletteCount = 1
	entry.PalettePtr = 0
	entry.ClampFlags = 0
	entry.TransparentColor = 0xFFFFFFFF
	entry.LittleEndian = true
	entry.IsPAA = strings.EqualFold(ext, ".paa")
	entry.PAAFile = input.virtualPath
	entry.PaxFormat = uint32(meta.Type)
	entry.PaxSuffixType = b.resolveSuffixType(input.virtualPath)

	entry.PaxFileSize, err = int64ToU32Strict(info.Size())
	if err != nil {
		return entry, err
	}

	assignColorHeaders(&entry, &meta)
	assignFlagHeaders(&entry, &meta)

	if err := assignMipmaps(&entry, meta.MipHeaders, paxFormat); err != nil {
		return entry, err
	}

	return entry, nil
}

// validateMipSpans checks that mip headers describe non-empty, in-file, disjoint spans.
func validateMipSpans(mips []paa.MipHeader, fileSize int64) error {
	if len(mips) == 0 {
		return errors.New("PAA has no mipmaps")
	}

	if fileSize < 0 {
		return fmt.Errorf("negative PAA file size: %d", fileSize)
	}

	const mipHeaderSize = uint64(7)

	for i, mip := range mips {
		if mip.Width == 0 || mip.Height == 0 {
			return fmt.Errorf("mipmap[%d] has zero dimensions (%d x %d)", i, mip.Width, mip.Height)
		}

		if mip.EncodedSize == 0 {
			return fmt.Errorf("mipmap[%d] has zero encoded size", i)
		}

		start := uint64(mip.Offset)
		end := start + mipHeaderSize + uint64(mip.EncodedSize)

		if end > uint64(fileSize) {
			return fmt.Errorf("mipmap[%d] span end %d exceeds file size %d", i, end, fileSize)
		}

		for j := range i {
			previousStart := uint64(mips[j].Offset)
			previousEnd := previousStart + mipHeaderSize + uint64(mips[j].EncodedSize)

			if start < previousEnd && previousStart < end {
				return fmt.Errorf("mipmap[%d] span overlaps mipmap[%d]", i, j)
			}
		}
	}

	return nil
}

// resolveSuffixType resolves suffix type with optional per-path override.
func (b *Builder) resolveSuffixType(rel string) uint32 {
	if v, ok := b.opts.SuffixOverrides[rel]; ok {
		return v
	}

	v, _ := GuessSuffixTypeFromPath(rel)

	return v
}

// normalizePath resolves a host path beneath baseDir and returns a canonical game path.
func (b *Builder) normalizePath(in string) (string, error) {
	if strings.IndexByte(in, 0) >= 0 {
		return "", fmt.Errorf("%w: input path contains NUL", ErrInvalidBuildOptions)
	}

	candidate := in
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(b.baseDir, candidate)
	}

	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve input path %q: %w", in, err)
	}

	rel, err := filepath.Rel(b.baseDir, abs)
	if err != nil {
		return "", fmt.Errorf("%w: %q: %w", ErrPathOutsideBase, in, err)
	}

	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q", ErrPathOutsideBase, in)
	}

	virtual := strings.ToLower(filepath.ToSlash(rel))
	if virtual == "" || virtual == "." || strings.HasPrefix(virtual, "../") {
		return "", fmt.Errorf("%w: %q", ErrPathOutsideBase, in)
	}

	return strings.ReplaceAll(virtual, "/", `\`), nil
}

// normalizeOverrideKey canonicalizes a relative game path independent of host separators.
func normalizeOverrideKey(in string) (string, error) {
	if in == "" || strings.IndexByte(in, 0) >= 0 {
		return "", errors.New("path is empty or contains NUL")
	}

	virtual := strings.ReplaceAll(in, `\`, "/")
	first := virtual

	if separator := strings.IndexByte(first, '/'); separator >= 0 {
		first = first[:separator]
	}

	if strings.HasPrefix(virtual, "/") || strings.Contains(first, ":") {
		return "", errors.New("path must be relative")
	}

	virtual = path.Clean(virtual)
	if virtual == "." || virtual == ".." || strings.HasPrefix(virtual, "../") {
		return "", errors.New("path escapes the game root")
	}

	return strings.ReplaceAll(strings.ToLower(virtual), "/", `\`), nil
}

// assignColorHeaders maps PAA header color metadata into entry color fields.
func assignColorHeaders(entry *TextureEntry, meta *paa.MetadataHeaders) {
	if meta.HasAverageColor {
		entry.AverageColor = meta.AverageColor
	}

	if meta.HasMaxColor {
		entry.MaxColor = meta.MaxColor
		entry.HasMaxCtagg = true
	} else {
		entry.MaxColor = [4]byte{0xFF, 0xFF, 0xFF, 0xFF}
		entry.HasMaxCtagg = false
	}

	// BI stores byte color as B,G,R,A while float tuple is exposed as R,G,B,A.
	entry.AverageColorF[0] = float32(entry.AverageColor[2]) / 255.0
	entry.AverageColorF[1] = float32(entry.AverageColor[1]) / 255.0
	entry.AverageColorF[2] = float32(entry.AverageColor[0]) / 255.0
	entry.AverageColorF[3] = float32(entry.AverageColor[3]) / 255.0
}

// assignFlagHeaders maps GALF metadata flags into alpha booleans.
func assignFlagHeaders(entry *TextureEntry, meta *paa.MetadataHeaders) {
	if !meta.HasGALF {
		entry.IsAlpha = false
		entry.IsTransparent = false
		entry.IsAlphaNonOpaque = false

		return
	}

	flags := meta.GALF
	entry.IsAlpha = (flags & 1) != 0
	entry.IsTransparent = (flags & 2) != 0
	entry.IsAlphaNonOpaque = entry.IsAlpha && entry.AverageColor[3] < 0x80
}

// assignMipmaps maps scanned mip headers into texheaders mip descriptors.
func assignMipmaps(entry *TextureEntry, mips []paa.MipHeader, paxFormat uint8) error {
	entry.MipMaps = make([]MipMap, 0, len(mips))

	for _, mip := range mips {
		entry.MipMaps = append(entry.MipMaps, MipMap{
			Width:       mip.Width,
			Height:      mip.Height,
			AlwaysZero:  0,
			PaxFormat:   paxFormat,
			AlwaysThree: 3,
			DataOffset:  mip.Offset,
		})
	}

	mipCount, err := intToU32Strict(len(entry.MipMaps))
	if err != nil {
		return err
	}

	entry.MipMapCount = mipCount
	entry.MipMapCountCopy = entry.MipMapCount

	return nil
}

// resolveBuildWorkers resolves requested worker setting to an effective count.
func resolveBuildWorkers(requested, fileCount int) int {
	if fileCount <= 1 {
		return 1
	}

	switch {
	case requested == WorkersAuto:
		return autoBuildWorkers(fileCount)

	case requested <= 1:
		return 1

	default:
		return min(requested, fileCount)
	}
}

// autoBuildWorkers chooses worker count from CPU parallelism and file count.
func autoBuildWorkers(fileCount int) int {
	workers := runtime.GOMAXPROCS(0) / 4
	workers = max(workers, 2)
	workers = min(workers, fileCount)

	return floorPow2(workers)
}

// floorPow2 returns the largest power of two not greater than v.
func floorPow2(v int) int {
	if v <= 1 {
		return 1
	}

	p := 1
	for p<<1 <= v {
		p <<= 1
	}

	return p
}

// intToU32Strict safely converts int to uint32 without unsafe cast.
func intToU32Strict(v int) (uint32, error) {
	if v < 0 || uint64(v) > math.MaxUint32 {
		return 0, fmt.Errorf("value out of uint32 range: %d", v)
	}

	return uint32(v), nil
}

// int64ToU32Strict safely converts int64 to uint32 without unsafe cast.
func int64ToU32Strict(v int64) (uint32, error) {
	if v < 0 || uint64(v) > math.MaxUint32 {
		return 0, fmt.Errorf("value out of uint32 range: %d", v)
	}

	return uint32(v), nil
}

// paxTypeToU8 maps known paa pax types to uint8 texheaders format field.
func paxTypeToU8(t paa.PaxType) (uint8, error) {
	switch t {
	case paa.PaxGRAYA:
		return 1, nil

	case paa.PaxARGBA5:
		return 3, nil

	case paa.PaxARGB4:
		return 4, nil

	case paa.PaxARGB8:
		return 5, nil

	case paa.PaxDXT1:
		return 6, nil

	case paa.PaxDXT2:
		return 7, nil

	case paa.PaxDXT3:
		return 8, nil

	case paa.PaxDXT4:
		return 9, nil

	case paa.PaxDXT5:
		return 10, nil

	default:
		return 0, fmt.Errorf("unsupported pax format: %d", t)
	}
}
