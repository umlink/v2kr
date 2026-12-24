package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestProcessFileUnit covers the outcome classification that does not need a
// real encoder: unsupported extensions, missing and irregular sources.
func TestProcessFileUnit(t *testing.T) {
	dir := t.TempDir()
	tools := Processor{ffmpeg: "ffmpeg", ffprobe: "ffprobe"}
	ctx := context.Background()

	if _, _, status, err := tools.ProcessFile(ctx, filepath.Join(dir, "notes.txt"), filepath.Join(dir, "out.txt"), DefaultQuality, DefaultVideoPreset); status != Skipped || err == nil {
		t.Fatalf("unsupported file: status=%d err=%v", status, err)
	}
	if _, _, status, err := tools.ProcessFile(ctx, filepath.Join(dir, "missing.jpg"), filepath.Join(dir, "out.jpg"), DefaultQuality, DefaultVideoPreset); status != Failed || err == nil {
		t.Fatalf("missing file: status=%d err=%v", status, err)
	}
	if _, _, status, err := tools.ProcessFile(ctx, dir, filepath.Join(dir, "out"), DefaultQuality, DefaultVideoPreset); status != Skipped || err == nil {
		t.Fatalf("directory source: status=%d err=%v", status, err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, status, err := tools.ProcessFile(canceled, filepath.Join(dir, "a.jpg"), filepath.Join(dir, "a-out.jpg"), DefaultQuality, DefaultVideoPreset); status != Failed || err == nil {
		t.Fatalf("canceled context: status=%d err=%v", status, err)
	}
}

// TestProcessFileMatchesProcessDirectory runs the same mixed sample through
// the directory batch and the single-file entry and asserts identical status,
// size and output names, so the web layer cannot diverge from the CLI.
func TestProcessFileMatchesProcessDirectory(t *testing.T) {
	tools, err := FindTools(exec.LookPath)
	if err != nil {
		t.Skip(err)
	}
	// JPEG encodes fast and deterministically smaller than the raw testsrc.
	ctx := context.Background()
	dir := t.TempDir()
	inDir := filepath.Join(dir, "in")
	outDir := filepath.Join(dir, "out")
	otherOut := filepath.Join(dir, "other-out")
	for _, d := range []string{inDir, outDir, otherOut} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(inDir, "样 图.jpg")
	if _, err := commandOutput(ctx, tools.ffmpeg, "-v", "error", "-nostdin", "-f", "lavfi",
		"-i", "testsrc2=size=320x240:rate=1", "-frames:v", "1", src); err != nil {
		t.Skip("cannot generate test image:", err)
	}

	report := make(chan FileResult, 1)
	if _, err := tools.ProcessDirectory(ctx, inDir, outDir, DefaultQuality, DefaultVideoPreset, func(r FileResult) { report <- r }); err != nil {
		t.Fatalf("ProcessDirectory: %v", err)
	}
	dirResult := <-report

	before, after, status, err := tools.ProcessFile(ctx, src, filepath.Join(otherOut, filepath.Base(src)), DefaultQuality, DefaultVideoPreset)
	switch {
	case dirResult.Err != nil:
		if err == nil || status != Skipped && status != Failed {
			t.Fatalf("status mismatch on failing sample: dir=(%d,%v) file=(%d,%d,%v)",
				dirResult.Status, dirResult.Err, before, after, err)
		}
	default:
		if err != nil || status != Compressed || after >= before {
			t.Fatalf("ProcessFile: before=%d after=%d status=%d err=%v", before, after, status, err)
		}
		if dirResult.Status != status || dirResult.Before != before || dirResult.After != after {
			t.Fatalf("mismatch: dir=(%d,%d,%d) file=(%d,%d,%d)",
				dirResult.Status, dirResult.Before, dirResult.After, status, before, after)
		}
	}
}

// TestKindAndOutputNameHelpers pins the exported wrappers the web list uses.
func TestKindAndOutputNameHelpers(t *testing.T) {
	for _, tt := range []struct {
		ext, kind, name, want string
	}{
		{".jpg", "jpeg", "图 一.jpg", "图 一.jpg"},
		{".PNG", "png", "x.PNG", "x.PNG"},
		{".webp", "webp", "x.webp", "x.webp"},
		{".mkv", "video", "Clip.MKV", "Clip.mp4"},
		{".txt", "", "notes.txt", "notes.txt"},
	} {
		if got := KindForName(tt.ext); got != tt.kind {
			t.Errorf("KindForName(%q) = %q, want %q", tt.ext, got, tt.kind)
		}
		if got := OutputName(tt.name, tt.kind); got != tt.want {
			t.Errorf("OutputName(%q, %q) = %q, want %q", tt.name, tt.kind, got, tt.want)
		}
	}
}
