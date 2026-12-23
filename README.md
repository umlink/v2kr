<div align="center">

# v2kr

**Batch-compress images and videos locally.**

Keep the smaller copies. Leave your originals untouched.

[![Release](https://img.shields.io/github/v/release/umlink/v2kr)](https://github.com/umlink/v2kr/releases/latest)
[![Build and release](https://github.com/umlink/v2kr/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/umlink/v2kr/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Download](https://github.com/umlink/v2kr/releases) · [Quick start](#quick-start) · [CLI reference](#cli-reference) · [Supported formats](#supported-formats) · [Install with an AI assistant](#install-with-an-ai-assistant)

</div>

## Quick start

Point v2kr at a folder, or run it from the folder you want to compress.

```sh
v2kr batch
v2kr batch --quality 65 --out ./compressed ./media
```

These examples assume the executable is on PATH. You can also invoke it by its full path: use `& "C:\path\to\v2kr.exe" batch` in PowerShell or `"/path/to/v2kr" batch` on macOS.

## CLI reference

```text
v2kr batch [--out OUTPUT_DIR] [--quality 1-100 | -q 1-100] [INPUT_DIR]
v2kr batch --help
```

| Argument | Default | What it does |
| --- | --- | --- |
| `INPUT_DIR` | Current working directory | Scans one directory, not its subdirectories. Omit the argument or pass exactly one directory. Quote paths containing spaces. |
| `--out OUTPUT_DIR` | `./v2kr/` | Writes smaller copies to this directory and creates it if needed. Relative paths are resolved from the current working directory, not from `INPUT_DIR`. The destination must be different from the input directory. |
| `--quality N`, `-q N`, `--q N` | `80` | Accepts integers from `1` to `100`. Lower values favor smaller files; higher values favor detail for JPEG, WebP, and H.264 video. It is not a compression percentage, target size, or lossless switch. PNG is unaffected. |
| `-h`, `--help` | — | Shows usage without scanning media or requiring FFmpeg. |

**Put flags before `INPUT_DIR`.** If a file named `v2kr` already occupies the default output path, pick another path with `--out`.

```sh
# Compress the current directory; write results to ./v2kr/
v2kr batch

# Compress another directory; still write to ./v2kr/ in the current directory
v2kr batch "./trip photos"

# Favor smaller files and choose both directories
v2kr batch -q 60 --out "./compressed" "./trip photos"

# Retain more detail; skip any result that is not smaller than the original
v2kr batch --quality 90
```

## Installation

### Portable downloads

Check the [release assets](https://github.com/umlink/v2kr/releases) for your platform. The standalone Windows EXE was published separately; if a release does not list the portable ZIP for your platform, use the standalone installation below.

| Platform | Portable archive |
| --- | --- |
| Windows x64 | `v2kr-windows-amd64.zip` |
| macOS Apple Silicon | `v2kr-macos-arm64.zip` |
| macOS Intel | `v2kr-macos-amd64.zip` |

1. Download the matching ZIP and `SHA256SUMS` from the same release. Verify the ZIP before extracting it.
2. Extract the ZIP to a directory you own. Keep the executable next to its `bin/` directory: that is where it finds the bundled FFmpeg and ffprobe.
3. Run the executable with `batch --help` to check the installation. The portable package does not require Go, Homebrew, a separate FFmpeg installation, or a PATH change.

The macOS portable binaries are not notarized. If macOS blocks execution, review the warning and keep system security protections enabled.

### Standalone installation

[Download the standalone Windows EXE](https://github.com/umlink/v2kr/releases/latest/download/v2kr-windows-amd64.exe), or install the command with Go 1.23 or later:

```sh
go install github.com/umlink/v2kr@latest
```

A standalone install needs both FFmpeg and ffprobe on PATH. The FFmpeg build must provide the encoders for the formats you use, including `libwebp` for WebP and `libx264` plus AAC for video. On macOS, [Homebrew's ffmpeg-full](https://formulae.brew.sh/formula/ffmpeg-full) includes those video and WebP encoders. A portable install uses both bundled tools as a pair; it does not mix a bundled tool with a PATH installation.

### Install with an AI assistant

Copy this block into an AI assistant that can run commands on your computer:

```text
Install the v2kr portable release on this computer without cloning the repository.
1. Detect the platform: Windows x64, macOS Apple Silicon, or macOS Intel. Get the matching v2kr portable ZIP and SHA256SUMS from the same official release at https://github.com/umlink/v2kr/releases. Stop if the artifact is missing, the architecture is unsupported, or the checksum does not match.
2. Extract it into a user-owned location such as %LOCALAPPDATA%\v2kr on Windows or ~/.local/opt/v2kr on macOS. Keep the executable beside its bin directory. Do not install Go, Homebrew, or a separate copy of FFmpeg. Do not replace a different installed version without asking.
3. Verify the bundled ffmpeg and ffprobe with -version, and run the full path to v2kr with batch --help. Do not bypass operating system security protections. Do not scan, compress, alter, or upload any media.
4. Report the installation path and the exact command I can run from a media directory. If anything fails, explain what is blocking installation.
```

## Supported formats

| Input | Output |
| --- | --- |
| JPEG (`.jpg`, `.jpeg`), static PNG, static WebP | Same format and exact filename, including extension case. PNG is lossless; supported PNG and WebP transparency is retained. |
| Ordinary SDR MP4, MOV, MKV | H.264 MP4 (`yuv420p`), with AAC if the source has audio. The stem is unchanged; the extension is `.mp4`. |
| Animated images, HEIC, HDR or high-bit-depth video, extra audio or video tracks, subtitles | Skipped rather than silently flattened, tone-mapped, or stripped. |

## File safety and batch results

- Originals and existing outputs are never overwritten. A candidate is kept only if it is smaller than the source and passes the media checks.
- If several inputs map to the same output, the first successful write wins. Later files are skipped without renaming.
- A single file failure does not stop the batch. Ctrl+C stops the current operation without removing earlier completed files.
- Exit codes: `0` completed without file errors (skips are normal); `1` failure; `2` invalid arguments or missing tools; `130` interrupted.
- Source metadata such as EXIF, color profiles, and timecodes is not guaranteed to survive re-encoding. FFmpeg applies rotation it recognizes; odd video dimensions may be padded by one pixel.

Media is processed on the local computer. No account or upload is required.

## Development

```sh
go build .
go test ./...
go vet ./...
```

The integration tests generate local media fixtures and require FFmpeg and ffprobe for the relevant cases. No sample media is checked into the repository.

| Path | Responsibility |
| --- | --- |
| `main.go` | Module-root entry point for `go install` |
| `internal/cli/` | Flags, terminal output, and exit codes |
| `internal/media/` | Media probes, encoders, batching, and output protection |
| `.github/workflows/` | Build, test, and release recipes |

## License

The v2kr code is available under the [MIT License](LICENSE).

FFmpeg, ffprobe, and the libraries included in their builds retain their own licenses. Portable releases include third-party notices and a separate archive with the corresponding media sources and build recipe. See [FFmpeg licensing](https://ffmpeg.org/legal.html).
