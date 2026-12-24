package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/umlink/v2kr/internal/media"
)

// presetValue keeps --preset a controlled enumeration: an invalid value makes
// flag.Parse fail, which prints the error plus usage and exits with code 2.
type presetValue struct {
	value string
}

// An empty String lets the flag package distinguish the zero value from the
// registered default, so PrintDefaults shows "(default medium)" in --help.
func (p *presetValue) String() string {
	if p == nil {
		return ""
	}
	return p.value
}

func (p *presetValue) Set(raw string) error {
	if !media.IsValidVideoPreset(raw) {
		return fmt.Errorf("choose from %s", strings.Join(media.VideoPresets, ", "))
	}
	p.value = raw
	return nil
}

func Run(ctx context.Context, args []string, stdout, stderr io.Writer, lookPath func(string) (string, error)) int {
	if len(args) > 0 && args[0] == "batch" {
		args = args[1:]
	}
	flags := flag.NewFlagSet("v2kr batch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	output := flags.String("out", "v2kr", "directory for smaller copies, relative to the current directory")
	quality := flags.Int("quality", media.DefaultQuality, "quality from 1 to 100 (higher retains more detail; PNG unchanged)")
	flags.IntVar(quality, "q", media.DefaultQuality, "alias for --quality")
	preset := &presetValue{value: media.DefaultVideoPreset}
	flags.Var(preset, "preset", fmt.Sprintf("video encoding preset: %s (slower means smaller files; images ignore it)", strings.Join(media.VideoPresets, "|")))
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: v2kr batch [--out OUTPUT_DIR] [--quality 1-100 | -q 1-100] [--preset {fast|medium|slow|veryslow}] [INPUT_DIR]")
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
	if *quality < 1 || *quality > 100 {
		fmt.Fprintln(stderr, "--quality must be between 1 and 100")
		return 2
	}
	tools, err := media.FindTools(lookPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	input := "."
	if flags.NArg() == 1 {
		input = flags.Arg(0)
	}
	result, err := tools.ProcessDirectory(ctx, input, *output, *quality, preset.value, func(file media.FileResult) {
		switch file.Status {
		case media.Compressed:
			fmt.Fprintf(stdout, "OK %q: %d B -> %d B\n", file.Name, file.Before, file.After)
		case media.Skipped:
			fmt.Fprintf(stdout, "SKIPPED %q: %v\n", file.Name, file.Err)
		case media.Failed:
			fmt.Fprintf(stderr, "FAILED %q: %v\n", file.Name, file.Err)
		}
	})
	if result.Started {
		fmt.Fprintf(stdout, "Compressed: %d | Skipped: %d | Failed: %d | Saved: %d B\n", result.Compressed, result.Skipped, result.Failed, result.Saved)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if err != nil || result.Failed > 0 {
		return 1
	}
	return 0
}
