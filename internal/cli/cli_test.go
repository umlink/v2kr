package cli

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/umlink/v2kr/internal/media"
)

func TestBatchDefaultsWithRealPNG(t *testing.T) {
	_, err := media.FindTools(exec.LookPath)
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	// Run serially: this explicitly tests which directory the command treats as cwd.
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	}()
	img := image.NewNRGBA(image.Rect(0, 0, 128, 96))
	for y := 0; y < 96; y++ {
		for x := 0; x < 128; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 110, B: 210, A: uint8((x / 32) * 85)})
		}
	}
	name := "透明 sample.PNG"
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	writeErr := enc.Encode(f, img)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(dir, "not-a-photo.jpg"), "not a jpg")
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "nested", "not-visited.jpg"), "not a jpg")
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"batch"}, &stdout, &stderr, exec.LookPath)
	if code != 1 || !strings.Contains(stdout.String(), "Compressed: 1 | Skipped: 0 | Failed: 1") ||
		!strings.Contains(stderr.String(), "not-a-photo.jpg") || strings.Contains(stderr.String(), "not-visited.jpg") {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, &stdout, &stderr)
	}
	outDir := filepath.Join(dir, "v2kr")
	outFile := filepath.Join(outDir, name)
	entries, err := os.ReadDir(outDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != name {
		t.Fatalf("output entries=%v err=%v", entries, err)
	}

	got, err := os.Open(outFile)
	if err != nil {
		t.Fatal(err)
	}
	outImage, decodeErr := png.Decode(got)
	if err := errors.Join(decodeErr, got.Close()); err != nil {
		t.Fatal(err)
	}
	for _, x := range []int{1, 40, 75, 120} {
		_, _, _, alpha := outImage.At(x, 64).RGBA()
		_, _, _, original := img.At(x, 64).RGBA()
		if alpha != original {
			t.Errorf("alpha at x=%d: got %d want %d", x, alpha, original)
		}
	}

	before, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run(context.Background(), []string{"batch", "--q", "65", "--out", outDir, dir}, &stdout, &stderr, exec.LookPath)
	after, err := os.ReadFile(outFile)
	if err != nil || code != 1 || !strings.Contains(stdout.String(), "output already exists") || !bytes.Equal(before, after) {
		t.Fatalf("re-run exit=%d stdout=%s stderr=%s read err=%v", code, &stdout, &stderr, err)
	}
}

func writeFile(t *testing.T, name, contents string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidQualityFailsBeforeLookingUpTools(t *testing.T) {
	for _, args := range [][]string{
		{"--quality", "0"}, {"--quality", "-1"}, {"--quality", "101"},
		{"--quality", "bad"}, {"--quality"}, {"--quality="},
		{"-q", "0"}, {"--q", "101"}, {"-q"}, {"--q="},
	} {
		var stderr bytes.Buffer
		lookup := func(string) (string, error) {
			t.Fatalf("tool lookup happened with invalid arguments %v", args)
			return "", nil
		}
		if code := Run(context.Background(), args, &bytes.Buffer{}, &stderr, lookup); code != 2 || !strings.Contains(stderr.String(), "quality") {
			t.Fatalf("args=%v exit=%d stderr=%s", args, code, &stderr)
		}
	}
}

func TestInvalidPresetFailsBeforeLookingUpTools(t *testing.T) {
	for _, args := range [][]string{
		{"--preset", "foo"}, {"--preset", "ultrafast"}, {"--preset", "Placebo"}, {"--preset"}, {"--preset="},
	} {
		var stderr bytes.Buffer
		lookup := func(string) (string, error) {
			t.Fatalf("tool lookup happened with invalid arguments %v", args)
			return "", nil
		}
		if code := Run(context.Background(), args, &bytes.Buffer{}, &stderr, lookup); code != 2 || !strings.Contains(stderr.String(), "preset") {
			t.Fatalf("args=%v exit=%d stderr=%s", args, code, &stderr)
		}
	}
}

func TestValidPresetReachesToolLookup(t *testing.T) {
	for _, preset := range media.VideoPresets {
		var stderr bytes.Buffer
		looked := false
		code := Run(context.Background(), []string{"--preset", preset}, &bytes.Buffer{}, &stderr, func(string) (string, error) {
			looked = true
			return "", errors.New("test stops before media processing")
		})
		if code != 2 || !looked {
			t.Fatalf("preset=%s exit=%d did not reach tool lookup: %s", preset, code, &stderr)
		}
	}
}

func TestUsageMentionsPreset(t *testing.T) {
	var stderr bytes.Buffer
	if code := Run(context.Background(), []string{"--help"}, &bytes.Buffer{}, &stderr, nil); code != 0 {
		t.Fatalf("--help exit=%d", code)
	}
	if !strings.Contains(stderr.String(), "--preset {fast|medium|slow|veryslow}") {
		t.Fatalf("usage is missing the preset enumeration: %s", &stderr)
	}
	if !strings.Contains(stderr.String(), "(default medium)") {
		t.Fatalf("usage is missing the preset default: %s", &stderr)
	}
}

func TestQualityAliases(t *testing.T) {
	for _, args := range [][]string{
		{"-q", "65"},
		{"--q", "65"},
		{"-q=65"},
		{"--quality", "0", "--q", "80"},
	} {
		var stderr bytes.Buffer
		looked := false
		code := Run(context.Background(), args, &bytes.Buffer{}, &stderr, func(string) (string, error) {
			looked = true
			return "", errors.New("test stops before media processing")
		})
		if code != 2 || !looked {
			t.Fatalf("args=%v exit=%d did not reach tool lookup: %s", args, code, &stderr)
		}
	}
}
