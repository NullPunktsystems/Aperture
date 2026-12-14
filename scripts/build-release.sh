#!/usr/bin/env bash
set -euo pipefail

# Reproducible commercial release builder for Nullpunkt Aperture.
# Never passes -tags internal_research.
# Usage:
#   ./scripts/build-release.sh [OUT_DIR]
#   ./scripts/build-release.sh --target <linux/amd64|windows/amd64|darwin/arm64|darwin/amd64|all-headless> [--version <ver>] [--out-dir <dir>]

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

detect_host_target() {
  local os arch
  os="$(go env GOOS)"
  arch="$(go env GOARCH)"
  echo "${os}/${arch}"
}

detect_default_version() {
  if [[ -n "${VERSION:-}" ]]; then
    echo "$VERSION"
    return
  fi
  if git -C "$REPO_ROOT" describe --tags --exact-match >/dev/null 2>&1; then
    git -C "$REPO_ROOT" describe --tags --exact-match
    return
  fi
  if git -C "$REPO_ROOT" describe --tags --always >/dev/null 2>&1; then
    git -C "$REPO_ROOT" describe --tags --always
    return
  fi
  echo "0.0.0-dev"
}

TARGET="${TARGET:-}"
VERSION="${VERSION:-}"
OUT_DIR="${OUT_DIR:-}"
HEADLESS_ONLY=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --target)
      TARGET="$2"
      shift 2
      ;;
    --version)
      VERSION="$2"
      shift 2
      ;;
    --out-dir)
      OUT_DIR="$2"
      shift 2
      ;;
    --headless-only)
      HEADLESS_ONLY=1
      shift
      ;;
    -h|--help)
      sed -n '3,9p' "$0"
      exit 0
      ;;
    *)
      if [[ -z "$OUT_DIR" ]]; then
        OUT_DIR="$1"
        shift
      else
        echo "ERROR: unknown argument: $1" >&2
        exit 2
      fi
      ;;
  esac
done

OUT_DIR="${OUT_DIR:-dist}"
TARGET="${TARGET:-$(detect_host_target)}"
VERSION="$(detect_default_version)"
# Normalize version for archive filenames (strip leading v if present, sanitize slashes).
ARCHIVE_VER="${VERSION#v}"
ARCHIVE_VER="${ARCHIVE_VER//\//-}"
TS="${NULLPUNKT_BUILD_TIMESTAMP:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"

BASE_LDFLAGS="-s -w -X github.com/NullPunktsystems/Gongjang-core/pkg/license.BuildTimestamp=${TS}"
FORBIDDEN_STRINGS=(
  "discord.com"
  "pdl_"
  "ghp_"
  "MIL-DTL-31000B"
  "5thgen_stealth"
  "/home/"
)

# Strip local developer /home/ rpaths injected by Nix devShell NIX_LDFLAGS so
# release binaries never leak host home paths into ELF DT_RUNPATH.
if [[ -n "${NIX_LDFLAGS:-}" ]]; then
  NIX_LDFLAGS="$(printf '%s' "$NIX_LDFLAGS" | sed -E 's#-rpath[[:space:]]+/home/[^[:space:]]+##g')"
  export NIX_LDFLAGS
fi

mkdir -p "$OUT_DIR"
ABS_OUT_DIR="$(cd "$OUT_DIR" && pwd)"

sha256_file() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file"
  else
    echo "ERROR: neither sha256sum nor shasum found" >&2
    exit 1
  fi
}

check_binary_hygiene() {
  local bin="$1"
  if [[ ! -f "$bin" ]]; then
    echo "HYGIENE FAIL: missing binary $bin" >&2
    exit 1
  fi
  if ! LC_ALL=C grep -aFq -- "$TS" "$bin"; then
    echo "HYGIENE FAIL: BuildTimestamp ($TS) not found in $bin" >&2
    exit 1
  fi
  local needle
  for needle in "${FORBIDDEN_STRINGS[@]}"; do
    if LC_ALL=C grep -aFq -- "$needle" "$bin"; then
      echo "HYGIENE FAIL: forbidden string '$needle' found in $bin" >&2
      exit 1
    fi
  done
  echo "  [hygiene ok] $(basename "$bin")"
}

