#!/usr/bin/env bash
set -euo pipefail

# Automated cold-start VM verification for Nullpunkt Aperture commercial binaries.
# Builds fresh stripped commercial `./cmd/aperture` and `./cmd/aperture-cli`
# binaries (plus compiled evalgate CAD matrix verifier), patches NixOS ELF
# interpreters with patchelf when built on NixOS, boots an ephemeral qcow2
# snapshot of a clean non-dev Linux VM, runs cold-start and Free-Eval checks
# over SSH, tears down the ephemeral overlay, and prints a PASS/FAIL report.
#
# Usage:
#   ./scripts/vm/vm-test.sh [OPTIONS]
#
# Options:
#   --distro <ubuntu|fedora>   Target provisioned VM distro (default: ubuntu)
#   --vm-name <name>           Provisioned VM name (default: aperture-<distro>)
#   --memory <MB>              Guest RAM in MiB (default: 4096)
#   --cpus <N>                 Guest vCPUs (default: 4)
#   --ssh-port <PORT>          Host loopback SSH forward port (default: 2223)
#   --timeout <SEC>            Boot/SSH wait timeout in seconds (default: 180)
#   --skip-build               Reuse prebuilt binaries from --bin-dir
#   --bin-dir <DIR>            Directory containing prebuilt aperture & aperture-cli
#   --auto-create              Automatically run vm-create.sh if golden VM is missing
#   --keep-overlay             Preserve ephemeral overlay directory on exit (debug)
#   --check-deps               Verify host dependencies and exit
#   --dry-run                  Print planned build & test steps without executing
#   -h, --help                 Show this help message
#
# Environment variables:
#   NP_VM_CACHE_DIR            Cache directory shared with vm-create.sh
#                              (default: ${HOME}/.cache/nullpunkt-vms)
#   NP_VM_COLD_START_MAX_SEC   Cold-start latency budget in seconds (default: 60)
#   NULLPUNKT_BUILD_TIMESTAMP  Optional RFC3339 build timestamp override

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
SCRIPT_NAME="$(basename "${BASH_SOURCE[0]}")"

CACHE_DIR="${NP_VM_CACHE_DIR:-${HOME}/.cache/nullpunkt-vms}"
COLD_START_MAX_SEC="${NP_VM_COLD_START_MAX_SEC:-60}"

DISTRO="ubuntu"
VM_NAME=""
MEMORY_MB="4096"
CPUS="4"
SSH_PORT="2223"
BOOT_TIMEOUT="180"
SKIP_BUILD=0
BIN_DIR=""
AUTO_CREATE=0
KEEP_OVERLAY=0
CHECK_DEPS_ONLY=0
DRY_RUN=0

QEMU_PID=""
WORK_DIR=""

