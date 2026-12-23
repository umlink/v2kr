package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var errNotSmaller = errors.New("not smaller")

type totals struct {
	compressed int
	skipped    int
	failed     int
	saved      int64
}

func processDirectory(ctx context.Context, tools ffTools, input, output string, stdout, stderr io.Writer) (totals, error) {
	var result totals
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
	defer func() {
		fmt.Fprintf(stdout, "Compressed: %d | Skipped: %d | Failed: %d | Saved: %d B\n",
			result.compressed, result.skipped, result.failed, result.saved)
	}()

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		kind := kindForName(filepath.Ext(name))
		switch {
		case kind == "":
			result.skipped++
			fmt.Fprintf(stdout, "SKIPPED %q: unsupported extension\n", name)
		case !entry.Type().IsRegular():
			result.skipped++
			fmt.Fprintf(stdout, "SKIPPED %q: not a regular file\n", name)
		default:
			src := filepath.Join(input, name)
			dst := filepath.Join(output, outputName(name, kind))
			before, after, err := tools.compress(ctx, src, dst, kind)
			switch {
			case ctx.Err() != nil:
				return result, ctx.Err()
			case err == nil:
				result.compressed++
				result.saved += before - after
				fmt.Fprintf(stdout, "OK %q: %d B -> %d B\n", name, before, after)
			case errors.Is(err, errUnsupported), errors.Is(err, errNotSmaller), errors.Is(err, fs.ErrExist):
				result.skipped++
				fmt.Fprintf(stdout, "SKIPPED %q: %v\n", name, err)
			default:
				result.failed++
				fmt.Fprintf(stderr, "FAILED %q: %v\n", name, err)
			}
		}
	}
	return result, ctx.Err()
}

func outputName(name string, kind mediaKind) string {
	if kind != kindVideo {
		return name
	}
	return strings.TrimSuffix(name, filepath.Ext(name)) + ".mp4"
}

func (t ffTools) compress(ctx context.Context, src, dst string, kind mediaKind) (before, after int64, err error) {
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
	if _, err := commandOutput(ctx, t.ffmpeg, input.ffmpegArgs(src, temp)...); err != nil {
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
