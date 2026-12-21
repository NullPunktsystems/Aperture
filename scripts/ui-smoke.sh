#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${APERTURE_UI_SMOKE_DIR:-${ROOT_DIR}/.tmp/ui-smoke}"

EXPECTED_PNGS=(
  "01_startup.png"
  "02_empty_scene.png"
  "03_add_fuselage.png"
  "04_add_wing.png"
  "05_save_reload.png"
)

mkdir -p "${OUT_DIR}"
for f in "${EXPECTED_PNGS[@]}"; do
  rm -f "${OUT_DIR}/${f}"
done

start_ns="$(date +%s%N)"

cd "${ROOT_DIR}"
export APERTURE_FORCE_SWRAST=1
export APERTURE_UI_SMOKE_DIR="${OUT_DIR}"

if [[ -n "${IN_NIX_SHELL:-}" ]] && command -v go >/dev/null 2>&1; then
  go test -v -count=1 -run '^TestSmokePlaytestFiveFlows$' ./internal/ui/stkui
else
  nix develop --command go test -v -count=1 -run '^TestSmokePlaytestFiveFlows$' ./internal/ui/stkui
fi

missing=0
for f in "${EXPECTED_PNGS[@]}"; do
  p="${OUT_DIR}/${f}"
  if [[ ! -s "${p}" ]]; then
    echo "ERROR: missing or empty smoke screenshot: ${p}" >&2
    missing=1
  fi
done

if [[ "${missing}" -ne 0 ]]; then
  exit 1
fi

end_ns="$(date +%s%N)"
elapsed_ms=$(( (end_ns - start_ns) / 1000000 ))

echo "UI smoke PASS (${elapsed_ms} ms) — 5 PNGs written to ${OUT_DIR}:"
ls -lh "${OUT_DIR}"/0*.png
