# v2kr

Batch-compress photos and videos locally. v2kr writes only smaller copies and never overwrites originals or existing outputs.

## Install on Windows x64

Download [`v2kr-windows-amd64.exe`](https://github.com/umlink/v2kr/releases/latest/download/v2kr-windows-amd64.exe) from GitHub Releases. No clone or Go installation is required. The matching [SHA-256 checksum file](https://github.com/umlink/v2kr/releases/latest/download/v2kr-windows-amd64.exe.sha256) lets you verify the download. FFmpeg and ffprobe are separate runtime dependencies. On Windows, install them with `winget install -e --id Gyan.FFmpeg --source winget`, then reopen PowerShell.

### Copy this to an AI assistant with terminal access

```text
请在当前 Windows x64 电脑上安装 v2kr，不要克隆仓库，也不要安装 Go。
1. 从 https://github.com/umlink/v2kr/releases 获取最新正式版的 v2kr-windows-amd64.exe 和同一版本的 v2kr-windows-amd64.exe.sha256。只从该官方仓库下载。用 PowerShell Get-FileHash -Algorithm SHA256 比对；不一致或缺少附件就停止并说明。
2. 安装到 %LOCALAPPDATA%\v2kr\bin\v2kr.exe。将该目录追加到 Windows 用户 Path（不要覆盖原条目），并更新当前 PowerShell 的 Path。如果目标已有不同版本，先说明再替换。
3. 检查 ffmpeg 和 ffprobe。任一缺失时执行 winget install -e --id Gyan.FFmpeg --source winget，必要时重开 PowerShell。
4. 验证 ffmpeg -version、ffprobe -version、v2kr batch --help，并告诉我安装路径。不要扫描、压缩或修改我的媒体文件。
```

Already have Go 1.23 or later? `go install github.com/umlink/v2kr@latest` is an alternative. Add Go's binary directory to PATH if needed. Your FFmpeg build needs the MJPEG, PNG, libwebp, libx264 and AAC encoders for the corresponding formats.

## Run

```powershell
v2kr batch
v2kr batch --quality 65 "D:\待 压缩"
v2kr batch --out "D:\压缩后" "D:\待 压缩"
```

The input defaults to the current directory. The output defaults to a folder named **v2kr in the current directory**, even when the input is elsewhere. If a file named v2kr already occupies that path (for example, a Unix build named v2kr), use --out to pick a different output directory or put the executable on PATH in a different directory.

## What it processes

| Inputs | Output |
| --- | --- |
| JPEG/JPG, static PNG and WebP | Same format and exact filename, including the extension and its case. PNG and WebP can retain transparency. |
| Ordinary SDR MP4, MOV and MKV | H.264 MP4 with a widely supported yuv420p pixel format, plus AAC when the input has an audio stream. The stem is unchanged; the extension is .mp4. |
| Animated images, HEIC, HDR/high-bit-depth video, multiple audio/video tracks, subtitles | Skipped rather than flattened, tone-mapped, or silently stripped. |

The scan is nonrecursive and processes one regular file at a time. Unsupported inputs, outputs that are not smaller, and already existing target names are skipped. If multiple inputs map to the same output, the first one that writes it wins; subsequent files are skipped. Source metadata such as EXIF and color profiles is not guaranteed to carry over; orientation depends on whether FFmpeg recognizes the input rotation. Output video dimensions may be padded by one pixel if odd. `--quality` accepts integers from 1 to 100; the default is 80 and matches the original settings (JPEG qscale 3, WebP 80, H.264 CRF 23). Higher values retain more detail for JPEG, WebP and video; they do not set a target size or imply lossless encoding. PNG remains lossless at any quality value. A result that is not smaller is skipped.

A file error does not stop the rest of the batch. Exit codes: 0 for a completed batch without file errors (skips are not errors), 1 for failures, 2 for invalid arguments or unavailable tools, 130 on Ctrl+C. Cancellation does not remove completed files. Encoders run on local files only, with no uploads.

## Tests

Run go test ./... and go vet ./.... Integration tests with real media require FFmpeg and ffprobe on PATH; they generate temporary fixtures without sample media in the repository.

## Project layout

- `main.go` is the entry point; it remains at the module root for `go install`.
- `internal/cli` parses flags and prints batch results.
- `internal/media` handles media probes, encoding, batch processing and safe output.
