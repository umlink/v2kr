package media

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var errNotSmaller = errors.New("not smaller")

// Outcome sentinels surfaced for callers that classify results themselves;
// they wrap the same values ProcessDirectory and ProcessFile return.
var (
	ErrUnsupported = errUnsupported
	ErrNotSmaller  = errNotSmaller
)

type Status uint8

const (
	Compressed Status = iota
	Skipped
	Failed
)

type FileResult struct {
	Name          string
	Status        Status
	Before, After int64
	Err           error
}

type Totals struct {
	Started                     bool
	Compressed, Skipped, Failed int
	Saved                       int64
}

func (t Processor) ProcessDirectory(ctx context.Context, input, output string, quality int, preset string, report func(FileResult)) (Totals, error) {
	var result Totals
	input, err := filepath.Abs(input)
	if err != nil {
		return result, err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return result, err
	}
	entries, err := os.ReadDir(input)
	if err != nil {
		return result, fmt.Errorf("read input directory: %w", err)
	}
	info, err := os.Stat(input)
	if err != nil {
		return result, err
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return result, fmt.Errorf("create output directory: %w (pick another directory with --out)", err)
	}
	destInfo, err := os.Stat(output)
	if err != nil {
		return result, err
	}
	if os.SameFile(info, destInfo) {
		return result, errors.New("input and output must be different directories")
	}
	result.Started = true
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		file := FileResult{Name: name}
		kind := kindForName(filepath.Ext(name))
		switch {
		case kind == "":
			file.Status, file.Err = Skipped, errors.New("unsupported extension")
		case !entry.Type().IsRegular():
			file.Status, file.Err = Skipped, errors.New("not a regular file")
		default:
			src := filepath.Join(input, name)
			dst := filepath.Join(output, outputName(name, kind))
			file.Before, file.After, file.Err = t.compress(ctx, src, dst, kind, quality, preset)
			switch {
			case ctx.Err() != nil:
				return result, ctx.Err()
			case file.Err == nil:
				file.Status = Compressed
			case errors.Is(file.Err, errUnsupported), errors.Is(file.Err, errNotSmaller), errors.Is(file.Err, fs.ErrExist):
				file.Status = Skipped
			default:
				file.Status = Failed
			}
		}
		switch file.Status {
		case Compressed:
			result.Compressed++
			result.Saved += file.Before - file.After
		case Skipped:
			result.Skipped++
		case Failed:
			result.Failed++
		}
		if report != nil {
			report(file)
		}
	}
	return result, ctx.Err()
}

// KindForName reports the media kind of a file extension: "jpeg", "png",
// "webp", or "video" for supported files, "" for everything else. It mirrors
// the kind detection that ProcessDirectory applies to every directory entry.
func KindForName(ext string) string {
	if kind := kindForName(ext); kind != "" {
		return string(kind)
	}
	return ""
}

// OutputName returns the output file name for a source file of the given
// kind: videos are renamed to .mp4, images keep their original name. Unknown
// kinds keep the name unchanged, matching how unsupported files are skipped.
func OutputName(name, kind string) string {
	return outputName(name, mediaKind(kind))
}

// ProcessFile compresses one source file to dst with the same detection,
// compression, and outcome rules as ProcessDirectory: only a smaller, verified
// copy is published, an existing dst is never replaced, and the temporary
// encoding directory is removed even when the context is canceled. The status
// follows the batch semantics: Compressed for a published copy, Skipped for
// existing outputs, unsupported media, or not-smaller results, and Failed
// otherwise. A canceled context reports the context error.
func (t Processor) ProcessFile(ctx context.Context, src, dst string, quality int, preset string) (before, after int64, status Status, err error) {
	name := filepath.Base(src)
	kind := kindForName(filepath.Ext(name))
	if kind == "" {
		return 0, 0, Skipped, errors.New("unsupported extension")
	}
	info, err := os.Lstat(src)
	if err != nil {
		return 0, 0, Failed, err
	}
	if !info.Mode().IsRegular() {
		return 0, 0, Skipped, errors.New("not a regular file")
	}
	before, after, err = t.compress(ctx, src, dst, kind, quality, preset)
	switch {
	case ctx.Err() != nil:
		return before, after, Failed, ctx.Err()
	case err == nil:
		return before, after, Compressed, nil
	case errors.Is(err, errUnsupported), errors.Is(err, errNotSmaller), errors.Is(err, fs.ErrExist):
		return before, after, Skipped, err
	default:
		return before, after, Failed, err
	}
}

func outputName(name string, kind mediaKind) string {
	if kind != kindVideo {
		return name
	}
	return strings.TrimSuffix(name, filepath.Ext(name)) + ".mp4"
}

func (t Processor) compress(ctx context.Context, src, dst string, kind mediaKind, quality int, preset string) (before, after int64, err error) {
	switch _, err := os.Lstat(dst); {
	case err == nil:
		return 0, 0, fmt.Errorf("%w: output already exists", fs.ErrExist)
	case !errors.Is(err, fs.ErrNotExist):
		return 0, 0, err
	}
	original, err := os.Lstat(src)
	if err != nil {
		return 0, 0, err
	}
	if !original.Mode().IsRegular() {
		return 0, 0, fmt.Errorf("%w: not a regular file", errUnsupported)
	}
	input, err := t.inspect(ctx, src, kind)
	if err != nil {
		return 0, 0, err
	}

	dir, err := os.MkdirTemp(filepath.Dir(dst), ".v2kr-")
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()
	temp := filepath.Join(dir, "output"+kind.outputExtension())
	if _, err := commandOutput(ctx, t.ffmpeg, input.ffmpegArgs(src, temp, quality, preset)...); err != nil {
		return 0, 0, err
	}
	info, err := os.Stat(temp)
	if err != nil {
		return 0, 0, err
	}
	before, after = original.Size(), info.Size()
	if after >= before {
		return before, after, fmt.Errorf("%w (%d B -> %d B)", errNotSmaller, before, after)
	}
	if after == 0 {
		return before, after, errors.New("encoder created an empty file")
	}
	output, err := t.inspect(ctx, temp, kind)
	if err != nil {
		return before, after, fmt.Errorf("check compressed file: %w", err)
	}
	if err := input.validates(output); err != nil {
		return before, after, err
	}
	if err := publishNewFile(ctx, temp, dst); err != nil {
		return before, after, err
	}
	return before, after, nil
}
