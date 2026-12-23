# v2kr

Batch-compress photos and videos locally. v2kr writes only smaller copies and never overwrites originals or existing outputs.

## Run

Install Go 1.23 or later to build, and put both FFmpeg and ffprobe on your PATH. The FFmpeg build needs the MJPEG, PNG, libwebp, libx264 and AAC encoders for the corresponding formats. v2kr does not bundle either program.

```powershell
go build -o v2kr.exe .
.\v2kr.exe batch
.\v2kr.exe batch "D:\待 压缩"
.\v2kr.exe batch --out "D:\压缩后" "D:\待 压缩"
```

The input defaults to the current directory. The output defaults to a folder named **v2kr in the current directory**, even when the input is elsewhere. If a file named v2kr already occupies that path (for example, a Unix build named v2kr), use --out to pick a different output directory or put the executable on PATH in a different directory.

## What it processes

| Inputs | Output |
| --- | --- |
| JPEG/JPG, static PNG and WebP | Same format and exact filename, including the extension and its case. PNG and WebP can retain transparency. |
| Ordinary SDR MP4, MOV and MKV | H.264 MP4 with a widely supported yuv420p pixel format, plus AAC when the input has an audio stream. The stem is unchanged; the extension is .mp4. |
| Animated images, HEIC, HDR/high-bit-depth video, multiple audio/video tracks, subtitles | Skipped rather than flattened, tone-mapped, or silently stripped. |

The scan is nonrecursive and processes one regular file at a time. Unsupported inputs, outputs that are not smaller, and already existing target names are skipped. If multiple inputs map to the same output, the first one that writes it wins; subsequent files are skipped. Source metadata such as EXIF and color profiles is not guaranteed to carry over; orientation depends on whether FFmpeg recognizes the input rotation. Output video dimensions may be padded by one pixel if odd. Video is re-encoded at CRF 23, so size reduction and quality vary by source; this is not a target size.

A file error does not stop the rest of the batch. Exit codes: 0 for a completed batch without file errors (skips are not errors), 1 for failures, 2 for invalid arguments or unavailable tools, 130 on Ctrl+C. Cancellation does not remove completed files. Encoders run on local files only, with no uploads.

## Tests

Run go test ./... and go vet ./.... Integration tests with real media require FFmpeg and ffprobe on PATH; they generate temporary fixtures without sample media in the repository.
