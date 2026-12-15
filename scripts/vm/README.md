# Nullpunkt Aperture Linux VM Automation (`scripts/vm/`)

Self-contained QEMU/KVM automation for provisioning clean, non-developer Linux
VMs (Ubuntu 24.04 Noble and Fedora 41+) and running automated cold-start
portability and Free Evaluation verification against fresh commercial Aperture
binaries.

## Host Prerequisites

The host machine needs QEMU/KVM, cloud-init ISO generation, SSH client tools,
and `patchelf` (required on NixOS hosts to rewrite Nix ELF interpreters to the
standard Linux dynamic linker `/lib64/ld-linux-x86-64.so.2`).

- **NixOS:**
  ```bash
  nix shell nixpkgs#qemu nixpkgs#cloud-utils nixpkgs#cdrtools nixpkgs#patchelf nixpkgs#openssh nixpkgs#curl
  ```
- **Ubuntu / Debian:**
  ```bash
  sudo apt-get install -y qemu-system-x86 qemu-utils cloud-image-utils patchelf openssh-client curl
  ```
- **Fedora:**
  ```bash
  sudo dnf install -y qemu-system-x86 qemu-img xorriso patchelf openssh-clients curl
  ```

Verify host dependencies at any time:

```bash
./scripts/vm/vm-create.sh --check-deps
./scripts/vm/vm-test.sh --check-deps
```

## Environment Variables

| Variable | Default | Purpose |
| :--- | :--- | :--- |
| `NP_VM_CACHE_DIR` | `${HOME}/.cache/nullpunkt-vms` | Cache directory for base cloud images, SSH keys, and provisioned VM overlays |
| `NP_VM_UBUNTU_IMAGE_URL` | Official Ubuntu 24.04 Noble cloud image | Override Ubuntu base image download URL |
| `NP_VM_FEDORA_IMAGE_URL` | Official Fedora 41 Cloud Base qcow2 | Override Fedora base image download URL |
| `NP_VM_PROVISION_TIMEOUT` | `600` | Max seconds to wait for initial `cloud-init` package setup |
| `NP_VM_COLD_START_MAX_SEC` | `60` | Cold-start latency ceiling (seconds) enforced by `vm-test.sh` |
| `NULLPUNKT_BUILD_TIMESTAMP` | Current UTC RFC3339 timestamp | Reproducible `BuildTimestamp` ldflag passed to commercial builds |

## 1. Provisioning a Clean Non-Dev VM (`vm-create.sh`)

Downloads and caches the official cloud image, creates a copy-on-write qcow2
overlay, and provisions a clean `tester` user with desktop/Wayland/X11/Mesa/Vulkan
runtime libraries and zero Go, Nix, or compiler toolchains:

```bash
# Provision Ubuntu 24.04 Noble golden VM
./scripts/vm/vm-create.sh --distro ubuntu

# Provision Fedora 41+ golden VM
./scripts/vm/vm-create.sh --distro fedora
```

### Minimal Linux Runtime Requirements

Minimal and headless Linux cloud images must include `libxkbcommon-x11-0` (Ubuntu/Debian) or `libxkbcommon-x11` (Fedora) alongside Wayland, X11, Mesa, and Vulkan runtime libraries to satisfy Gio's Linux X11+Wayland dynamic link set (`vm-create.sh` provisions this automatically).

### Interactive Graphical Desktop Session

Boot a graphical desktop VM with VirtIO-GPU, auto-login (`tester`), and a shared
host folder mounted inside the guest at `/mnt/aperture-share` via `virtio-9p`:

```bash
./scripts/vm/vm-create.sh \
  --distro ubuntu \
  --interactive \
  --share-dir ./dist \
  --display gtk
```

Inside the guest desktop, open a terminal and launch `/mnt/aperture-share/aperture`
normally. Pass `--display spice` to serve over `spice://127.0.0.1:5930` instead
of a local GTK window.

## 2. Automated Cold-Start Verification (`vm-test.sh`)

Builds fresh stripped commercial `./cmd/aperture` and `./cmd/aperture-cli`
binaries (with RFC3339 `BuildTimestamp` ldflags and automatic `patchelf` on
NixOS hosts), boots a disposable copy-on-write snapshot overlay of the golden
VM, executes the verification suite over SSH, tears down the ephemeral overlay
via `trap`, and prints a PASS/FAIL timing table:

```bash
# Run full build + cold-start verification on Ubuntu 24.04
./scripts/vm/vm-test.sh --distro ubuntu

# Run on Fedora 41+ (auto-creating the golden VM if not yet provisioned)
./scripts/vm/vm-test.sh --distro fedora --auto-create

# Dry-run without downloading images or booting QEMU
./scripts/vm/vm-test.sh --distro ubuntu --dry-run
```

### Automated Checks Executed Inside the Guest

1. `clean_non_dev_guest`: Confirms zero `go` and zero `nix` binaries exist on PATH.
2. `ldd_zero_missing_libs`: Verifies `0` `not found` shared libraries and `0` `/nix/store` references on both `aperture` and `aperture-cli`.
3. `cli_cold_start_info_validate`: Times `aperture-cli info --ref c172` and `aperture-cli validate --ref c172` (`< 60 s`).
4. `gui_headless_cold_start_ipc`: Launches `aperture -ref c172` under `xvfb-run` / `weston --backend=headless` with Mesa software Vulkan (`lavapipe`), verifies JSON-RPC `ide.ping` over `-ipc-socket`, and checks for zero missing-`.so` / panic / segfault errors.
5. `free_eval_user_export_lock`: Verifies `aperture-cli export --ref b747_100 --format step_ap242` fails locked in Free Evaluation Mode with `--license` / `NULLPUNKT_LICENSE` instructions and writes no output file.
6. `ref1c172_free_step_ap242`: Runs the compiled `evalgate` CAD matrix verifier inside the clean guest, confirming unmodified `Ref1C172` exports watertight `ISO-10303-21;` STEP AP242 and 1:1 DXF in Free Evaluation Mode while modified/spoofed/other user models are locked.
7. `cold_start_budget`: Asserts combined cold-start time stays below `NP_VM_COLD_START_MAX_SEC` (`60 s`).
