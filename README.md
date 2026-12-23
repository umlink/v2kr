# v2kr

Batch-compress photos and videos locally. v2kr writes only smaller copies and never overwrites originals or existing outputs.

## Install without extra software

Choose a portable ZIP from [GitHub Releases](https://github.com/umlink/v2kr/releases):

| System | Download |
| --- | --- |
| Windows x64 | [`v2kr-windows-amd64.zip`](https://github.com/umlink/v2kr/releases/latest/download/v2kr-windows-amd64.zip) |
| macOS Apple Silicon (M-series) | [`v2kr-macos-arm64.zip`](https://github.com/umlink/v2kr/releases/latest/download/v2kr-macos-arm64.zip) |
| macOS Intel | [`v2kr-macos-amd64.zip`](https://github.com/umlink/v2kr/releases/latest/download/v2kr-macos-amd64.zip) |

Verify the ZIP against the release's `SHA256SUMS`, then extract it. Keep the executable with its sibling `bin/` folder, which contains FFmpeg and ffprobe. Portable bundles do not require Go, Homebrew, another FFmpeg install or a PATH change. On macOS the bundle is not notarized; review any security prompt and keep system security protections enabled.

### Copy this to an AI assistant with terminal access

```text
请在这台电脑上安装 v2kr 的便携版。先识别 Windows x64、Mac Apple 芯片或 Mac Intel。
1. 从 https://github.com/umlink/v2kr/releases 的同一个正式版本下载对应的 v2kr-windows-amd64.zip、v2kr-macos-arm64.zip 或 v2kr-macos-amd64.zip，以及 SHA256SUMS。先校验 ZIP；附件缺失或哈希不匹配就停止。
2. 解压到用户可写目录，保留 v2kr 可执行文件和旁边的 bin 文件夹。Windows 建议 %LOCALAPPDATA%\v2kr，Mac 建议 ~/.local/opt/v2kr。不要克隆源码，不要装 Go、Homebrew 或另装 FFmpeg。
3. 用可执行文件的完整路径执行 v2kr batch --help，并验证包内 ffmpeg 和 ffprobe 可用。已有不同版本时先说明，再替换。不要关闭系统安全保护，不要扫描或压缩我的媒体文件。
4. 告诉我安装位置，以及如何在媒体目录里用完整路径运行 v2kr batch。如果系统阻拦或架构不支持，停下说明。
```

Want just the small program? The [standalone Windows EXE](https://github.com/umlink/v2kr/releases/latest/download/v2kr-windows-amd64.exe) and `go install github.com/umlink/v2kr@latest` remain available. Those installs use your existing FFmpeg and ffprobe on PATH when the bundled pair is absent. Do not mix a single bundled tool with another installation.

The portable build keeps FFmpeg and ffprobe as separate programs. The ZIP includes their license notices, and each release provides an archive containing the exact bundled media sources and build recipe. See [FFmpeg licensing](https://ffmpeg.org/legal.html).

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
