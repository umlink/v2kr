package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	tools, err := FindTools(exec.LookPath)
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
			result, err := tools.ProcessDirectory(ctx, inDir, outDir, DefaultQuality, DefaultVideoPreset, nil)
			if err != nil || result.Compressed != 1 || result.Saved <= 0 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			out := filepath.Join(outDir, outputName(tt.name, kindVideo))
			info, err := tools.inspect(ctx, out, kindVideo)
			if err != nil || info.video.Codec != "h264" || info.video.PixelFormat != "yuv420p" ||
				(info.audio != nil) != tt.audio || (info.audio != nil && info.audio.Codec != "aac") {
				t.Fatalf("probe %+v err=%v", info, err)
			}
			if info.audio != nil && info.audio.Channels != 1 {
				t.Errorf("sine source is mono, got %d channels", info.audio.Channels)
			}
			if _, err := commandOutput(ctx, tools.ffmpeg, "-v", "error", "-xerror", "-nostdin", "-i", out,
				"-f", "null", "-"); err != nil {
				t.Fatalf("decode result: %v", err)
			}
		})
	}
}

func TestEncoderQualityMapping(t *testing.T) {
	for _, tt := range []struct {
		kind   mediaKind
		flag   string
		values [3]string
	}{
		{kindJPEG, "-q:v", [3]string{"31", "3", "2"}},
		{kindPNG, "-compression_level", [3]string{"9", "9", "9"}},
		{kindWebP, "-quality", [3]string{"1", "80", "100"}},
		{kindVideo, "-crf", [3]string{"40", "23", "16"}},
	} {
		for i, quality := range []int{1, DefaultQuality, 100} {
			args := (mediaInfo{kind: tt.kind}).ffmpegArgs("source", "target", quality, DefaultVideoPreset)
			index := slices.Index(args, tt.flag)
			if index < 0 || index == len(args)-1 || args[index+1] != tt.values[i] {
				t.Errorf("%s quality=%d: want %s %s, got %v", tt.kind, quality, tt.flag, tt.values[i], args)
			}
		}
	}
}

func assertArgValue(t *testing.T, args []string, flag, want string) {
	t.Helper()
	index := slices.Index(args, flag)
	if index < 0 || index == len(args)-1 || args[index+1] != want {
		t.Errorf("want %s %s, got %v", flag, want, args)
	}
}

func TestWebPCompressionLevel(t *testing.T) {
	args := (mediaInfo{kind: kindWebP}).ffmpegArgs("source", "target", DefaultQuality, "")
	assertArgValue(t, args, "-compression_level", "6")
}

func TestVideoPresetPassThrough(t *testing.T) {
	for _, preset := range VideoPresets {
		args := (mediaInfo{kind: kindVideo}).ffmpegArgs("source", "target", DefaultQuality, preset)
		assertArgValue(t, args, "-preset", preset)
	}
	args := (mediaInfo{kind: kindVideo}).ffmpegArgs("source", "target", DefaultQuality, "")
	assertArgValue(t, args, "-preset", DefaultVideoPreset)
}

func TestDefaultVideoArgsMatchBaseline(t *testing.T) {
	want := []string{"-hide_banner", "-v", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file",
		"-i", "source", "-map", "0:0", "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-crf", "23", "-preset", "medium", "-movflags", "+faststart", "target"}
	got := (mediaInfo{kind: kindVideo, video: streamInfo{Index: 0}}).ffmpegArgs("source", "target", DefaultQuality, DefaultVideoPreset)
	if !slices.Equal(got, want) {
		t.Errorf("default preset changed the baseline video args:\n got %v\nwant %v", got, want)
	}
}

func TestAudioBitrateByChannels(t *testing.T) {
	for _, tt := range []struct {
		channels int
		want     string
	}{
		{1, "96k"},
		{2, "128k"},
		{6, "128k"},
		{0, "128k"},
	} {
		info := mediaInfo{kind: kindVideo, audio: &streamInfo{Index: 1, Channels: tt.channels}}
		args := info.ffmpegArgs("source", "target", DefaultQuality, DefaultVideoPreset)
		assertArgValue(t, args, "-b:a", tt.want)
	}
	silent := mediaInfo{kind: kindVideo}
	if slices.Contains(silent.ffmpegArgs("source", "target", DefaultQuality, DefaultVideoPreset), "-b:a") {
		t.Errorf("silent video must not get an audio bitrate")
	}
}

func TestFindPortableMediaTools(t *testing.T) {
	base := t.TempDir()
	exe := filepath.Join(base, "v2kr")
	bin := filepath.Join(base, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	findSystem := func(name string) (string, error) { return filepath.Join(base, "system", name), nil }
	fallback, err := findToolsAt(exe, findSystem)
	if err != nil || fallback.ffmpeg != filepath.Join(base, "system", "ffmpeg") {
		t.Fatalf("PATH fallback = %+v, error %v", fallback, err)
	}

	ffmpeg, ffprobe := filepath.Join(bin, toolFilename("ffmpeg")), filepath.Join(bin, toolFilename("ffprobe"))
	if err := os.WriteFile(ffmpeg, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	neverFind := func(name string) (string, error) { t.Fatalf("unexpected PATH lookup for %s", name); return "", nil }
	if _, err := findToolsAt(exe, neverFind); err == nil || !strings.Contains(err.Error(), "incomplete media bundle") {
		t.Fatalf("incomplete bundle error = %v", err)
	}
	if err := os.WriteFile(ffprobe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	bundled, err := findToolsAt(exe, neverFind)
	if err != nil || bundled.ffmpeg != ffmpeg || bundled.ffprobe != ffprobe {
		t.Fatalf("portable tools = %+v, error %v", bundled, err)
	}
}