usage() {
  sed -n '4,33p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

log() {
  printf '[%s] %s\n' "$SCRIPT_NAME" "$*"
}

warn() {
  printf '[%s] WARN: %s\n' "$SCRIPT_NAME" "$*" >&2
}

die() {
  printf '[%s] ERROR: %s\n' "$SCRIPT_NAME" "$*" >&2
  exit 1
}

# shellcheck disable=SC2329
cleanup() {
  if [[ -n "$QEMU_PID" ]] && kill -0 "$QEMU_PID" 2>/dev/null; then
    kill "$QEMU_PID" 2>/dev/null || true
    local attempts=5
    while (( attempts > 0 )); do
      kill -0 "$QEMU_PID" 2>/dev/null || break
      sleep 1
      attempts=$((attempts - 1))
    done
    if kill -0 "$QEMU_PID" 2>/dev/null; then
      kill -9 "$QEMU_PID" 2>/dev/null || true
    fi
    wait "$QEMU_PID" 2>/dev/null || true
  fi
  if [[ -n "$WORK_DIR" && -d "$WORK_DIR" ]]; then
    if [[ "$KEEP_OVERLAY" == "1" ]]; then
      log "Preserving ephemeral work dir (--keep-overlay): ${WORK_DIR}"
    else
      rm -rf "$WORK_DIR"
    fi
  fi
}
trap cleanup EXIT INT TERM

while [[ $# -gt 0 ]]; do
  case "$1" in
    --distro)
      [[ $# -ge 2 ]] || die "--distro requires a value (ubuntu|fedora)"
      DISTRO="$2"
      shift 2
      ;;
    --vm-name)
      [[ $# -ge 2 ]] || die "--vm-name requires a value"
      VM_NAME="$2"
      shift 2
      ;;
    --memory)
      [[ $# -ge 2 ]] || die "--memory requires a value in MiB"
      MEMORY_MB="$2"
      shift 2
      ;;
    --cpus)
      [[ $# -ge 2 ]] || die "--cpus requires a value"
      CPUS="$2"
      shift 2
      ;;
    --ssh-port)
      [[ $# -ge 2 ]] || die "--ssh-port requires a port number"
      SSH_PORT="$2"
      shift 2
      ;;
    --timeout)
      [[ $# -ge 2 ]] || die "--timeout requires a value in seconds"
      BOOT_TIMEOUT="$2"
      shift 2
      ;;
    --skip-build)
      SKIP_BUILD=1
      shift
      ;;
    --bin-dir)
      [[ $# -ge 2 ]] || die "--bin-dir requires a directory path"
      BIN_DIR="$2"
      shift 2
      ;;
    --auto-create)
      AUTO_CREATE=1
      shift
      ;;
    --keep-overlay)
      KEEP_OVERLAY=1
      shift
      ;;
    --check-deps)
      CHECK_DEPS_ONLY=1
      shift
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "unknown argument: $1 (run with --help for usage)"
      ;;
  esac
done

case "$DISTRO" in
  ubuntu|fedora) ;;
  *) die "unsupported --distro '$DISTRO' (expected: ubuntu or fedora)" ;;
esac

if [[ -z "$VM_NAME" ]]; then
  VM_NAME="aperture-${DISTRO}"
fi

if [[ ! "$MEMORY_MB" =~ ^[0-9]+$ || ! "$CPUS" =~ ^[0-9]+$ || ! "$SSH_PORT" =~ ^[0-9]+$ || ! "$BOOT_TIMEOUT" =~ ^[0-9]+$ ]]; then
  die "--memory, --cpus, --ssh-port, and --timeout must be positive integers"
fi

is_nixos_host() {
  [[ -f /etc/NIXOS ]] || [[ -d /nix/store ]]
}

check_host_deps() {
  local missing=()
  local cmd
  for cmd in qemu-system-x86_64 qemu-img ssh scp; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
      missing+=("$cmd")
    fi
  done

  if [[ "$SKIP_BUILD" == "0" ]]; then
    if ! command -v go >/dev/null 2>&1 && ! command -v nix >/dev/null 2>&1; then
      missing+=("go-or-nix")
    fi
  fi

  if is_nixos_host; then
    if ! command -v patchelf >/dev/null 2>&1 && ! command -v nix >/dev/null 2>&1; then
      missing+=("patchelf")
    fi
  fi

  if [[ ${#missing[@]} -gt 0 ]]; then
    printf '[%s] ERROR: missing required host tools: %s\n' "$SCRIPT_NAME" "${missing[*]}" >&2
    cat >&2 <<'EOF'
Install them before running cold-start VM tests:
  NixOS:  nix shell nixpkgs#qemu nixpkgs#patchelf nixpkgs#openssh
  Ubuntu: sudo apt-get install -y qemu-system-x86 qemu-utils patchelf openssh-client
  Fedora: sudo dnf install -y qemu-system-x86 qemu-img patchelf openssh-clients
EOF
    return 1
  fi

  if [[ ! -r /dev/kvm || ! -w /dev/kvm ]]; then
    warn "/dev/kvm is not accessible; QEMU will fall back to slower TCG software emulation."
  fi
  return 0
}

if [[ "$CHECK_DEPS_ONLY" == "1" ]]; then
  check_host_deps
  log "All required host dependencies are available."
  exit 0
fi

GOLDEN_DISK="${CACHE_DIR}/vms/${VM_NAME}/disk.qcow2"
SSH_KEY_PATH="${CACHE_DIR}/id_ed25519"
TS="${NULLPUNKT_BUILD_TIMESTAMP:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
BASE_LDFLAGS="-s -w -X github.com/NullPunktsystems/Gongjang-core/pkg/license.BuildTimestamp=${TS}"

if [[ "$DRY_RUN" == "1" ]]; then
  log "DRY-RUN plan:"
  log "  Repo root:       ${REPO_ROOT}"
  log "  Golden VM disk:  ${GOLDEN_DISK}"
  log "  SSH key:         ${SSH_KEY_PATH} (port ${SSH_PORT})"
  log "  BuildTimestamp:  ${TS}"
  log "  Build ldflags:   ${BASE_LDFLAGS}"
  log "  NixOS host:      $(is_nixos_host && echo yes || echo no) (auto patchelf)"
  log "  Cold-start max:  ${COLD_START_MAX_SEC}s"
  log "  Checks:          clean-env, ldd (0 not found), aperture-cli info/validate, headless aperture GUI + IPC ping, Free-Eval b747 lock, Ref1C172 watertight STEP AP242"
  exit 0
fi

check_host_deps

if [[ ! -f "$GOLDEN_DISK" || ! -f "$SSH_KEY_PATH" ]]; then
  if [[ "$AUTO_CREATE" == "1" ]]; then
    log "Golden VM '${VM_NAME}' missing; invoking vm-create.sh..."
    "${SCRIPT_DIR}/vm-create.sh" --distro "$DISTRO" --name "$VM_NAME" --memory "$MEMORY_MB" --cpus "$CPUS"
  else
    die "Provisioned VM '${VM_NAME}' not found at ${GOLDEN_DISK}. Run './scripts/vm/vm-create.sh --distro ${DISTRO} --name ${VM_NAME}' first (or pass --auto-create)."
  fi
fi

WORK_DIR="$(mktemp -d)"
STAGE_DIR="${WORK_DIR}/bin"
OVERLAY_DISK="${WORK_DIR}/ephemeral.qcow2"
SERIAL_LOG="${WORK_DIR}/serial.log"
mkdir -p "$STAGE_DIR"

run_in_devshell() {
  if command -v go >/dev/null 2>&1; then
    "$@"
  elif command -v nix >/dev/null 2>&1 && [[ -f "${REPO_ROOT}/flake.nix" ]]; then
    nix develop "$REPO_ROOT" --command "$@"
  else
    die "go not found and nix flake devShell unavailable"
  fi
}

patch_elf_for_portable_linux() {
  local bin="$1"
  local interp=""

  if command -v patchelf >/dev/null 2>&1; then
    interp="$(patchelf --print-interpreter "$bin" 2>/dev/null || true)"
  elif command -v readelf >/dev/null 2>&1; then
    interp="$(readelf -l "$bin" 2>/dev/null | awk '/Requesting program interpreter/{gsub(/[\[\]]/,"",$NF); print $NF}' || true)"
  fi

  if [[ -z "$interp" ]]; then
    log "  [static ELF] $(basename "$bin") (no dynamic interpreter)"
    return 0
  fi

  if [[ "$interp" == /nix/store/* ]] || is_nixos_host; then
    log "  [patchelf] rewriting interpreter & stripping rpath on $(basename "$bin")"
    if command -v patchelf >/dev/null 2>&1; then
      patchelf --set-interpreter /lib64/ld-linux-x86-64.so.2 --remove-rpath "$bin"
    else
      nix shell nixpkgs#patchelf -c patchelf --set-interpreter /lib64/ld-linux-x86-64.so.2 --remove-rpath "$bin"
    fi
  fi
}

build_commercial_binaries() {
  log "Building fresh stripped commercial binaries (BuildTimestamp=${TS})..."
  if [[ -n "${NIX_LDFLAGS:-}" ]]; then
    NIX_LDFLAGS="$(printf '%s' "$NIX_LDFLAGS" | sed -E 's#-rpath[[:space:]]+/home/[^[:space:]]+##g')"
    export NIX_LDFLAGS
  fi

  (
    cd "$REPO_ROOT"
    run_in_devshell env CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go build -trimpath -ldflags "$BASE_LDFLAGS" -o "${STAGE_DIR}/aperture-cli" ./cmd/aperture-cli
    run_in_devshell env CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
      go build -trimpath -ldflags "$BASE_LDFLAGS" -o "${STAGE_DIR}/aperture" ./cmd/aperture
    run_in_devshell env CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
      go test -c -trimpath -ldflags "$BASE_LDFLAGS" -o "${STAGE_DIR}/evalgate-verify" ./pkg/evalgate
  )

  patch_elf_for_portable_linux "${STAGE_DIR}/aperture-cli"
  patch_elf_for_portable_linux "${STAGE_DIR}/aperture"
  patch_elf_for_portable_linux "${STAGE_DIR}/evalgate-verify"
}

if [[ "$SKIP_BUILD" == "1" ]]; then
  [[ -n "$BIN_DIR" && -d "$BIN_DIR" ]] || die "--skip-build requires --bin-dir <dir>"
  [[ -x "${BIN_DIR}/aperture" && -x "${BIN_DIR}/aperture-cli" ]] || die "--bin-dir must contain executable 'aperture' and 'aperture-cli'"
  cp "${BIN_DIR}/aperture" "${BIN_DIR}/aperture-cli" "${STAGE_DIR}/"
  if [[ -x "${BIN_DIR}/evalgate-verify" ]]; then
    cp "${BIN_DIR}/evalgate-verify" "${STAGE_DIR}/"
  fi
  patch_elf_for_portable_linux "${STAGE_DIR}/aperture-cli"
  patch_elf_for_portable_linux "${STAGE_DIR}/aperture"
else
  build_commercial_binaries
fi

log "Creating ephemeral qcow2 snapshot overlay backed by ${GOLDEN_DISK}..."
qemu-img create -f qcow2 -F qcow2 -b "$GOLDEN_DISK" "$OVERLAY_DISK" >/dev/null

qemu_accel_args() {
  if [[ -r /dev/kvm && -w /dev/kvm ]]; then
    printf '%s\n' -enable-kvm -cpu host
  else
    printf '%s\n' -accel tcg -cpu max
  fi
}

ssh_guest() {
  ssh -i "$SSH_KEY_PATH" \
    -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null \
    -o BatchMode=yes \
    -o ConnectTimeout=5 \
    -o LogLevel=ERROR \
    -p "$SSH_PORT" \
    "tester@127.0.0.1" "$@"
}

scp_to_guest() {
  scp -i "$SSH_KEY_PATH" \
    -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null \
    -o BatchMode=yes \
    -o LogLevel=ERROR \
    -P "$SSH_PORT" \
    "$@"
}

log "Booting ephemeral headless VM (${CPUS} vCPUs, ${MEMORY_MB} MiB RAM)..."
ACCEL=()
mapfile -t ACCEL < <(qemu_accel_args)

BOOT_START=$SECONDS
qemu-system-x86_64 \
  "${ACCEL[@]}" \
  -name "${VM_NAME}-ephemeral-test" \
  -m "$MEMORY_MB" \
  -smp "$CPUS" \
  -drive "file=${OVERLAY_DISK},format=qcow2,if=virtio" \
  -netdev "user,id=net0,hostfwd=tcp:127.0.0.1:${SSH_PORT}-:22" \
  -device virtio-net-pci,netdev=net0 \
  -display none \
  -serial "file:${SERIAL_LOG}" &
QEMU_PID=$!

DEADLINE=$((SECONDS + BOOT_TIMEOUT))
while ! ssh_guest true 2>/dev/null; do
  if ! kill -0 "$QEMU_PID" 2>/dev/null; then
    die "Ephemeral VM exited unexpectedly during boot (see ${SERIAL_LOG})"
  fi
  if [[ $SECONDS -ge $DEADLINE ]]; then
    die "Timed out waiting for ephemeral VM SSH after ${BOOT_TIMEOUT}s (see ${SERIAL_LOG})"
  fi
  sleep 2
done
BOOT_ELAPSED=$((SECONDS - BOOT_START))
log "VM booted and SSH ready in ${BOOT_ELAPSED}s."

log "Copying test binaries into guest /tmp/aperture-test..."
ssh_guest "rm -rf /tmp/aperture-test /tmp/aperture-xdg && mkdir -p /tmp/aperture-test /tmp/aperture-xdg"
scp_to_guest "${STAGE_DIR}/"* "tester@127.0.0.1:/tmp/aperture-test/" >/dev/null
ssh_guest "chmod +x /tmp/aperture-test/*"

RESULTS=()
FAILURES=0

record_result() {
  local name="$1" status="$2" detail="$3"
  RESULTS+=("$(printf '%-36s | %-4s | %s' "$name" "$status" "$detail")")
  if [[ "$status" != "PASS" ]]; then
    FAILURES=$((FAILURES + 1))
  fi
}

# 1. Clean non-dev environment verification
T0=$SECONDS
if ssh_guest "if command -v go >/dev/null 2>&1 || command -v nix >/dev/null 2>&1; then exit 1; fi"; then
  record_result "clean_non_dev_guest" "PASS" "$((SECONDS - T0))s (zero go/nix on PATH)"
else
  record_result "clean_non_dev_guest" "FAIL" "unexpected go or nix toolchain found in guest"
fi

# 2. Shared library resolution (ldd: 0 not found, 0 /nix/store)
T0=$SECONDS
LDD_OUT="$(ssh_guest bash -s <<'REMOTE_LDD' 2>&1
set -e
for bin in /tmp/aperture-test/aperture /tmp/aperture-test/aperture-cli; do
  out="$(ldd "$bin" 2>&1 || true)"
  echo "=== $bin ==="
  echo "$out"
  if echo "$out" | grep -q "not found"; then
    echo "MISSING_SHARED_LIB"
    exit 1
  fi
  if echo "$out" | grep -q "/nix/store"; then
    echo "NIX_STORE_LEAK"
    exit 1
  fi
done
REMOTE_LDD
)" && LDD_RC=0 || LDD_RC=$?
if [[ "$LDD_RC" -eq 0 ]]; then
  record_result "ldd_zero_missing_libs" "PASS" "$((SECONDS - T0))s (0 not found, 0 /nix/store)"
else
  record_result "ldd_zero_missing_libs" "FAIL" "ldd check failed"
  printf '%s\n' "$LDD_OUT" >&2
fi

# 3. Cold-start aperture-cli info & validate
T0=$SECONDS
CLI_RC=0
ssh_guest bash -s <<'REMOTE_CLI' >/dev/null 2>&1 || CLI_RC=$?
set -euo pipefail
export XDG_CONFIG_HOME=/tmp/aperture-xdg
unset NULLPUNKT_LICENSE || true
info_out="$(/tmp/aperture-test/aperture-cli info --ref c172)"
echo "$info_out" | grep -q "main_wing"
val_out="$(/tmp/aperture-test/aperture-cli validate --ref c172)"
echo "$val_out" | grep -q "{"
REMOTE_CLI
CLI_ELAPSED=$((SECONDS - T0))
if [[ "$CLI_RC" -eq 0 && "$CLI_ELAPSED" -lt "$COLD_START_MAX_SEC" ]]; then
  record_result "cli_cold_start_info_validate" "PASS" "${CLI_ELAPSED}s (< ${COLD_START_MAX_SEC}s)"
else
  record_result "cli_cold_start_info_validate" "FAIL" "${CLI_ELAPSED}s (rc=${CLI_RC})"
fi

# 4. Cold-start headless GUI launch + IPC ping under software Vulkan / virtual display
T0=$SECONDS
GUI_OUT="$(ssh_guest bash -s <<'REMOTE_GUI' 2>&1
set -euo pipefail
export XDG_CONFIG_HOME=/tmp/aperture-xdg
export XDG_RUNTIME_DIR="/tmp/aperture-rt-$$"
mkdir -p "$XDG_RUNTIME_DIR"
chmod 700 "$XDG_RUNTIME_DIR"
unset NULLPUNKT_LICENSE || true

# Select Mesa software Vulkan (lavapipe) if present so headless VMs render cleanly
for icd in /usr/share/vulkan/icd.d/lvp_icd.x86_64.json /usr/share/vulkan/icd.d/lvp_icd.json; do
  if [ -f "$icd" ]; then
    export VK_ICD_FILENAMES="$icd"
    break
  fi
done
export LIBGL_ALWAYS_SOFTWARE=1

SOCK="${XDG_RUNTIME_DIR}/aperture-vm-ipc.sock"
LOG="${XDG_RUNTIME_DIR}/aperture-gui.log"

APP_PID=""
WESTON_PID=""
cleanup_gui() {
  [ -n "$APP_PID" ] && kill "$APP_PID" 2>/dev/null || true
  [ -n "$WESTON_PID" ] && kill "$WESTON_PID" 2>/dev/null || true
}
trap cleanup_gui EXIT

if command -v xvfb-run >/dev/null 2>&1; then
  xvfb-run -a -s "-screen 0 1280x800x24" /tmp/aperture-test/aperture -ref c172 -ipc-socket "$SOCK" >"$LOG" 2>&1 &
  APP_PID=$!
elif command -v weston >/dev/null 2>&1; then
  weston --backend=headless --socket=wayland-aperture >/dev/null 2>&1 &
  WESTON_PID=$!
  sleep 1
  WAYLAND_DISPLAY=wayland-aperture /tmp/aperture-test/aperture -ref c172 -ipc-socket "$SOCK" >"$LOG" 2>&1 &
  APP_PID=$!
else
  echo "NO_VIRTUAL_DISPLAY"
  exit 1
fi

# Wait up to 30s for IPC socket and verify ide.ping JSON-RPC response
python3 - "$SOCK" "$APP_PID" <<PY
import json, os, socket, sys, time
sock_path = sys.argv[1]
app_pid = int(sys.argv[2])
deadline = time.time() + 30.0
while time.time() < deadline:
    if not os.path.exists(f"/proc/{app_pid}"):
        print("APP_EXITED_EARLY", file=sys.stderr)
        sys.exit(1)
    if os.path.exists(sock_path):
        try:
            s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
            s.settimeout(3.0)
            s.connect(sock_path)
            s.sendall(b"{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ide.ping\"}\n")
            data = s.recv(4096).decode("utf-8", errors="replace")
            s.close()
            resp = json.loads(data.splitlines()[0])
            if "result" in resp:
                print("IPC_PING_OK")
                sys.exit(0)
        except Exception:
            pass
    time.sleep(0.5)
print("IPC_PING_TIMEOUT", file=sys.stderr)
sys.exit(1)
PY

if grep -Eqi "error while loading shared libraries|cannot open shared object|segmentation fault|panic:" "$LOG"; then
  cat "$LOG" >&2
  exit 1
fi
REMOTE_GUI
)" && GUI_RC=0 || GUI_RC=$?
GUI_ELAPSED=$((SECONDS - T0))
if [[ "$GUI_RC" -eq 0 && "$GUI_ELAPSED" -lt "$COLD_START_MAX_SEC" ]]; then
  record_result "gui_headless_cold_start_ipc" "PASS" "${GUI_ELAPSED}s (< ${COLD_START_MAX_SEC}s, zero .so crashes)"
else
  record_result "gui_headless_cold_start_ipc" "FAIL" "${GUI_ELAPSED}s (rc=${GUI_RC})"
  printf '%s\n' "$GUI_OUT" >&2
fi

# 5. Free-Eval export lock on user models (CLI export on b747_100 must fail locked)
T0=$SECONDS
LOCK_RC=0
ssh_guest bash -s <<'REMOTE_LOCK' >/dev/null 2>&1 || LOCK_RC=$?
set -euo pipefail
export XDG_CONFIG_HOME=/tmp/aperture-xdg
unset NULLPUNKT_LICENSE || true
rm -f /tmp/aperture-test/b747.step
if err="$(/tmp/aperture-test/aperture-cli export --ref b747_100 --format step_ap242 --out /tmp/aperture-test/b747.step 2>&1)"; then
  echo "UNEXPECTED_EXPORT_SUCCESS"
  exit 1
fi
echo "$err" | grep -q -- "--license"
echo "$err" | grep -q "NULLPUNKT_LICENSE"
test ! -f /tmp/aperture-test/b747.step
REMOTE_LOCK
if [[ "$LOCK_RC" -eq 0 ]]; then
  record_result "free_eval_user_export_lock" "PASS" "$((SECONDS - T0))s (b747_100 locked, 0 output)"
else
  record_result "free_eval_user_export_lock" "FAIL" "expected Free-Eval lock on b747_100"
fi

# 6. Free watertight STEP AP242 export on Ref1C172 & modified/user model lock
T0=$SECONDS
STEP_RC=0
if ssh_guest "test -x /tmp/aperture-test/evalgate-verify"; then
  STEP_OUT="$(ssh_guest '
    set -euo pipefail
    export XDG_CONFIG_HOME=/tmp/aperture-xdg
    unset NULLPUNKT_LICENSE || true
    /tmp/aperture-test/evalgate-verify -test.v -test.run "^TestCommercialMatrix_CADAndBlueprints$"
  ' 2>&1)" || STEP_RC=$?
  if [[ "$STEP_RC" -eq 0 ]]; then
    record_result "ref1c172_free_step_ap242" "PASS" "$((SECONDS - T0))s (Ref1C172 STEP ok; modified/b747 locked)"
  else
    record_result "ref1c172_free_step_ap242" "FAIL" "evalgate-verify failed (rc=${STEP_RC})"
    printf '%s\n' "$STEP_OUT" >&2
  fi
else
  record_result "ref1c172_free_step_ap242" "FAIL" "evalgate-verify binary missing in --bin-dir"
fi

# 7. Total cold-start latency budget check
TOTAL_COLD=$((CLI_ELAPSED + GUI_ELAPSED))
if [[ "$TOTAL_COLD" -lt "$COLD_START_MAX_SEC" ]]; then
  record_result "cold_start_budget" "PASS" "${TOTAL_COLD}s total (< ${COLD_START_MAX_SEC}s budget)"
else
  record_result "cold_start_budget" "FAIL" "${TOTAL_COLD}s total (>= ${COLD_START_MAX_SEC}s budget)"
fi

log "Powering off ephemeral VM..."
ssh_guest "sudo poweroff" >/dev/null 2>&1 || true

printf '\n========================================================================\n'
printf 'Nullpunkt Aperture Cold-Start VM Verification Report (%s / %s)\n' "$DISTRO" "$VM_NAME"
printf '========================================================================\n'
printf '%-36s | %-4s | %s\n' "Check" "Stat" "Timing / Details"
printf '%s\n' "-------------------------------------+------+---------------------------"
for line in "${RESULTS[@]}"; do
  printf '%s\n' "$line"
done
printf '========================================================================\n'
if [[ "$FAILURES" -eq 0 ]]; then
  printf 'OVERALL: PASS (boot=%ds, cli=%ds, gui=%ds, failures=0)\n' "$BOOT_ELAPSED" "$CLI_ELAPSED" "$GUI_ELAPSED"
  exit 0
else
  printf 'OVERALL: FAIL (boot=%ds, cli=%ds, gui=%ds, failures=%d)\n' "$BOOT_ELAPSED" "$CLI_ELAPSED" "$GUI_ELAPSED" "$FAILURES"
  exit 1
fi
