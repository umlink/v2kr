package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, exec.LookPath)
	cancel()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, lookPath func(string) (string, error)) int {
	if len(args) > 0 && args[0] == "batch" {
		args = args[1:]
	}
	flags := flag.NewFlagSet("v2kr batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	output := flags.String("out", "v2kr", "directory for smaller copies, relative to the current directory")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: v2kr batch [--out OUTPUT_DIR] [INPUT_DIR]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 || *output == "" {
		flags.Usage()
		return 2
	}
	tools, err := findTools(lookPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	input := "."
	if flags.NArg() == 1 {
		input = flags.Arg(0)
	}
	result, err := processDirectory(ctx, tools, input, *output, stdout, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if err != nil || result.failed > 0 {
		return 1
	}
	return 0
}

type ffTools struct {
	ffmpeg  string
	ffprobe string
}

func findTools(lookPath func(string) (string, error)) (ffTools, error) {
	var tools ffTools
	for _, tool := range []struct {
		name string
		dest *string
	}{{"ffmpeg", &tools.ffmpeg}, {"ffprobe", &tools.ffprobe}} {
		path, err := lookPath(tool.name)
		if err != nil {
			return ffTools{}, fmt.Errorf("%s not available on PATH: %w", tool.name, err)
		}
		*tool.dest, err = filepath.Abs(path)
		if err != nil {
			return ffTools{}, err
		}
	}
	return tools, nil
}
