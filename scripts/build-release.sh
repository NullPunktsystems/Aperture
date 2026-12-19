#!/usr/bin/env bash
set -euo pipefail

# Reproducible commercial release builder for Nullpunkt Aperture.
# Never passes -tags internal_research.
# Usage:
#   ./scripts/build-release.sh [OUT_DIR]
#   ./scripts/build-release.sh --target <linux/amd64|windows/amd64|darwin/arm64|darwin/amd64|all-headless> [--version <ver>] [--out-dir <dir>] [--dry-run]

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
DRY_RUN=0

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
    --dry-run)
      DRY_RUN=1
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
ARCHIVE_VER="${VERSION#v}"
ARCHIVE_VER="${ARCHIVE_VER//\//-}"
# Normalize numeric semver for MSI/DEB metadata (e.g. 0.0.0-dev -> 0.0.0).
NUMERIC_VER="$(printf '%s' "$ARCHIVE_VER" | sed -E 's/^([0-9]+\.[0-9]+\.[0-9]+).*/\1/')"
if [[ ! "$NUMERIC_VER" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  NUMERIC_VER="0.1.0"
fi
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
  if [[ "$DRY_RUN" == "1" ]]; then
    echo "  [hygiene dry-run] $(basename "$bin")"
    return
  fi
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

# Emit OS packaging manifests from the single source of truth in
# cmd/aperture/dnd_platform_backend.go (PackagingManifestForTarget).
emit_packaging_manifest() {
  local goos="$1"
  local goarch="$2"
  local out_dir="$3"
  mkdir -p "$out_dir"
  (
    cd "$REPO_ROOT"
    APERTURE_PACKAGING_OS="$goos" \
    APERTURE_PACKAGING_ARCH="$goarch" \
    APERTURE_PACKAGING_VERSION="$ARCHIVE_VER" \
    APERTURE_PACKAGING_OUT_DIR="$out_dir" \
      go test -count=1 -run '^TestEmitPackagingManifestCLI$' ./cmd/aperture >/dev/null
  )
  echo "  [manifest ok] single-source PackagingManifestForTarget (${goos}/${goarch})"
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

sign_macos_artifact() {
  local target_path="$1"
  if [[ -n "${APPLE_CODESIGN_IDENTITY:-}" ]] && command -v codesign >/dev/null 2>&1; then
    codesign --force --deep --options runtime --timestamp \
      --sign "$APPLE_CODESIGN_IDENTITY" "$target_path"
    echo "  [signed macOS] $(basename "$target_path")"
  else
    echo "  [sign skip] APPLE_CODESIGN_IDENTITY unset or codesign unavailable (unsigned dry-run)"
  fi
}

notarize_macos_dmg() {
  local dmg_path="$1"
  if ! command -v xcrun >/dev/null 2>&1; then
    echo "  [notary skip] xcrun unavailable"
    return
  fi
  if [[ -n "${APPLE_NOTARY_PROFILE:-}" ]]; then
    xcrun notarytool submit "$dmg_path" --keychain-profile "$APPLE_NOTARY_PROFILE" --wait
    xcrun stapler staple "$dmg_path"
    echo "  [notarized macOS] $(basename "$dmg_path")"
  elif [[ -n "${APPLE_NOTARY_KEY_ID:-}" && -n "${APPLE_NOTARY_ISSUER_ID:-}" && -n "${APPLE_NOTARY_KEY_PATH:-}" ]]; then
    xcrun notarytool submit "$dmg_path" \
      --key "$APPLE_NOTARY_KEY_PATH" \
      --key-id "$APPLE_NOTARY_KEY_ID" \
      --issuer "$APPLE_NOTARY_ISSUER_ID" \
      --wait
    xcrun stapler staple "$dmg_path"
    echo "  [notarized macOS] $(basename "$dmg_path")"
  else
    echo "  [notary skip] Apple notarization credentials unset (unsigned dry-run)"
  fi
}

build_macos_app_and_dmg() {
  local stage_dir="$1"
  local gui_bin="$2"
  local goarch="$3"
  local manifest_dir="$4"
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

  cp "${manifest_dir}/Info.plist" "${app_dir}/Contents/Info.plist"
  if [[ "$icon_key" != "Aperture.icns" ]]; then
    sed "s|<string>Aperture.icns</string>|<string>${icon_key}</string>|g" \
      "${manifest_dir}/Info.plist" > "${app_dir}/Contents/Info.plist"
  fi

  sign_macos_artifact "$app_dir"

  if [[ "$DRY_RUN" == "0" ]] && command -v hdiutil >/dev/null 2>&1; then
    local dmg_name="aperture-${ARCHIVE_VER}-darwin-${goarch}.dmg"
    local dmg_path="${ABS_OUT_DIR}/${dmg_name}"
    local dmg_src="${stage_dir}/.dmg-root"
    rm -rf "$dmg_src" "$dmg_path"
    mkdir -p "$dmg_src"
    cp -R "$app_dir" "${dmg_src}/Aperture.app"
    ln -s /Applications "${dmg_src}/Applications"
    hdiutil create -volname "Aperture ${ARCHIVE_VER}" -srcfolder "$dmg_src" -ov -format UDZO "$dmg_path" >/dev/null
    rm -rf "$dmg_src"
    sign_macos_artifact "$dmg_path"
    notarize_macos_dmg "$dmg_path"
    echo "  [packaged] ${dmg_name}"
    BUILT_ARCHIVES+=("$dmg_name")
  else
    echo "  [dmg skip] hdiutil unavailable or dry-run (staged Aperture.app with single-source Info.plist)"
  fi
}

sign_windows_artifact() {
  local target_path="$1"
  local ts_url="${WINDOWS_SIGN_TIMESTAMP_URL:-http://timestamp.digicert.com}"
  if [[ -z "${WINDOWS_SIGN_CERT_PATH:-}" ]]; then
    echo "  [sign skip] WINDOWS_SIGN_CERT_PATH unset (unsigned dry-run)"
    return
  fi
  if command -v signtool.exe >/dev/null 2>&1; then
    signtool.exe sign /fd SHA256 /f "$WINDOWS_SIGN_CERT_PATH" /p "${WINDOWS_SIGN_CERT_PASSWORD:-}" /tr "$ts_url" /td SHA256 "$target_path"
    echo "  [signed Windows] $(basename "$target_path")"
  elif command -v osslsigncode >/dev/null 2>&1; then
    local signed_tmp="${target_path}.signed"
    osslsigncode sign -pkcs12 "$WINDOWS_SIGN_CERT_PATH" -pass "${WINDOWS_SIGN_CERT_PASSWORD:-}" -h sha256 -t "$ts_url" -in "$target_path" -out "$signed_tmp"
    mv "$signed_tmp" "$target_path"
    echo "  [signed Windows] $(basename "$target_path")"
  else
    echo "  [sign skip] neither signtool.exe nor osslsigncode available"
  fi
}

build_windows_msi() {
  local stage_dir="$1"
  local goarch="$2"
  local manifest_dir="$3"
  cp "${manifest_dir}/AppxManifest.xml" "${stage_dir}/AppxManifest.xml"

  local wxs_path="${stage_dir}/Aperture.wxs"
  cat > "$wxs_path" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<Wix xmlns="http://wixtoolset.org/schemas/v4/wxs">
  <Package Name="Aperture" Manufacturer="Nullpunkt Systems" Version="${NUMERIC_VER}" UpgradeCode="8D9F4A5C-3E67-4B8F-9A41-2C6E7F8A1024">
    <MajorUpgrade DowngradeErrorMessage="A newer version of Aperture is already installed." />
    <MediaTemplate EmbedCab="yes" />
    <StandardDirectory Id="ProgramFiles64Folder">
      <Directory Id="INSTALLFOLDER" Name="Nullpunkt Systems\\Aperture">
        <Component Id="ApertureExecutables" Guid="9C2F1E34-6A7B-4D8E-B501-7F3E2D1C4A90">
          <File Source="${stage_dir}/aperture.exe" KeyPath="yes" />
          <File Source="${stage_dir}/aperture-cli.exe" />
          <File Source="${stage_dir}/aperture-mcp.exe" />
          <File Source="${stage_dir}/aperture-server.exe" />
          <ProgId Id="NullpunktSystems.ApertureProject" Description="Aperture Aerospace Project">
            <Extension Id="aperture" ContentType="application/vnd.nullpunkt.aperture">
              <Verb Id="open" Command="Open" TargetFile="aperture.exe" Argument="&quot;%1&quot;" />
            </Extension>
          </ProgId>
        </Component>
      </Directory>
    </StandardDirectory>
    <Feature Id="MainFeature" Title="Aperture" Level="1">
      <ComponentRef Id="ApertureExecutables" />
    </Feature>
  </Package>
</Wix>
EOF

  if [[ "$DRY_RUN" == "0" ]] && command -v wix >/dev/null 2>&1; then
    local msi_name="aperture-${ARCHIVE_VER}-windows-${goarch}.msi"
    local msi_path="${ABS_OUT_DIR}/${msi_name}"
    rm -f "$msi_path"
    wix build -arch x64 -o "$msi_path" "$wxs_path"
    sign_windows_artifact "$msi_path"
    echo "  [packaged] ${msi_name}"
    BUILT_ARCHIVES+=("$msi_name")
  else
    echo "  [msi skip] WiX toolset unavailable or dry-run (staged AppxManifest.xml + Aperture.wxs)"
  fi
}

build_linux_installers() {
  local stage_dir="$1"
  local goarch="$2"
  local manifest_dir="$3"
  local desktop_file="${manifest_dir}/systems.nullpunkt.aperture.desktop"
  local mime_file="${manifest_dir}/systems.nullpunkt.aperture.xml"
  local src_icon="${REPO_ROOT}/assets/icon/icon.png"

  cp "$desktop_file" "${stage_dir}/systems.nullpunkt.aperture.desktop"
  cp "$mime_file" "${stage_dir}/systems.nullpunkt.aperture.xml"

  # Runtime library check for Linux GUI binary (libxkbcommon-x11-0).
  if [[ "$DRY_RUN" == "0" && -f "${stage_dir}/aperture" ]] && command -v readelf >/dev/null 2>&1; then
    if readelf -d "${stage_dir}/aperture" 2>/dev/null | grep -Fq "libxkbcommon-x11.so"; then
      echo "  [linux runtime ok] libxkbcommon-x11.so linked and declared in .deb Depends"
    else
      echo "  [linux runtime info] libxkbcommon-x11-0 declared in .deb Depends for X11/Wayland portability"
    fi
  fi

  # 1. Debian .deb package declaring libxkbcommon-x11-0 runtime dependency.
  local deb_arch="$goarch"
  local deb_root="${stage_dir}/.deb-root"
  rm -rf "$deb_root"
  mkdir -p \
    "${deb_root}/DEBIAN" \
    "${deb_root}/usr/bin" \
    "${deb_root}/usr/share/applications" \
    "${deb_root}/usr/share/mime/packages" \
    "${deb_root}/usr/share/icons/hicolor/256x256/apps"
  cp "${stage_dir}/aperture" "${stage_dir}/aperture-cli" "${stage_dir}/aperture-mcp" "${stage_dir}/aperture-server" "${deb_root}/usr/bin/"
  cp "$desktop_file" "${deb_root}/usr/share/applications/systems.nullpunkt.aperture.desktop"
  cp "$mime_file" "${deb_root}/usr/share/mime/packages/systems.nullpunkt.aperture.xml"
  if [[ -f "$src_icon" ]]; then
    cp "$src_icon" "${deb_root}/usr/share/icons/hicolor/256x256/apps/systems.nullpunkt.aperture.png"
  fi
  cat > "${deb_root}/DEBIAN/control" <<EOF
Package: aperture
Version: ${NUMERIC_VER}
Section: science
Priority: optional
Architecture: ${deb_arch}
Maintainer: Nullpunkt Systems <nullpunkt@xenoo.dev>
Depends: libc6 (>= 2.35), libxkbcommon-x11-0, libxkbcommon0, libwayland-client0, libvulkan1 | libgl1
Description: Nullpunkt Aperture industrial aerospace CAD and flight engineering IDE
 Parametric aerospace CAD, multi-fidelity aerodynamics, 6-DOF flight simulation,
 and ASME Y14.5 / ISO 128 engineering blueprints.
EOF
  if [[ "$DRY_RUN" == "0" ]] && command -v dpkg-deb >/dev/null 2>&1; then
    local deb_name="aperture_${ARCHIVE_VER}_${deb_arch}.deb"
    local deb_path="${ABS_OUT_DIR}/${deb_name}"
    rm -f "$deb_path"
    dpkg-deb --build --root-owner-group "$deb_root" "$deb_path" >/dev/null
    echo "  [packaged] ${deb_name}"
    BUILT_ARCHIVES+=("$deb_name")
  else
    echo "  [deb skip] dpkg-deb unavailable or dry-run (staged DEBIAN/control with libxkbcommon-x11-0)"
  fi
  rm -rf "$deb_root"

  # 2. Linux AppImage (AppDir + AppRun).
  local appdir="${stage_dir}/.Aperture.AppDir"
  rm -rf "$appdir"
  mkdir -p "${appdir}/usr/bin" "${appdir}/usr/share/mime/packages"
  cp "${stage_dir}/aperture" "${stage_dir}/aperture-cli" "${stage_dir}/aperture-mcp" "${stage_dir}/aperture-server" "${appdir}/usr/bin/"
  cp "$desktop_file" "${appdir}/systems.nullpunkt.aperture.desktop"
  cp "$mime_file" "${appdir}/usr/share/mime/packages/systems.nullpunkt.aperture.xml"
  if [[ -f "$src_icon" ]]; then
    cp "$src_icon" "${appdir}/systems.nullpunkt.aperture.png"
    cp "$src_icon" "${appdir}/.DirIcon"
  fi
  cat > "${appdir}/AppRun" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
HERE="$(dirname "$(readlink -f "$0")")"
exec "${HERE}/usr/bin/aperture" "$@"
EOF
  chmod +x "${appdir}/AppRun"
  if [[ "$DRY_RUN" == "0" ]] && command -v appimagetool >/dev/null 2>&1; then
    local appimage_name="Aperture-${ARCHIVE_VER}-${goarch}.AppImage"
    local appimage_path="${ABS_OUT_DIR}/${appimage_name}"
    rm -f "$appimage_path"
    ARCH="$goarch" appimagetool "$appdir" "$appimage_path" >/dev/null
    echo "  [packaged] ${appimage_name}"
    BUILT_ARCHIVES+=("$appimage_name")
  else
    echo "  [appimage skip] appimagetool unavailable or dry-run (staged Aperture.AppDir)"
  fi
  rm -rf "$appdir"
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
  local manifest_dir="${stage_dir}/.manifest"
  rm -rf "$stage_dir"
  mkdir -p "$stage_dir"

  echo "==> Building Aperture ${VERSION} for ${goos}/${goarch} (${mode}, dry_run=${DRY_RUN}, BuildTimestamp=${TS})"

  emit_packaging_manifest "$goos" "$goarch" "$manifest_dir"

  local cli_bins=(aperture-cli aperture-mcp aperture-server)
  local bin_name out_bin
  for bin_name in "${cli_bins[@]}"; do
    out_bin="${stage_dir}/${bin_name}${ext}"
    if [[ "$DRY_RUN" == "1" ]]; then
      printf '#!/usr/bin/env sh\n' > "$out_bin"
      chmod +x "$out_bin"
    else
      (
        cd "$REPO_ROOT"
        GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
          go build -trimpath -ldflags "$BASE_LDFLAGS" -o "$out_bin" "./cmd/${bin_name}"
      )
    fi
    check_binary_hygiene "$out_bin"
    if [[ "$goos" == "windows" && "$DRY_RUN" == "0" ]]; then
      sign_windows_artifact "$out_bin"
    fi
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

    if [[ "$DRY_RUN" == "1" ]]; then
      printf '#!/usr/bin/env sh\n' > "$gui_out"
      chmod +x "$gui_out"
    else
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
    fi
    check_binary_hygiene "$gui_out"

    if [[ "$goos" == "darwin" ]]; then
      build_macos_app_and_dmg "$stage_dir" "$gui_out" "$goarch" "$manifest_dir"
      rm -f "$gui_out"
    elif [[ "$goos" == "windows" ]]; then
      if [[ "$DRY_RUN" == "0" ]]; then
        sign_windows_artifact "$gui_out"
      fi
      build_windows_msi "$stage_dir" "$goarch" "$manifest_dir"
    elif [[ "$goos" == "linux" ]]; then
      build_linux_installers "$stage_dir" "$goarch" "$manifest_dir"
    fi
  fi

  rm -rf "$manifest_dir"
  if [[ "$DRY_RUN" == "1" ]]; then
    rm -rf "$stage_dir"
    echo "  [dry-run ok] ${goos}/${goarch} (${mode})"
    return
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

if [[ "$DRY_RUN" == "1" ]]; then
  echo "Dry-run completed cleanly for target=${TARGET}."
  exit 0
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