create_zip_archive() {
  local stage_dir="$1"
  local zip_path="$2"
  rm -f "$zip_path"
  if command -v zip >/dev/null 2>&1; then
    (cd "$stage_dir" && zip -q -r -y "$zip_path" .)
  elif command -v python3 >/dev/null 2>&1; then
    python3 - "$stage_dir" "$zip_path" <<'PY'
import os, sys, zipfile
stage_dir, zip_path = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    for root, dirs, files in os.walk(stage_dir):
        dirs.sort()
        files.sort()
        for f in files:
            full = os.path.join(root, f)
            rel = os.path.relpath(full, stage_dir)
            zf.write(full, rel)
PY
  elif command -v powershell.exe >/dev/null 2>&1; then
    local win_src win_dst
    win_src="$(cygpath -w "$stage_dir" 2>/dev/null || echo "$stage_dir")"
    win_dst="$(cygpath -w "$zip_path" 2>/dev/null || echo "$zip_path")"
    powershell.exe -NoProfile -Command "Compress-Archive -Path '${win_src}\\*' -DestinationPath '${win_dst}' -Force"
  else
    echo "ERROR: no zip tool (zip, python3, or powershell.exe) available" >&2
    exit 1
  fi
}

build_macos_app_bundle() {
  local stage_dir="$1"
  local gui_bin="$2"
  local app_dir="${stage_dir}/Aperture.app"
  local macos_dir="${app_dir}/Contents/MacOS"
  local res_dir="${app_dir}/Contents/Resources"
  mkdir -p "$macos_dir" "$res_dir"

  cp "$gui_bin" "${macos_dir}/aperture"
  chmod +x "${macos_dir}/aperture"

  local icon_key="Aperture.png"
  local src_icon="${REPO_ROOT}/assets/icon/icon.png"
  if [[ -f "$src_icon" ]]; then
    if command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
      local iconset_dir="${stage_dir}/Aperture.iconset"
      mkdir -p "$iconset_dir"
      sips -z 16 16     "$src_icon" --out "${iconset_dir}/icon_16x16.png" >/dev/null 2>&1 || true
      sips -z 32 32     "$src_icon" --out "${iconset_dir}/icon_16x16@2x.png" >/dev/null 2>&1 || true
      sips -z 32 32     "$src_icon" --out "${iconset_dir}/icon_32x32.png" >/dev/null 2>&1 || true
      sips -z 64 64     "$src_icon" --out "${iconset_dir}/icon_32x32@2x.png" >/dev/null 2>&1 || true
      sips -z 128 128   "$src_icon" --out "${iconset_dir}/icon_128x128.png" >/dev/null 2>&1 || true
      sips -z 256 256   "$src_icon" --out "${iconset_dir}/icon_128x128@2x.png" >/dev/null 2>&1 || true
      sips -z 256 256   "$src_icon" --out "${iconset_dir}/icon_256x256.png" >/dev/null 2>&1 || true
      sips -z 512 512   "$src_icon" --out "${iconset_dir}/icon_256x256@2x.png" >/dev/null 2>&1 || true
      sips -z 512 512   "$src_icon" --out "${iconset_dir}/icon_512x512.png" >/dev/null 2>&1 || true
      if iconutil -c icns "$iconset_dir" -o "${res_dir}/Aperture.icns" >/dev/null 2>&1; then
        icon_key="Aperture.icns"
      else
        cp "$src_icon" "${res_dir}/Aperture.png"
      fi
      rm -rf "$iconset_dir"
    else
      cp "$src_icon" "${res_dir}/Aperture.png"
    fi
  fi

  cat > "${app_dir}/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>Aperture</string>
  <key>CFBundleExecutable</key>
  <string>aperture</string>
  <key>CFBundleIconFile</key>
  <string>${icon_key}</string>
  <key>CFBundleIdentifier</key>
  <string>com.nullpunktsystems.aperture</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>Aperture</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${ARCHIVE_VER}</string>
  <key>CFBundleVersion</key>
  <string>${ARCHIVE_VER}</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF
}

