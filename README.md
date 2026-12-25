<div align="center">

# v2kr

**Batch-compress images and videos locally.**

Keep the smaller copies. Leave your originals untouched.

[![Release](https://img.shields.io/github/v/release/umlink/v2kr)](https://github.com/umlink/v2kr/releases/latest)
[![Build and release](https://github.com/umlink/v2kr/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/umlink/v2kr/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Download](https://github.com/umlink/v2kr/releases) · [Quick start](#quick-start) · [Local web interface](#local-web-interface-本地网页版) · [CLI reference](#cli-reference) · [Supported formats](#supported-formats) · [Install with an AI assistant](#install-with-an-ai-assistant)

</div>

## Quick start

Point v2kr at a folder, or run it from the folder you want to compress.

```sh
v2kr batch
v2kr batch --quality 65 --out ./compressed ./media
```

These examples assume the executable is on PATH. You can also invoke it by its full path: use `& "C:\path\to\v2kr.exe" batch` in PowerShell or `"/path/to/v2kr" batch` on macOS.

## Local web interface (本地网页版)

Prefer a window over a terminal? The release ZIPs include a double-click launcher for a local web page that does everything `batch` does — selecting files and folders, picking an output directory, setting a quality slider, and showing per-file results.

```sh
v2kr serve
```

You can also double-click `v2kr-web.bat` (Windows) or `v2kr-web.command` (macOS) in the extracted ZIP folder. The command above and the launchers are equivalent.

**How it works**

- 启动后自动打开默认浏览器。服务只绑定本机 `127.0.0.1`，端口由系统自动分配（占用端口时自动换一个）；启动窗口会显示实际地址（例如 `http://127.0.0.1:51820/?token=…`）并提供复制与重新打开入口。若浏览器未自动打开，把该地址复制到浏览器即可。
- 页面完全离线运行，媒体文件全程留在本机，不上传网络。每次访问需要启动窗口给出的会话令牌；来自其他网站或局域网的请求会被拒绝。
- 素材通过系统选择器添加（文件或文件夹，可跨目录分次追加；文件夹仅扫描当前层，不含子目录），逐项勾选后开始压缩。输出目录默认为单一来源目录下的 `v2kr` 子目录；跨目录素材需手动选择一个统一输出目录，且不能与任何来源目录相同。
- 压缩过程中可以关闭浏览器或刷新页面，任务照常进行；重新打开同一地址即可查看进度或最近一批结果。空闲时服务不会自动退出，直到你手动退出；退出后磁盘上的输出文件全部保留。
- 退出方式：点击页面右上角「退出本地服务」，或直接关闭启动窗口。压缩进行中退出会先要求确认，确认后中止任务并清理未完成的文件（已完成的结果保留）。
- 压缩规则与 CLI 完全一致：只保留更小且校验通过的副本，不覆盖原件与已有输出；单文件失败不影响后续文件。

**常见问题**

- **浏览器没有自动打开**：复制启动窗口中的地址到浏览器手动访问；必要时点击页面上的「重新打开」。
- **提示缺少 FFmpeg/ffprobe**：说明可执行文件旁边缺少 `bin/` 目录，请使用完整发行包重新解压，或安装 FFmpeg。
- **无法开始压缩**：检查输出目录的选择（跨目录素材必须先选统一输出目录）、输出目录不能是来源目录本身、且必须可写。
- **macOS 拦截 `v2kr-web.command`**：发行包未经公证。若 macOS 弹出安全提示，请在提示中确认允许，或先在终端执行 `xattr -d com.apple.quarantine v2kr-web.command` 后再双击；保持系统安全防护开启。
- **页面打不开或令牌失效**：从启动窗口给出的最新地址进入；直接输入 `http://127.0.0.1:<其他端口>` 会因 Host 或令牌校验被拒绝。

The `serve` command takes no options; the port and token are always generated at startup. The CLI (`batch`) is unchanged.

## CLI reference

```text
v2kr batch [--out OUTPUT_DIR] [--quality 1-100 | -q 1-100] [--preset {fast|medium|slow|veryslow}] [INPUT_DIR]
v2kr batch --help
```

| Argument | Default | What it does |
| --- | --- | --- |
| `INPUT_DIR` | Current working directory | Scans one directory, not its subdirectories. Omit the argument or pass exactly one directory. Quote paths containing spaces. |
| `--out OUTPUT_DIR` | `./v2kr/` | Writes smaller copies to this directory and creates it if needed. Relative paths are resolved from the current working directory, not from `INPUT_DIR`. The destination must be different from the input directory. |
| `--quality N`, `-q N`, `--q N` | `80` | Accepts integers from `1` to `100`. Lower values favor smaller files; higher values favor detail for JPEG, WebP, and H.264 video. It is not a compression percentage, target size, or lossless switch. PNG is unaffected. |
| `--preset {fast\|medium\|slow\|veryslow}` | `medium` | H.264 video encoding preset. Slower presets produce smaller video files but take longer to encode; images ignore this flag. An unknown value is rejected with exit code `2`. |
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

# Spend more time encoding videos for smaller files
v2kr batch --preset slow
```

## Installation

### Portable downloads

**Download one ZIP, extract it, and run v2kr.** The `v0.3.0` bundles include FFmpeg and ffprobe.

| Platform | Download |
| --- | --- |
| Windows x64 | [Windows ZIP](https://github.com/umlink/v2kr/releases/download/v0.3.0/v2kr-windows-amd64.zip) |
| macOS Apple Silicon | [Apple Silicon ZIP](https://github.com/umlink/v2kr/releases/download/v0.3.0/v2kr-macos-arm64.zip) |
| macOS Intel | [Intel ZIP](https://github.com/umlink/v2kr/releases/download/v0.3.0/v2kr-macos-amd64.zip) |

Extract the ZIP into a directory you own. Keep the executable and its sibling `bin/` directory together. Run the executable with `batch --help` to confirm it starts. No Go, Homebrew, separate FFmpeg installation, or PATH changes are required.

[SHA256SUMS](https://github.com/umlink/v2kr/releases/download/v0.3.0/SHA256SUMS) is available for manual verification; it is not needed to run v2kr. The AI installation instructions below fetch and check it automatically.

The macOS portable binaries are not notarized. If macOS blocks execution, review the warning and keep system security protections enabled.

### Standalone installation

[Download the standalone Windows EXE](https://github.com/umlink/v2kr/releases/latest/download/v2kr-windows-amd64.exe), or install the command with Go 1.23 or later:

```sh
go install github.com/umlink/v2kr@latest
```

A standalone install needs both FFmpeg and ffprobe on PATH. The FFmpeg build must provide the encoders for the formats you use, including `libwebp` for WebP and `libx264` plus AAC for video. On macOS, [Homebrew's ffmpeg-full](https://formulae.brew.sh/formula/ffmpeg-full) includes those video and WebP encoders. A portable install uses both bundled tools as a pair; it does not mix a bundled tool with a PATH installation.

### Install with an AI assistant

Copy the entire block into an AI assistant with terminal access. It downloads the ZIP and verifies it before installing; no manual checksum download is needed.

```text
Install the v2kr v0.3.0 portable release on this computer. Do not query the GitHub API, look up a newer release, or use a standalone EXE.

1. Detect the operating system and CPU architecture, then download exactly one matching ZIP:
   Windows x64: https://github.com/umlink/v2kr/releases/download/v0.3.0/v2kr-windows-amd64.zip
   macOS Apple Silicon (arm64): https://github.com/umlink/v2kr/releases/download/v0.3.0/v2kr-macos-arm64.zip
   macOS Intel (x64): https://github.com/umlink/v2kr/releases/download/v0.3.0/v2kr-macos-amd64.zip
   If none matches, stop and explain.

2. Download the ZIP and this checksum list into a new temporary folder:
   https://github.com/umlink/v2kr/releases/download/v0.3.0/SHA256SUMS
   Compute the ZIP's SHA-256 (Get-FileHash on Windows or shasum -a 256 on macOS). Compare it with the single SHA256SUMS entry for that exact ZIP filename. If a download fails, the entry is missing or duplicated, or the hashes differ, stop before extracting or running anything.

3. Extract into a user-owned location such as %LOCALAPPDATA%\v2kr or ~/.local/opt/v2kr. Keep the executable, its sibling bin directory, and the packaged notices together. Ask before replacing an existing installation. Do not install Go, Homebrew, or additional media tools, and do not change PATH.

4. Verify the bundled ffmpeg and ffprobe with -version and run v2kr by its full path with batch --help. Do not change system security settings or process any of my media. Remove only the temporary files created for this installation after verification, then report the installation path and the exact command I can use.
```

## Supported formats

| Input | Output |
| --- | --- |
| JPEG (`.jpg`, `.jpeg`), static PNG, static WebP | Same format and exact filename, including extension case. PNG is lossless; supported PNG and WebP transparency is retained. |
| Ordinary SDR MP4, MOV, MKV | H.264 MP4 (`yuv420p`), with AAC audio if the source has audio (96 kbps for mono sources, 128 kbps otherwise). The stem is unchanged; the extension is `.mp4`. |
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

Building the local web interface requires Node.js; the committed `internal/web/dist/` bundle keeps `go build` and `go test` working without it:

```sh
cd web && npm ci && npm run build   # writes internal/web/dist
```

| Path | Responsibility |
| --- | --- |
| `main.go` | Module-root entry point for `go install` |
| `internal/cli/` | Flags, terminal output, and exit codes |
| `internal/media/` | Media probes, encoders, batching, and output protection |
| `internal/web/` | Local web service, embedded UI bundle, and session guard |
| `web/` | Front-end source for the local web interface (React + Vite) |
| `launchers/` | Double-click launchers packaged into the release ZIPs |
| `.github/workflows/` | Build, test, and release recipes |

## License

The v2kr code is available under the [MIT License](LICENSE).

FFmpeg, ffprobe, and the libraries included in their builds retain their own licenses. Portable releases include third-party notices and a separate archive with the corresponding media sources and build recipe. See [FFmpeg licensing](https://ffmpeg.org/legal.html).
