package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

var errUnsupported = errors.New("unsupported media")

type mediaKind string

const (
	kindJPEG  mediaKind = "jpeg"
	kindPNG   mediaKind = "png"
	kindWebP  mediaKind = "webp"
	kindVideo mediaKind = "video"
)

type streamInfo struct {
	Index          int    `json:"index"`
	Type           string `json:"codec_type"`
	Codec          string `json:"codec_name"`
	PixelFormat    string `json:"pix_fmt"`
	ColorPrimaries string `json:"color_primaries"`
	ColorTransfer  string `json:"color_transfer"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	Channels       int    `json:"channels"`
	Disposition    struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
	SideData []struct {
		Type     string `json:"side_data_type"`
		Rotation int    `json:"rotation"`
	} `json:"side_data_list"`
}

type probeInfo struct {
	Streams []streamInfo `json:"streams"`
	Format  struct {
		Name     string            `json:"format_name"`
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

type mediaInfo struct {
	kind     mediaKind
	video    streamInfo
	audio    *streamInfo
	duration float64
}

func kindForName(ext string) mediaKind {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return kindJPEG
	case ".png":
		return kindPNG
	case ".webp":
		return kindWebP
	case ".mp4", ".mov", ".mkv":
		return kindVideo
	default:
		return ""
	}
}

func (k mediaKind) outputExtension() string {
	switch k {
	case kindJPEG:
		return ".jpg"
	case kindPNG:
		return ".png"
	case kindWebP:
		return ".webp"
	default:
		return ".mp4"
	}
}

func (t Processor) inspect(ctx context.Context, path string, kind mediaKind) (mediaInfo, error) {
	if err := rejectAnimation(path, kind); err != nil {
		return mediaInfo{}, err
	}
	raw, err := commandOutput(ctx, t.ffprobe, "-v", "error", "-show_streams", "-show_format", "-of", "json", "-protocol_whitelist", "file", "-i", path)
	if err != nil {
		return mediaInfo{}, err
	}
	var p probeInfo
	if err := json.Unmarshal(raw, &p); err != nil {
		return mediaInfo{}, fmt.Errorf("read ffprobe result: %w", err)
	}
	return p.classify(kind)
}

func (p probeInfo) classify(kind mediaKind) (mediaInfo, error) {
	m := mediaInfo{kind: kind}
	videoCount := 0
	for _, s := range p.Streams {
		switch s.Type {
		case "video":
			videoCount++
			m.video = s
		case "audio":
			if m.audio != nil {
				return m, fmt.Errorf("%w: multiple audio tracks", errUnsupported)
			}
			track := s
			m.audio = &track
		case "subtitle", "attachment":
			return m, fmt.Errorf("%w: %s track", errUnsupported, s.Type)
		}
	}
	if videoCount > 1 {
		return m, fmt.Errorf("%w: multiple video tracks", errUnsupported)
	}
	if videoCount != 1 || m.video.Width < 1 || m.video.Height < 1 || m.video.Disposition.AttachedPic != 0 {
		return m, fmt.Errorf("no usable picture or video stream")
	}
	if kind != kindVideo {
		wantCodec := map[mediaKind]string{kindJPEG: "mjpeg", kindPNG: "png", kindWebP: "webp"}[kind]
		if m.video.Codec != wantCodec || m.audio != nil {
			return m, fmt.Errorf("%w: not a static %s image", errUnsupported, kind)
		}
		return m, nil
	}
	if !containsFormat(p.Format.Name, "mov", "mp4", "matroska") {
		return m, fmt.Errorf("%w: not an MP4, MOV, or MKV container", errUnsupported)
	}
	switch strings.ToLower(strings.TrimSpace(p.Format.Tags["major_brand"])) {
	case "heic", "heix", "hevc", "hevx", "heim", "heis", "hevm", "hevs", "mif1", "msf1", "heif", "avif", "avis":
		return m, fmt.Errorf("%w: HEIF/AVIF container", errUnsupported)
	}
	if !isSDR(m.video) {
		return m, fmt.Errorf("%w: HDR, high bit depth, or unsupported video pixel format", errUnsupported)
	}
	duration, err := strconv.ParseFloat(p.Format.Duration, 64)
	if err != nil || duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return m, fmt.Errorf("unknown video duration")
	}
	m.duration = duration
	return m, nil
}

func containsFormat(list string, supported ...string) bool {
	for _, format := range strings.Split(list, ",") {
		for _, allowed := range supported {
			if format == allowed {
				return true
			}
		}
	}
	return false
}

func isSDR(s streamInfo) bool {
	switch s.ColorTransfer {
	case "smpte2084", "arib-std-b67":
		return false
	}
	if s.ColorPrimaries == "bt2020" {
		return false
	}
	for _, d := range s.SideData {
		name := strings.ToLower(d.Type)
		for _, flag := range []string{"dovi", "dolby vision", "hdr", "mastering display", "content light"} {
			if strings.Contains(name, flag) {
				return false
			}
		}
	}
	switch s.PixelFormat {
	case "yuv420p", "yuvj420p", "yuv422p", "yuvj422p", "yuv444p", "yuvj444p",
		"yuyv422", "uyvy422", "nv12", "nv21", "rgb24", "bgr24", "gbrp", "gray", "rgb0", "bgr0", "0rgb", "0bgr":
		return true
	default:
		return false
	}
}

const DefaultQuality = 80

// The default maps to the original encoder settings. Interpolate on either
// side so higher quality never asks either quantizer for more compression.
func scaleQuality(quality, low, normal, high int) int {
	if quality <= DefaultQuality {
		const width = DefaultQuality - 1
		return (low*(DefaultQuality-quality) + normal*(quality-1) + width/2) / width
	}
	const width = 100 - DefaultQuality
	return (normal*(100-quality) + high*(quality-DefaultQuality) + width/2) / width
}

func (m mediaInfo) ffmpegArgs(src, dst string, quality int, preset string) []string {
	args := []string{"-hide_banner", "-v", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file", "-i", src, "-map", "0:" + strconv.Itoa(m.video.Index)}
	switch m.kind {
	case kindJPEG:
		args = append(args, "-frames:v", "1", "-c:v", "mjpeg", "-q:v", strconv.Itoa(scaleQuality(quality, 31, 3, 2)), "-update", "1")
	case kindPNG:
		args = append(args, "-frames:v", "1", "-c:v", "png", "-compression_level", "9", "-update", "1")
	case kindWebP:
		args = append(args, "-frames:v", "1", "-c:v", "libwebp", "-quality", strconv.Itoa(quality), "-compression_level", "6")
	case kindVideo:
		if !IsValidVideoPreset(preset) {
			preset = DefaultVideoPreset
		}
		args = append(args, "-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2", "-c:v", "libx264", "-pix_fmt", "yuv420p",
			"-crf", strconv.Itoa(scaleQuality(quality, 40, 23, 16)), "-preset", preset, "-movflags", "+faststart")
		if m.audio != nil {
			args = append(args, "-map", "0:"+strconv.Itoa(m.audio.Index), "-c:a", "aac", "-b:a", audioBitrate(m.audio))
		}
	}
	return append(args, dst)
}

// Preset values for video encoding. They are a curated subset of the libx264
// preset names: slower presets trade encoding time for smaller files, and the
// default matches the historical behavior.
const DefaultVideoPreset = "medium"

var VideoPresets = []string{"fast", "medium", "slow", "veryslow"}

func IsValidVideoPreset(preset string) bool {
	return slices.Contains(VideoPresets, preset)
}

// Mono audio tracks reach transparent quality well below the stereo bitrate.
// Unknown channel counts conservatively keep the stereo bitrate.
func audioBitrate(audio *streamInfo) string {
	if audio != nil && audio.Channels == 1 {
		return "96k"
	}
	return "128k"
}

func (m mediaInfo) validates(out mediaInfo) error {
	if m.kind != kindVideo {
		return nil
	}
	if out.video.Codec != "h264" || out.video.PixelFormat != "yuv420p" {
		return fmt.Errorf("output is not H.264 yuv420p")
	}
	if (m.audio == nil) != (out.audio == nil) || (out.audio != nil && out.audio.Codec != "aac") {
		return fmt.Errorf("unexpected output audio")
	}
	if math.Abs(m.duration-out.duration) > .25 {
		return fmt.Errorf("unexpected output duration: %.3fs (input %.3fs)", out.duration, m.duration)
	}
	return nil
}

func commandOutput(ctx context.Context, path string, args ...string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, path, args...).Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil {
		return output, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if detail := strings.TrimSpace(string(exitErr.Stderr)); detail != "" {
			return nil, fmt.Errorf("%w: %s", err, detail)
		}
	}
	return nil, err
}

type Processor struct {
	ffmpeg  string
	ffprobe string
}

func FindTools(lookPath func(string) (string, error)) (Processor, error) {
	executable, _ := os.Executable()
	if executable != "" {
		if resolved, err := filepath.EvalSymlinks(executable); err == nil {
			executable = resolved
		}
	}
	return findToolsAt(executable, lookPath)
}

func findToolsAt(executable string, lookPath func(string) (string, error)) (Processor, error) {
	if executable != "" {
		bundle := filepath.Join(filepath.Dir(executable), "bin")
		ffmpeg, ffprobe := filepath.Join(bundle, toolFilename("ffmpeg")), filepath.Join(bundle, toolFilename("ffprobe"))
		hasFFmpeg, err := bundledToolExists(ffmpeg)
		if err != nil {
			return Processor{}, err
		}
		hasFFprobe, err := bundledToolExists(ffprobe)
		if err != nil {
			return Processor{}, err
		}
		if hasFFmpeg || hasFFprobe {
			if !hasFFmpeg || !hasFFprobe {
				return Processor{}, fmt.Errorf("incomplete media bundle at %s: keep both FFmpeg and ffprobe alongside v2kr", bundle)
			}
			return Processor{ffmpeg: ffmpeg, ffprobe: ffprobe}, nil
		}
	}

	var tools Processor
	for _, tool := range []struct {
		name string
		dest *string
	}{{"ffmpeg", &tools.ffmpeg}, {"ffprobe", &tools.ffprobe}} {
		path, err := lookPath(tool.name)
		if err != nil {
			return Processor{}, fmt.Errorf("%s not available on PATH: %w (use the portable v2kr release or install FFmpeg)", tool.name, err)
		}
		*tool.dest, err = filepath.Abs(path)
		if err != nil {
			return Processor{}, err
		}
	}
	return tools, nil
}

func bundledToolExists(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0) {
		return false, fmt.Errorf("bundled media tool is not executable: %s", path)
	}
	return true, nil
}

func toolFilename(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