build_target() {
  local goos="$1"
  local goarch="$2"
  local mode="$3" # "full" or "headless"
  local ext=""
  if [[ "$goos" == "windows" ]]; then
    ext=".exe"
  fi

  local stage_dir="${ABS_OUT_DIR}/stage-${goos}-${goarch}-${mode}"
  rm -rf "$stage_dir"
  mkdir -p "$stage_dir"

  echo "==> Building Aperture ${VERSION} for ${goos}/${goarch} (${mode}, BuildTimestamp=${TS})"

  local cli_bins=(aperture-cli aperture-mcp aperture-server)
  local bin_name out_bin
  for bin_name in "${cli_bins[@]}"; do
    out_bin="${stage_dir}/${bin_name}${ext}"
    (
      cd "$REPO_ROOT"
      GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
        go build -trimpath -ldflags "$BASE_LDFLAGS" -o "$out_bin" "./cmd/${bin_name}"
    )
    check_binary_hygiene "$out_bin"
  done

  if [[ "$mode" == "full" ]]; then
    local gui_ldflags="$BASE_LDFLAGS"
    local gui_cgo="1"
    local gui_out="${stage_dir}/aperture${ext}"

    if [[ "$goos" == "windows" ]]; then
      gui_ldflags="${BASE_LDFLAGS} -H=windowsgui"
      gui_cgo="${APERTURE_WINDOWS_CGO:-0}"
    elif [[ "$goos" == "darwin" ]]; then
      gui_cgo="1"
      gui_out="${stage_dir}/.aperture-darwin-bin"
    fi

    (
      cd "$REPO_ROOT"
      if [[ "$goos" == "darwin" && "$goarch" == "amd64" && -z "${CC:-}" ]]; then
        GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="$gui_cgo" CC="clang -arch x86_64" \
          go build -trimpath -ldflags "$gui_ldflags" -o "$gui_out" ./cmd/aperture
      else
        GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="$gui_cgo" \
          go build -trimpath -ldflags "$gui_ldflags" -o "$gui_out" ./cmd/aperture
      fi
    )
    check_binary_hygiene "$gui_out"

    if [[ "$goos" == "darwin" ]]; then
      build_macos_app_bundle "$stage_dir" "$gui_out"
      rm -f "$gui_out"
    fi
  fi

  local archive_prefix="aperture"
  if [[ "$mode" == "headless" ]]; then
    archive_prefix="aperture-headless"
  fi

  local archive_name archive_path
  if [[ "$goos" == "linux" ]]; then
    archive_name="${archive_prefix}-${ARCHIVE_VER}-${goos}-${goarch}.tar.gz"
    archive_path="${ABS_OUT_DIR}/${archive_name}"
    rm -f "$archive_path"
    tar -C "$stage_dir" -czf "$archive_path" .
  else
    archive_name="${archive_prefix}-${ARCHIVE_VER}-${goos}-${goarch}.zip"
    archive_path="${ABS_OUT_DIR}/${archive_name}"
    create_zip_archive "$stage_dir" "$archive_path"
  fi

  rm -rf "$stage_dir"
  echo "  [packaged] ${archive_name}"
  BUILT_ARCHIVES+=("$archive_name")
}

BUILT_ARCHIVES=()

if [[ "$TARGET" == "all-headless" ]]; then
  build_target linux amd64 headless
  build_target windows amd64 headless
  build_target darwin arm64 headless
  build_target darwin amd64 headless
else
  case "$TARGET" in
    linux/amd64|windows/amd64|darwin/arm64|darwin/amd64)
      IFS='/' read -r TARGET_OS TARGET_ARCH <<< "$TARGET"
      MODE="full"
      if [[ "$HEADLESS_ONLY" == "1" ]]; then
        MODE="headless"
      fi
      build_target "$TARGET_OS" "$TARGET_ARCH" "$MODE"
      ;;
    *)
      echo "ERROR: unsupported target '$TARGET' (expected linux/amd64, windows/amd64, darwin/arm64, darwin/amd64, or all-headless)" >&2
      exit 2
      ;;
  esac
fi

CHECKSUM_FILE="${ABS_OUT_DIR}/SHA256SUMS.txt"
rm -f "$CHECKSUM_FILE"
(
  cd "$ABS_OUT_DIR"
  for arch in "${BUILT_ARCHIVES[@]}"; do
    sha256_file "$arch" >> "$CHECKSUM_FILE"
  done
)

echo "Wrote checksums to ${CHECKSUM_FILE}:"
cat "$CHECKSUM_FILE"
