#!/usr/bin/env bash
# Build the two FFmpeg executables and the corresponding source package for v2kr.
set -euo pipefail

readonly FFMPEG_VERSION=9.1
readonly FFMPEG_SHA256=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433
readonly WEBP_VERSION=1.6.0
readonly WEBP_SHA256=e4ab7009bf0629fd11982d4c2aa83964cf244cffba7347ecd39019a9e38c4564
readonly ZLIB_VERSION=1.4
readonly ZLIB_SHA256=02dd159783677a749c04adbdd02b55b8a2bcc7e054f51b76b549199a916ad584
readonly X264_REVISION=b35605ace3ddf7c1a5d67a2eb553f034aef41d55
readonly X264_REPOSITORY=https://github.com/mirror/x264.git
readonly X264_UPSTREAM=https://code.videolan.org/videolan/x264

fail() {
  printf 'build-media: %s\n' "$*" >&2
  exit 1
}

need() {
  local tool
  for tool in "$@"; do
    command -v "$tool" >/dev/null 2>&1 || fail "required tool not found: $tool"
  done
}

download() {
  local checksum url destination line
  checksum=$1 url=$2 destination=$3
  curl --fail --location --silent --show-error --retry 3 --output "$destination" "$url"
  if command -v shasum >/dev/null 2>&1; then
    line=$(shasum -a 256 "$destination")
  else
    line=$(sha256sum "$destination")
  fi
  [[ "${line%% *}" == "$checksum" ]] || fail "SHA-256 mismatch for $url"
}

[[ $# == 2 ]] || fail 'usage: build-media.sh windows|macos OUTPUT_DIR'
platform=$1
need curl git make pkg-config tar
if ! command -v shasum >/dev/null 2>&1; then need sha256sum; fi
script_dir=$(cd -- "$(dirname -- "$0")" && pwd -P)
script_path="$script_dir/$(basename -- "$0")"
jobs=${JOBS:-$(getconf _NPROCESSORS_ONLN 2>/dev/null || printf 2)}
[[ "$jobs" =~ ^[1-9][0-9]*$ ]] || fail 'JOBS must be a positive integer'

case "$platform" in
  windows)
    [[ "$(uname -s)" == Linux ]] || fail 'the Windows build needs a Linux MinGW-w64 cross toolchain'
    arch=x86_64
    suffix=.exe
    triplet=x86_64-w64-mingw32
    need nasm "$triplet-gcc-posix" "$triplet-g++-posix" "$triplet-ar" "$triplet-ranlib" "$triplet-nm" "$triplet-objdump" "$triplet-strip"
    export CC="$triplet-gcc-posix" CXX="$triplet-g++-posix"
    export AR="$triplet-ar" RANLIB="$triplet-ranlib" NM="$triplet-nm" STRIP="$triplet-strip"
    ;;
  macos)
    [[ "$(uname -s)" == Darwin ]] || fail 'the macOS build needs a native macOS runner'
    arch=$(uname -m)
    case "$arch" in
      x86_64) need nasm ;;
      arm64) ;;
      *) fail "unsupported macOS architecture: $arch" ;;
    esac
    suffix=
    need clang otool lipo
    export CC=clang CXX=clang++
    export MACOSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-12.0}"
    # Choose the native architecture explicitly, even on a runner with cross tools installed.
    export CFLAGS="-arch $arch" CXXFLAGS="-arch $arch" LDFLAGS="-arch $arch"
    ;;
  *)
    fail 'usage: build-media.sh windows|macos OUTPUT_DIR'
    ;;
esac

mkdir -p -- "$2"
output=$(cd -- "$2" && pwd -P)
source_archive="$output/ffmpeg-corresponding-source.tar.gz"
for target in "$output/bin/ffmpeg$suffix" "$output/bin/ffprobe$suffix" "$output/licenses" "$source_archive"; do
  [[ ! -e "$target" && ! -L "$target" ]] || fail "refusing to overwrite $target"
done

