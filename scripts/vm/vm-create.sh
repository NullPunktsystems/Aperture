#!/usr/bin/env bash
set -euo pipefail

# Automated clean Linux VM creator and interactive launcher for Nullpunkt Aperture.
# Downloads and caches official Ubuntu 24.04 Noble or Fedora 41+ cloud images,
# creates a copy-on-write qcow2 overlay per VM, and provisions a clean non-dev
# user (`tester`) via cloud-init (zero Go, Nix, or compiler toolchains).
#
# Usage:
#   ./scripts/vm/vm-create.sh [OPTIONS]
#
# Options:
#   --distro <ubuntu|fedora>   Target guest distro (default: ubuntu)
#   --name <vm-name>           VM instance name (default: aperture-<distro>)
#   --memory <MB>              Guest RAM in MiB (default: 4096)
#   --cpus <N>                 Guest vCPUs (default: 4)
#   --disk-size <SIZE>         Overlay virtual disk size (default: 20G)
#   --ssh-port <PORT>          Host loopback SSH forward port (default: 2222)
#   --interactive              Boot graphical desktop VM with VirtIO-GPU & shared folder
#   --share-dir <DIR>          Host folder mounted at /mnt/aperture-share in --interactive mode
#   --display <gtk|spice|sdl>  Display backend for --interactive mode (default: gtk)
#   --force                    Recreate existing VM overlay from cached base image
#   --check-deps               Verify host dependencies and exit
#   --dry-run                  Print planned actions without downloading or booting QEMU
#   -h, --help                 Show this help message
#
# Environment variables:
#   NP_VM_CACHE_DIR            Cache directory for base images & VM overlays
#                              (default: ${HOME}/.cache/nullpunkt-vms)
#   NP_VM_UBUNTU_IMAGE_URL     Override Ubuntu 24.04 cloud image URL
#   NP_VM_FEDORA_IMAGE_URL     Override Fedora 41+ cloud image URL
#   NP_VM_PROVISION_TIMEOUT    Seconds to wait for cloud-init provisioning (default: 600)

SCRIPT_NAME="$(basename "${BASH_SOURCE[0]}")"
CACHE_DIR="${NP_VM_CACHE_DIR:-${HOME}/.cache/nullpunkt-vms}"
UBUNTU_IMAGE_URL="${NP_VM_UBUNTU_IMAGE_URL:-https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img}"
FEDORA_IMAGE_URL="${NP_VM_FEDORA_IMAGE_URL:-https://download.fedoraproject.org/pub/fedora/linux/releases/41/Cloud/x86_64/images/Fedora-Cloud-Base-Generic-41-1.4.x86_64.qcow2}"
PROVISION_TIMEOUT="${NP_VM_PROVISION_TIMEOUT:-600}"

DISTRO="ubuntu"
VM_NAME=""
MEMORY_MB="4096"
CPUS="4"
DISK_SIZE="20G"
SSH_PORT="2222"
INTERACTIVE=0
SHARE_DIR=""
DISPLAY_BACKEND="gtk"
FORCE=0
CHECK_DEPS_ONLY=0
DRY_RUN=0

QEMU_PID=""
TMP_DIR=""

