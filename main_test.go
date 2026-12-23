package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutputNames(t *testing.T) {
	for _, tt := range []struct {
		input string
		kind  mediaKind
		want  string
	}{
		{"我的照片.JPG", kindJPEG, "我的照片.JPG"},
		{"保留透明.PNG", kindPNG, "保留透明.PNG"},
		{"some.webp", kindWebP, "some.webp"},
		{"中文 文件.MOV", kindVideo, "中文 文件.mp4"},
		{"Same.MKV", kindVideo, "Same.mp4"},
		{"Same.MP4", kindVideo, "Same.mp4"},
	} {
		if got := outputName(tt.input, tt.kind); got != tt.want {
			t.Errorf("outputName(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestPublishNewFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "file.tmp")
	dst := filepath.Join(dir, "already exists")
	writeFile(t, src, "new")
	writeFile(t, dst, "original")
	if err := publishNewFile(context.Background(), src, dst); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("publish existing: %v", err)
	}
	assertContents(t, dst, "original")
	dst = filepath.Join(dir, "新 文件")
	if err := publishNewFile(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	assertContents(t, dst, "new")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dst = filepath.Join(dir, "cancelled")
	if err := publishNewFile(ctx, src, dst); !errors.Is(err, context.Canceled) {
		t.Fatalf("publish cancelled: %v", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("cancelled output still exists: %v", err)
	}
}

func TestAnimationGuards(t *testing.T) {
	pngChunk := func(name string) []byte { return append(append(make([]byte, 4), name...), make([]byte, 4)...) }
	webp := func(chunks []byte) []byte {
		raw := append([]byte("RIFF"), make([]byte, 4)...)
		raw = append(raw, "WEBP"...)
		raw = append(raw, chunks...)
		binary.LittleEndian.PutUint32(raw[4:8], uint32(len(raw)-8))
		return raw
	}
	for _, tt := range []struct {
		name string
		kind mediaKind
		data []byte
		want error
	}{
		{"apng", kindPNG, append([]byte("\x89PNG\r\n\x1a\n"), pngChunk("acTL")...), errUnsupported},
		{"static png", kindPNG, append([]byte("\x89PNG\r\n\x1a\n"), pngChunk("IDAT")...), nil},
		{"animated WebP flag", kindWebP, webp([]byte("VP8X\x01\x00\x00\x00\x02\x00")), errUnsupported},
		{"animated WebP chunk", kindWebP, webp([]byte("ANIM\x00\x00\x00\x00")), errUnsupported},
		{"animated WebP frame", kindWebP, webp([]byte("ANMF\x00\x00\x00\x00")), errUnsupported},
		{"static WebP", kindWebP, webp([]byte("VP8X\x01\x00\x00\x00\x10\x00VP8 \x00\x00\x00\x00")), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sample")
			if err := os.WriteFile(path, tt.data, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := rejectAnimation(path, tt.kind); !errors.Is(err, tt.want) {
				t.Fatalf("rejectAnimation = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestVideoClassification(t *testing.T) {
	video := streamInfo{Type: "video", Codec: "h264", Width: 128, Height: 96, PixelFormat: "yuv420p"}
	audio := streamInfo{Type: "audio", Codec: "aac"}
	subtitle := streamInfo{Type: "subtitle"}
	hdr := video
	hdr.ColorTransfer = "smpte2084"
	p10 := video
	p10.PixelFormat = "yuv420p10le"
	for _, tt := range []struct {
		name    string
		streams []streamInfo
		ok      bool
	}{
		{"SDR no audio", []streamInfo{video}, true},
		{"SDR one audio", []streamInfo{video, audio}, true},
		{"multiple video tracks", []streamInfo{video, video}, false},
		{"multiple audio tracks", []streamInfo{video, audio, audio}, false},
		{"subtitle", []streamInfo{video, subtitle}, false},
		{"PQ HDR", []streamInfo{hdr}, false},
		{"high bit depth", []streamInfo{p10}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var probe probeInfo
			probe.Streams = tt.streams
			probe.Format.Name = "mov,mp4,m4a,3gp,3g2,mj2"
			probe.Format.Duration = "1.250"
			result, err := probe.classify(kindVideo)
			if tt.ok {
				if err != nil || result.duration != 1.25 || ((result.audio != nil) != (len(tt.streams) == 2)) {
					t.Fatalf("result=%+v err=%v", result, err)
				}
			} else if !errors.Is(err, errUnsupported) {
				t.Fatalf("want unsupported, got %v", err)
			}
		})
	}
}

func TestBatchDefaultsWithRealPNG(t *testing.T) {
	tools, err := findTools(exec.LookPath)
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
	lookup := func(name string) (string, error) {
		if name == "ffprobe" {
			return tools.ffprobe, nil
		}
		return tools.ffmpeg, nil
	}

	code := run(context.Background(), []string{"batch"}, &stdout, &stderr, lookup)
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
	code = run(context.Background(), []string{"batch", "--out", outDir, dir}, &stdout, &stderr, lookup)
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

func assertContents(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("read %q: got %q, want %q; err=%v", path, data, want, err)
	}
}

func TestVideoTranscodeWithRealFFmpeg(t *testing.T) {
	ctx := context.Background()
	tools, err := findTools(exec.LookPath)
	if err != nil {
		t.Skip(err)
	}
	encoders, err := commandOutput(ctx, tools.ffmpeg, "-hide_banner", "-encoders")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(encoders, []byte("libx264")) || !bytes.Contains(encoders, []byte("ffv1")) {
		t.Skip("test needs FFmpeg with libx264 and ffv1")
	}
	for _, tt := range []struct {
		name  string
		audio bool
	}{
		{"声音 样本.mkv", true},
		{"静音 样本.mov", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			inDir := filepath.Join(home, "in")
			outDir := filepath.Join(home, "out")
			if err := os.Mkdir(inDir, 0o755); err != nil {
				t.Fatal(err)
			}
			input := filepath.Join(inDir, tt.name)
			args := []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "testsrc2=size=160x120:rate=12"}
			if tt.audio {
				args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100", "-t", "1",
					"-c:v", "ffv1", "-c:a", "pcm_s16le")
			} else {
				args = append(args, "-t", "1", "-c:v", "libx264", "-crf", "0", "-pix_fmt", "yuv420p")
			}
			args = append(args, input)
			if _, err := commandOutput(ctx, tools.ffmpeg, args...); err != nil {
				t.Fatalf("generate test video: %v", err)
			}
			var stdout, stderr bytes.Buffer
			result, err := processDirectory(ctx, tools, inDir, outDir, &stdout, &stderr)
			if err != nil || result.compressed != 1 || result.saved <= 0 {
				t.Fatalf("result=%+v err=%v stdout=%s stderr=%s", result, err, &stdout, &stderr)
			}
			out := filepath.Join(outDir, outputName(tt.name, kindVideo))
			info, err := tools.inspect(ctx, out, kindVideo)
			if err != nil || info.video.Codec != "h264" || info.video.PixelFormat != "yuv420p" ||
				(info.audio != nil) != tt.audio || (info.audio != nil && info.audio.Codec != "aac") {
				t.Fatalf("probe %+v err=%v", info, err)
			}
			if _, err := commandOutput(ctx, tools.ffmpeg, "-v", "error", "-xerror", "-nostdin", "-i", out,
				"-f", "null", "-"); err != nil {
				t.Fatalf("decode result: %v", err)
			}
		})
	}
}