work=$(mktemp -d "${TMPDIR:-/tmp}/v2kr-media.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
prefix="$work/prefix"
src="$work/src"
stage="$work/portable"
src_bundle="$work/ffmpeg-corresponding-source"
mkdir -p -- "$prefix" "$src" "$stage/bin" "$stage/licenses" "$src_bundle"

ffmpeg_url="https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz"
webp_url="https://storage.googleapis.com/downloads.webmproject.org/releases/webp/libwebp-$WEBP_VERSION.tar.gz"
zlib_url="https://zlib.net/zlib-$ZLIB_VERSION.tar.gz"
ffmpeg_tar="$src_bundle/ffmpeg-$FFMPEG_VERSION.tar.xz"
webp_tar="$src_bundle/libwebp-$WEBP_VERSION.tar.gz"
zlib_tar="$src_bundle/zlib-$ZLIB_VERSION.tar.gz"
x264_tar="$src_bundle/x264-$X264_REVISION.tar.gz"
download "$FFMPEG_SHA256" "$ffmpeg_url" "$ffmpeg_tar"
download "$WEBP_SHA256" "$webp_url" "$webp_tar"
download "$ZLIB_SHA256" "$zlib_url" "$zlib_tar"
tar -xf "$zlib_tar" -C "$src"
tar -xf "$ffmpeg_tar" -C "$src"
tar -xf "$webp_tar" -C "$src"
ffmpeg_src="$src/ffmpeg-$FFMPEG_VERSION"
webp_src="$src/libwebp-$WEBP_VERSION"
zlib_src="$src/zlib-$ZLIB_VERSION"
x264_src="$src/x264"
git init --quiet "$x264_src"
git -C "$x264_src" -c fetch.fsckObjects=true fetch --quiet --no-tags --depth=1 "$X264_REPOSITORY" "$X264_REVISION"
git -C "$x264_src" checkout --quiet --detach FETCH_HEAD
[[ "$(git -C "$x264_src" rev-parse HEAD)" == "$X264_REVISION" ]] || fail 'x264 revision mismatch'
git -C "$x264_src" archive --format=tar.gz --prefix="x264-$X264_REVISION/" "$X264_REVISION" > "$x264_tar"

export PKG_CONFIG_PATH=
export PKG_CONFIG_LIBDIR="$prefix/lib/pkgconfig"
x264_flags=(--prefix="$prefix" --libdir="$prefix/lib" --enable-static --disable-cli --disable-opencl)
webp_flags=(--prefix="$prefix" --libdir="$prefix/lib" --enable-static --disable-shared
  --disable-gl --disable-sdl --disable-png --disable-jpeg --disable-tiff --disable-gif)
ffmpeg_flags=(--prefix="$prefix" --libdir="$prefix/lib" --pkg-config=pkg-config --pkg-config-flags=--static
  --disable-autodetect --disable-network --disable-shared --enable-static
  --enable-gpl --enable-libx264 --enable-libwebp --enable-zlib --extra-cflags="-I$prefix/include" --disable-ffplay --disable-doc --disable-debug)
if [[ "$platform" == windows ]]; then
  x264_flags+=(--host="$triplet" --cross-prefix="$triplet-")
  webp_flags+=(--host="$triplet")
  ffmpeg_flags+=(--arch=x86_64 --target-os=mingw32 --enable-cross-compile --cross-prefix="$triplet-"
    --enable-w32threads --disable-pthreads --cc="$CC" --cxx="$CXX" --extra-ldflags="-L$prefix/lib -static")
else
  ffmpeg_flags+=(--extra-ldflags="-L$prefix/lib")
fi

(
  cd -- "$zlib_src"
  if [[ "$platform" == windows ]]; then
    make -f win32/Makefile.gcc -j"$jobs" PREFIX="$triplet-" CC="$CC" AR="$AR" libz.a
    mkdir -p "$prefix/include" "$prefix/lib"
    install -m 644 zlib.h zconf.h "$prefix/include/"
    install -m 644 libz.a "$prefix/lib/"
  else
    ./configure --static --prefix="$prefix"
    make -j"$jobs"
    make install
  fi
)
(
  cd -- "$x264_src"
  ./configure "${x264_flags[@]}"
  make -j"$jobs"
  make install
)
(
  cd -- "$webp_src"
  ./configure "${webp_flags[@]}"
  make -j"$jobs"
  make install
)
(
  cd -- "$ffmpeg_src"
  ./configure "${ffmpeg_flags[@]}"
  make -j"$jobs"
  make install
)

for name in ffmpeg ffprobe; do
  file="$prefix/bin/$name$suffix"
  [[ -x "$file" ]] || fail "missing executable $file"
  if [[ "$platform" == windows ]]; then
    "$triplet-objdump" -f "$file" | grep -F 'pei-x86-64'
    "$triplet-objdump" -p "$file" > "$work/$name.imports.txt"
    if grep -Ei 'DLL Name: (libgcc_s[^ ]*|libstdc\+\+-6|libwinpthread-1|libssp-0)\.dll' "$work/$name.imports.txt"; then
      fail "$name depends on a nonportable MinGW runtime DLL"
    fi
  else
    [[ "$(lipo -archs "$file")" == "$arch" ]] || fail "unexpected architecture for $name"
    otool -L "$file" > "$work/$name.imports.txt"
    if ! awk 'NR>1 && $1 !~ /^\/(usr\/lib|System\/Library)\// {print; bad=1} END {exit bad}' "$work/$name.imports.txt"; then
      fail "$name has a dependency outside the macOS system libraries"
    fi
    "$file" -version
  fi
  install -m 755 "$file" "$stage/bin/$name$suffix"
done
if [[ "$platform" == macos ]]; then
  "$stage/bin/ffmpeg" -hide_banner -encoders > "$work/encoders.txt"
  for encoder in mjpeg png libwebp libx264 aac; do
    awk -v codec="$encoder" '$2==codec {found=1} END {exit !found}' "$work/encoders.txt" ||
      fail "expected encoder not found: $encoder"
  done
fi

install -m 644 "$ffmpeg_src/COPYING.GPLv2" "$stage/licenses/FFmpeg-GPL-2.0.txt"
install -m 644 "$ffmpeg_src/LICENSE.md" "$stage/licenses/FFmpeg-LICENSE.md"
install -m 644 "$x264_src/COPYING" "$stage/licenses/x264-COPYING.txt"
install -m 644 "$webp_src/COPYING" "$stage/licenses/libwebp-COPYING.txt"
install -m 644 "$webp_src/PATENTS" "$stage/licenses/libwebp-PATENTS.txt"
install -m 644 "$zlib_src/LICENSE" "$stage/licenses/zlib-LICENSE.txt"
cp -- "$script_path" "$src_bundle/build-media.sh"
cat > "$src_bundle/SOURCES.txt" <<EOF
Corresponding source for the bundled FFmpeg and ffprobe, built by v2kr.
FFmpeg $FFMPEG_VERSION: $ffmpeg_url
SHA-256: $FFMPEG_SHA256
libwebp $WEBP_VERSION: $webp_url
SHA-256: $WEBP_SHA256
zlib $ZLIB_VERSION: $zlib_url
SHA-256: $ZLIB_SHA256
x264 revision: $X264_REVISION
Upstream: $X264_UPSTREAM
Git mirror used to fetch the verified commit: $X264_REPOSITORY
Build recipe: build-media.sh (windows x64 on Linux, or native macOS arm64/x86_64).
EOF
cp -- "$src_bundle/SOURCES.txt" "$stage/licenses/SOURCES.txt"
{
  printf 'Platform: %s\nArchitecture: %s\n' "$platform" "$arch"
  printf 'zlib: static\n'
  printf 'FFmpeg flags:'; printf ' %s' "${ffmpeg_flags[@]}"; printf '\n'
  printf 'libwebp flags:'; printf ' %s' "${webp_flags[@]}"; printf '\n'
  printf 'x264 flags:'; printf ' %s' "${x264_flags[@]}"; printf '\n'
  "$CC" --version
} > "$stage/licenses/build-info.txt"
tar -czf "$work/ffmpeg-corresponding-source.tar.gz" -C "$work" ffmpeg-corresponding-source

mkdir -p -- "$output/bin"
install -m 755 "$stage/bin/ffmpeg$suffix" "$stage/bin/ffprobe$suffix" "$output/bin/"
mv -- "$stage/licenses" "$output/licenses"
install -m 644 "$work/ffmpeg-corresponding-source.tar.gz" "$source_archive"
printf 'FFmpeg build and corresponding source ready: %s\n' "$output"