usage() {
  sed -n '4,32p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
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

cleanup() {
  if [[ -n "$QEMU_PID" ]] && kill -0 "$QEMU_PID" 2>/dev/null; then
    kill "$QEMU_PID" 2>/dev/null || true
    wait "$QEMU_PID" 2>/dev/null || true
  fi
  if [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]]; then
    rm -rf "$TMP_DIR"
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
    --name)
      [[ $# -ge 2 ]] || die "--name requires a value"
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
    --disk-size)
      [[ $# -ge 2 ]] || die "--disk-size requires a value (e.g. 20G)"
      DISK_SIZE="$2"
      shift 2
      ;;
    --ssh-port)
      [[ $# -ge 2 ]] || die "--ssh-port requires a port number"
      SSH_PORT="$2"
      shift 2
      ;;
    --interactive)
      INTERACTIVE=1
      shift
      ;;
    --share-dir)
      [[ $# -ge 2 ]] || die "--share-dir requires a directory path"
      SHARE_DIR="$2"
      shift 2
      ;;
    --display)
      [[ $# -ge 2 ]] || die "--display requires a value (gtk|spice|sdl)"
      DISPLAY_BACKEND="$2"
      shift 2
      ;;
    --force)
      FORCE=1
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

case "$DISPLAY_BACKEND" in
  gtk|spice|sdl) ;;
  *) die "unsupported --display '$DISPLAY_BACKEND' (expected: gtk, spice, or sdl)" ;;
esac

if [[ -z "$VM_NAME" ]]; then
  VM_NAME="aperture-${DISTRO}"
fi

if [[ ! "$MEMORY_MB" =~ ^[0-9]+$ || ! "$CPUS" =~ ^[0-9]+$ || ! "$SSH_PORT" =~ ^[0-9]+$ ]]; then
  die "--memory, --cpus, and --ssh-port must be positive integers"
fi

check_host_deps() {
  local missing=()
  local cmd
  for cmd in qemu-system-x86_64 qemu-img ssh ssh-keygen; do
    if ! command -v "$cmd" >/dev/null 2>&1; then
      missing+=("$cmd")
    fi
  done

  if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
    missing+=("curl-or-wget")
  fi

  if ! command -v cloud-localds >/dev/null 2>&1 &&
     ! command -v xorriso >/dev/null 2>&1 &&
     ! command -v genisoimage >/dev/null 2>&1 &&
     ! command -v mkisofs >/dev/null 2>&1; then
    missing+=("cloud-localds|xorriso|genisoimage")
  fi

  if [[ ${#missing[@]} -gt 0 ]]; then
    printf '[%s] ERROR: missing required host tools: %s\n' "$SCRIPT_NAME" "${missing[*]}" >&2
    cat >&2 <<'EOF'
Install them before running VM automation:
  NixOS:  nix shell nixpkgs#qemu nixpkgs#cloud-utils nixpkgs#cdrtools nixpkgs#openssh nixpkgs#curl
  Ubuntu: sudo apt-get install -y qemu-system-x86 qemu-utils cloud-image-utils openssh-client curl
  Fedora: sudo dnf install -y qemu-system-x86 qemu-img cloud-utils-growpart xorriso openssh-clients curl
EOF
    return 1
  fi

  if [[ ! -r /dev/kvm || ! -w /dev/kvm ]]; then
    warn "/dev/kvm is not accessible; QEMU will fall back to slower TCG software emulation."
    warn "Ensure KVM is enabled in BIOS and your user is in the 'kvm' group."
  fi
  return 0
}

if [[ "$CHECK_DEPS_ONLY" == "1" ]]; then
  check_host_deps
  log "All required host dependencies are available."
  exit 0
fi

if [[ "$DISTRO" == "ubuntu" ]]; then
  BASE_IMG_NAME="ubuntu-24.04-noble-cloudimg-amd64.qcow2"
  BASE_IMG_URL="$UBUNTU_IMAGE_URL"
else
  BASE_IMG_NAME="fedora-41-cloud-base-x86_64.qcow2"
  BASE_IMG_URL="$FEDORA_IMAGE_URL"
fi

IMAGES_DIR="${CACHE_DIR}/images"
VMS_DIR="${CACHE_DIR}/vms/${VM_NAME}"
BASE_IMG_PATH="${IMAGES_DIR}/${BASE_IMG_NAME}"
VM_DISK_PATH="${VMS_DIR}/disk.qcow2"
SEED_ISO_PATH="${VMS_DIR}/seed.iso"
PROVISION_STAMP="${VMS_DIR}/.provisioned"
SSH_KEY_PATH="${CACHE_DIR}/id_ed25519"
SSH_PUB_PATH="${SSH_KEY_PATH}.pub"

if [[ "$DRY_RUN" == "1" ]]; then
  log "DRY-RUN plan:"
  log "  Distro:         ${DISTRO}"
  log "  VM name:        ${VM_NAME}"
  log "  Cache dir:      ${CACHE_DIR}"
  log "  Base image:     ${BASE_IMG_PATH} (source: ${BASE_IMG_URL})"
  log "  VM overlay:     ${VM_DISK_PATH} (size: ${DISK_SIZE}, backing: ${BASE_IMG_PATH})"
  log "  Seed ISO:       ${SEED_ISO_PATH}"
  log "  SSH key:        ${SSH_KEY_PATH} (port ${SSH_PORT}, user tester)"
  log "  Resources:      ${CPUS} vCPUs, ${MEMORY_MB} MiB RAM"
  if [[ "$INTERACTIVE" == "1" ]]; then
    log "  Mode:           interactive graphical desktop (display=${DISPLAY_BACKEND}, share=${SHARE_DIR:-none})"
  else
    log "  Mode:           headless cloud-init provisioning"
  fi
  exit 0
fi

check_host_deps

mkdir -p "$IMAGES_DIR" "$VMS_DIR"

if [[ ! -f "$SSH_KEY_PATH" ]]; then
  log "Generating dedicated VM SSH keypair at ${SSH_KEY_PATH}"
  ssh-keygen -t ed25519 -N "" -C "nullpunkt-vm-tester" -f "$SSH_KEY_PATH" >/dev/null
  chmod 600 "$SSH_KEY_PATH"
fi
SSH_PUB_KEY="$(cat "$SSH_PUB_PATH")"

download_base_image() {
  if [[ -f "$BASE_IMG_PATH" ]]; then
    log "Using cached base image: ${BASE_IMG_PATH}"
    return 0
  fi
  local part_path="${BASE_IMG_PATH}.part"
  log "Downloading ${DISTRO} base image from ${BASE_IMG_URL}..."
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --progress-bar -o "$part_path" "$BASE_IMG_URL"
  else
    wget -O "$part_path" "$BASE_IMG_URL"
  fi
  mv -f "$part_path" "$BASE_IMG_PATH"
  log "Cached base image at ${BASE_IMG_PATH}"
}

build_cloud_init_iso() {
  TMP_DIR="$(mktemp -d)"
  local user_data="${TMP_DIR}/user-data"
  local meta_data="${TMP_DIR}/meta-data"

  cat > "$meta_data" <<EOF
instance-id: ${VM_NAME}
local-hostname: ${VM_NAME}
EOF

  if [[ "$DISTRO" == "ubuntu" ]]; then
    cat > "$user_data" <<EOF
#cloud-config
hostname: ${VM_NAME}
manage_etc_hosts: true
users:
  - name: tester
    gecos: Aperture QA Tester
    shell: /bin/bash
    groups: [sudo, video, render, audio]
    sudo: ALL=(ALL) NOPASSWD:ALL
    lock_passwd: false
    plain_text_passwd: tester
    ssh_authorized_keys:
      - ${SSH_PUB_KEY}
ssh_pwauth: false
package_update: true
package_upgrade: false
packages:
  - ca-certificates
  - libvulkan1
  - mesa-vulkan-drivers
  - vulkan-tools
  - libgl1
  - libegl1
  - libwayland-client0
  - libwayland-cursor0
  - libwayland-egl1
  - libxkbcommon0
  - libxkbcommon-x11-0
  - libx11-6
  - libx11-xcb1
  - libxcursor1
  - libxfixes3
  - fontconfig
  - libfreetype6
  - fonts-dejavu-core
  - xvfb
  - xauth
  - weston
  - xfce4
  - xfce4-terminal
  - lightdm
  - dbus-x11
  - python3
write_files:
  - path: /etc/lightdm/lightdm.conf.d/50-aperture-autologin.conf
    permissions: '0644'
    content: |
      [Seat:*]
      autologin-user=tester
      autologin-user-timeout=0
      user-session=xfce
  - path: /etc/systemd/system/mnt-aperture\\x2dshare.mount
    permissions: '0644'
    content: |
      [Unit]
      Description=Mount host Aperture share via virtio-9p
      ConditionPathIsDirectory=/mnt/aperture-share
      [Mount]
      What=aperture_share
      Where=/mnt/aperture-share
      Type=9p
      Options=trans=virtio,version=9p2000.L,msize=1048576,nofail
      [Install]
      WantedBy=multi-user.target
runcmd:
  - mkdir -p /mnt/aperture-share
  - chown tester:tester /mnt/aperture-share
  - systemctl daemon-reload
  - systemctl enable lightdm || true
  - systemctl enable 'mnt-aperture\x2dshare.mount' || true
  - systemctl set-default graphical.target || true
EOF
  else
    cat > "$user_data" <<EOF
#cloud-config
hostname: ${VM_NAME}
manage_etc_hosts: true
users:
  - name: tester
    gecos: Aperture QA Tester
    shell: /bin/bash
    groups: [wheel, video, render, audio]
    sudo: ALL=(ALL) NOPASSWD:ALL
    lock_passwd: false
    plain_text_passwd: tester
    ssh_authorized_keys:
      - ${SSH_PUB_KEY}
ssh_pwauth: false
package_update: true
package_upgrade: false
packages:
  - ca-certificates
  - vulkan-loader
  - mesa-vulkan-drivers
  - vulkan-tools
  - mesa-dri-drivers
  - mesa-libEGL
  - mesa-libGL
  - libwayland-client
  - libwayland-cursor
  - libwayland-egl
  - libxkbcommon
  - libxkbcommon-x11
  - libX11
  - libX11-xcb
  - libXcursor
  - libXfixes
  - fontconfig
  - freetype
  - dejavu-sans-fonts
  - xorg-x11-server-Xvfb
  - xorg-x11-xauth
  - weston
  - xfce4-session
  - xfce4-panel
  - xfwm4
  - xfdesktop
  - xfce4-terminal
  - lightdm
  - lightdm-gtk
  - python3
write_files:
  - path: /etc/lightdm/lightdm.conf.d/50-aperture-autologin.conf
    permissions: '0644'
    content: |
      [Seat:*]
      autologin-user=tester
      autologin-user-timeout=0
      user-session=xfce
  - path: /etc/systemd/system/mnt-aperture\\x2dshare.mount
    permissions: '0644'
    content: |
      [Unit]
      Description=Mount host Aperture share via virtio-9p
      ConditionPathIsDirectory=/mnt/aperture-share
      [Mount]
      What=aperture_share
      Where=/mnt/aperture-share
      Type=9p
      Options=trans=virtio,version=9p2000.L,msize=1048576,nofail
      [Install]
      WantedBy=multi-user.target
runcmd:
  - mkdir -p /mnt/aperture-share
  - chown tester:tester /mnt/aperture-share
  - systemctl daemon-reload
  - systemctl enable lightdm || true
  - systemctl enable 'mnt-aperture\x2dshare.mount' || true
  - systemctl set-default graphical.target || true
EOF
  fi

  if command -v cloud-localds >/dev/null 2>&1; then
    cloud-localds "$SEED_ISO_PATH" "$user_data" "$meta_data"
  elif command -v xorriso >/dev/null 2>&1; then
    xorriso -as mkisofs -quiet -volid cidata -joliet -rock -output "$SEED_ISO_PATH" "$user_data" "$meta_data"
  elif command -v genisoimage >/dev/null 2>&1; then
    genisoimage -quiet -output "$SEED_ISO_PATH" -volid cidata -joliet -rock "$user_data" "$meta_data"
  else
    mkisofs -quiet -output "$SEED_ISO_PATH" -volid cidata -joliet -rock "$user_data" "$meta_data"
  fi
  rm -rf "$TMP_DIR"
  TMP_DIR=""
}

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

provision_vm_headless() {
  log "Booting ${VM_NAME} headless to run cloud-init provisioning (timeout ${PROVISION_TIMEOUT}s)..."
  local accel=()
  mapfile -t accel < <(qemu_accel_args)

  qemu-system-x86_64 \
    "${accel[@]}" \
    -name "$VM_NAME" \
    -m "$MEMORY_MB" \
    -smp "$CPUS" \
    -drive "file=${VM_DISK_PATH},format=qcow2,if=virtio" \
    -drive "file=${SEED_ISO_PATH},format=raw,if=virtio,readonly=on" \
    -netdev "user,id=net0,hostfwd=tcp:127.0.0.1:${SSH_PORT}-:22" \
    -device virtio-net-pci,netdev=net0 \
    -display none \
    -serial "file:${VMS_DIR}/provision-serial.log" &
  QEMU_PID=$!

  local deadline=$((SECONDS + PROVISION_TIMEOUT))
  log "Waiting for SSH on 127.0.0.1:${SSH_PORT}..."
  while ! ssh_guest true 2>/dev/null; do
    if ! kill -0 "$QEMU_PID" 2>/dev/null; then
      die "QEMU exited unexpectedly during provisioning (see ${VMS_DIR}/provision-serial.log)"
    fi
    if [[ $SECONDS -ge $deadline ]]; then
      die "Timed out waiting for SSH after ${PROVISION_TIMEOUT}s (see ${VMS_DIR}/provision-serial.log)"
    fi
    sleep 3
  done

  log "SSH connected; waiting for cloud-init package installation to finish..."
  if ! ssh_guest "cloud-init status --wait >/dev/null 2>&1 || true"; then
    warn "cloud-init status returned non-zero; inspect guest logs if needed."
  fi

  log "Verifying clean non-dev guest environment (zero Go / zero Nix)..."
  ssh_guest "if command -v go >/dev/null 2>&1 || command -v nix >/dev/null 2>&1; then echo 'DEV_TOOLS_FOUND'; exit 1; fi"

  log "Powering off provisioned golden image cleanly..."
  ssh_guest "sudo poweroff" >/dev/null 2>&1 || true
  local shut_deadline=$((SECONDS + 60))
  while kill -0 "$QEMU_PID" 2>/dev/null; do
    if [[ $SECONDS -ge $shut_deadline ]]; then
      warn "Guest did not power off within 60s; terminating QEMU."
      kill "$QEMU_PID" 2>/dev/null || true
      break
    fi
    sleep 2
  done
  wait "$QEMU_PID" 2>/dev/null || true
  QEMU_PID=""

  date -u +%Y-%m-%dT%H:%M:%SZ > "$PROVISION_STAMP"
  log "Provisioned VM ready: ${VM_DISK_PATH}"
}

launch_interactive_vm() {
  local accel=()
  mapfile -t accel < <(qemu_accel_args)

  local qemu_args=(
    "${accel[@]}"
    -name "${VM_NAME}-interactive"
    -m "$MEMORY_MB"
    -smp "$CPUS"
    -drive "file=${VM_DISK_PATH},format=qcow2,if=virtio"
    -netdev "user,id=net0,hostfwd=tcp:127.0.0.1:${SSH_PORT}-:22"
    -device "virtio-net-pci,netdev=net0"
    -device virtio-vga
    -device qemu-xhci
    -device usb-tablet
  )

  case "$DISPLAY_BACKEND" in
    gtk)
      qemu_args+=(-display gtk)
      ;;
    sdl)
      qemu_args+=(-display sdl)
      ;;
    spice)
      qemu_args+=(-spice "port=5930,addr=127.0.0.1,disable-ticketing=on" -display none)
      log "SPICE server listening on spice://127.0.0.1:5930"
      ;;
  esac

  if [[ -n "$SHARE_DIR" ]]; then
    [[ -d "$SHARE_DIR" ]] || die "--share-dir does not exist: ${SHARE_DIR}"
    local abs_share
    abs_share="$(cd "$SHARE_DIR" && pwd)"
    qemu_args+=(-virtfs "local,path=${abs_share},mount_tag=aperture_share,security_model=mapped-xattr,id=aperture_share")
    log "Sharing host folder ${abs_share} -> guest /mnt/aperture-share (virtio-9p)"
  fi

  log "Launching interactive graphical VM '${VM_NAME}' (SSH: ssh -i ${SSH_KEY_PATH} -p ${SSH_PORT} tester@127.0.0.1)..."
  exec qemu-system-x86_64 "${qemu_args[@]}"
}

download_base_image

if [[ "$FORCE" == "1" || ! -f "$VM_DISK_PATH" ]]; then
  log "Creating copy-on-write qcow2 overlay at ${VM_DISK_PATH} (${DISK_SIZE})..."
  rm -f "$VM_DISK_PATH" "$SEED_ISO_PATH" "$PROVISION_STAMP"
  qemu-img create -f qcow2 -F qcow2 -b "$BASE_IMG_PATH" "$VM_DISK_PATH" "$DISK_SIZE" >/dev/null
  build_cloud_init_iso
fi

if [[ ! -f "$PROVISION_STAMP" ]]; then
  provision_vm_headless
else
  log "Reusing already-provisioned VM disk: ${VM_DISK_PATH} (pass --force to rebuild)"
fi

if [[ "$INTERACTIVE" == "1" ]]; then
  launch_interactive_vm
else
  log "Done. Boot interactively with:"
  log "  ./scripts/vm/vm-create.sh --distro ${DISTRO} --name ${VM_NAME} --interactive --share-dir <dist-dir>"
  log "Or run automated cold-start verification with:"
  log "  ./scripts/vm/vm-test.sh --distro ${DISTRO} --vm-name ${VM_NAME}"
fi
