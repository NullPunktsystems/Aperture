---
name: aperture-overview
description: Use when onboarding to the Aperture repository, checking package DAG rules, running Nix build/test/vet commands, verifying security boundaries, or updating project skills after code changes.
---

# Aperture Overview

## Project Identity

Aperture (`github.com/Ingeniumware/aperture`) is a pure-Go aerospace engineering IDE, parametric CAD kernel, multi-fidelity aerodynamics and stealth suite, 6-DOF flight simulator, GPU evolutionary optimizer, and MIL-DTL-31000B blueprint exporter. The name comes from AESA radar arrays and the curved framing brackets in `assets/icon/icon.png`.

## Repository Layout

| Path | Role |
| :--- | :--- |
| `cmd/aperture/` | Native Gio + Hardware Vulkan 4x MSAA desktop IDE (CGO on Linux), including zero-daemon `LiveMesh` dynamic `Apps` cross-app menu & real-time `.np-board` sync |
| `cmd/aperture-cli/` | Headless batch/CI CLI (`CGO_ENABLED=0`) |
| `cmd/aperture-mcp/` | 105-tool Model Context Protocol server over stdio or HTTP/SSE (`CGO_ENABLED=0`) |
| `cmd/aperture-server/` | Multi-user enterprise HTTP + SSE backend server (`CGO_ENABLED=0`) |
| `cmd/aperture-datagen/` | Parallel physics dataset generator for Colab L4 ResNet-MLP surrogates (`CGO_ENABLED=0`) |
| `internal/archcheck/` | Static AST package DAG and headless-isolation verifier (`dag_test.go`) |
| `internal/ui/` | Native desktop IDE: `app` (including `gongjang_plugin.go` implementing `gongjang-core/pkg/app.IndustryPlugin` + `pkg/ext.Registry` 5 extension points: menus, CAD/livery renderer, aero/DFM physics solver, STEP/TDP exporters, and backend-agnostic `GongjangPanel`), `assets`, `charts`, `ipc`, `panels` (reusable UI `theme`, `components`, `dock`, `schema` come from `github.com/Ingeniumware/gongjang-core/pkg/ui/...`) |
| `pkg/` | Pure-Go headless aerospace engineering kernel, MCP server, blueprints, evo, storage, V&V, `pkg/busbridge` (zero-daemon `appmesh` live cross-app menus & real-time state sync), and thin type-alias bridges (`pkg/render/scene`, `pkg/livery`, `pkg/evo/neural`) over `github.com/Ingeniumware/gongjang-core` |
| `assets/icon/` | Application icons (`icon.png`, `aperture_64.png`, `aperture_256.png`) |
| `docs/plan/` | Detailed technical architecture plans (`00-MASTER-PLAN.md` through `13-enterprise-feature-roadmap.md`) |
| `docs/reference/editor-visuals/` | Local 13-image UI and shading reference pack (`INDEX.md`) for 3D editor ergonomics, fuselage/wing sculpting, turbine/gear inspectors, and studio lighting |
| `skills/` | Zero-context agent reference skills |

## Package DAG Invariants

`internal/archcheck/dag_test.go` (`TestArchitectureInvariants`) enforces five rules via `go/parser` on every non-test `.go` file:

1. No `pkg/...` package may import `internal/...`.
2. Only `internal/ui/...` and `cmd/aperture` may import `gioui.org/...`.
3. Neither `pkg/...` nor `cmd/aperture-mcp` nor `cmd/aperture-cli` may import `internal/ui/...` or `github.com/cinderflaer/gongjang-core/pkg/ui/...`.
4. Layer 0 foundation packages (`units`, `math3d`, `coord`) live in `github.com/cinderflaer/gongjang-core/pkg/{units,math3d,coord}` and must not be duplicated locally in Aperture.
5. Intra-module imports must form a strict DAG (DFS 3-color cycle check).

## Nix DevShell and Build/Test Commands

`flake.nix` pins the reproducible devShell (`go` from `nixpkgs/nixos-unstable`, `pkg-config`, `golangci-lint`, `gopls`, `glslang`, `git`, plus Wayland, X11, Vulkan loader/headers, fontconfig, and freetype on Linux). `go.mod` targets `go 1.26` with `gioui.org v0.10.3`.

Run every Go command through `nix develop --command`:

```bash
# Headless binaries (pure Go, zero CGO)
nix develop --command env CGO_ENABLED=0 go build ./cmd/aperture-cli ./cmd/aperture-mcp ./cmd/aperture-server ./cmd/aperture-datagen

# Native desktop IDE (Linux CGO + Vulkan 4x MSAA)
nix develop --command go build ./cmd/aperture

# Full static analysis
nix develop --command go vet ./...

# Architecture DAG + MCP test suites
nix develop --command go test -race -count=1 ./internal/archcheck/... ./pkg/mcp/...

# Full workspace test run
nix develop --command go test -race -count=1 ./...
```

## Security Hardening Boundaries

Aperture enforces nine hardening boundaries covering CVE-SWARM-2026-001 through CVE-SWARM-2026-009:

| Boundary | Enforcement Point | Rule |
| :--- | :--- | :--- |
| Zip-Slip and path traversal | `pkg/storage/storage.go`, `pkg/blueprint/tdp/tdp.go` | Reject `..`, absolute paths, and paths escaping target root before extraction or archive write |
| Auth, RBAC, and OCC | `pkg/server/server.go`, `pkg/server/protocol.go` | PBKDF2-HMAC-SHA256 (100,000 iterations, 32-byte key), 4 roles (`admin`, `lead`, `engineer`, `viewer`), mandatory `base_revision` optimistic concurrency checks |
| IPC socket and render caps | `internal/ui/ipc/server.go`, `cmd/aperture/main.go`, `pkg/render/api.go` | Per-UID private socket path (`$XDG_RUNTIME_DIR/aperture/ide-<pid>.sock`), explicit `-ipc-socket` fail-fast on non-user-owned dirs, bounded render dimensions (`render.MaxRenderDim`, `render.MaxRenderPixels`) |
| Temp-dir symlink containment | `internal/ui/ipc/human.go` (`verifyTempContainedPath`) | Resolve symlinks via `filepath.EvalSymlinks` on existing ancestors and confine all `--human-mode` screenshots inside `os.TempDir()` |
| Colab CLI flag validation | `pkg/evo/colab/client.go` (`ValidateSessionName`) | Reject leading `-` flags and unsafe characters before invoking `google-colab-cli` |
| Finite-value physics guards | `pkg/aero/l2/vlm.go`, `pkg/aero/linalg/linalg.go`, `pkg/flight/eom.go`, `pkg/hardware/coupling.go`, `pkg/radar/rcs/solver.go` | Reject `NaN`, `Inf`, and non-positive physical geometry before solver execution |
| Blind vault ACL (CVE-SWARM-2026-007) | `pkg/server/vault.go`, `pkg/server/vault_vcs.go` | Enforce `OwnerID` + owner-managed `PUT /api/v1/vaults/{id}/collaborators`; return `404` to non-members to avoid vault existence leaks |
| Vault and VCS DoS quotas (CVE-SWARM-2026-008) | `pkg/server/server.go`, `vault.go`, `vault_vcs.go`, `vcs.go` | Cap per-user vaults (`MaxVaultsPerUser=64`), global vault bytes (`MaxTotalVaultBytes=512 MiB`), per-vault commits (`MaxCommitsPerVault=256`), and per-project commits (`MaxCommitsPerProject=1000`) |
| Client RAM wipe and process guard (CVE-SWARM-2026-009) | `pkg/storage/memguard_linux.go`, `internal/ui/app/project.go` | Call `HardenProcessMemory()` (`PR_SET_DUMPABLE=0`, `RLIMIT_CORE=0`) at startup; store keys in off-heap `SecretBuf` (`mmap`, `mlock`, `MADV_DONTDUMP`, `MADV_WIPEONFORK`, `PROT_NONE` at rest); wipe active secrets on Lock/Close (`LockVaultAndReturnToStart`, `WipeSecretsOnShutdown`) |

## Enterprise Defense-Workstation Linux Hardening Profile

Keep this host-hardening baseline in `skills/` (do not copy it into `README.md`). For classified or defense-workstation Linux deployments running Aperture:

- Set `kernel.yama.ptrace_scope = 3` to block `ptrace` attachment across all user processes.
- Boot with Linux `lockdown=confidentiality` and UEFI Secure Boot to restrict `/dev/mem`, kexec, and unsigned kernel modules.
- Enable encrypted swap (dm-crypt / LUKS with ephemeral keys) or disable swap so RAM pages never land on disk in plaintext.
- Isolate multi-tenant or high-assurance workloads inside AMD SEV-SNP or Intel TDX confidential VMs when available.
- Separate rendering and storage via thin-client or VDI server isolation (Waypipe, VNC, or Moonlight) so classified geometry never leaves the controlled workstation or enclave.

## Clean-Room Open-Source Design Policy

Study public aerodynamic formulations, UI ergonomics, and file formats from NASA OpenVSP (NOSA), FreeCAD/OpenCASCADE (LGPL), XFLR5/XFOIL/AVL, OpenAeroStruct (BSD-3), SUAVE (LGPL), JSBSim (LGPL), Blender (GPL), and OpenRocket (GPL). Implement every solver, geometry kernel, UI widget, and shader as pure clean-room Go and GLSL inside Aperture with zero copied GPL or copyleft source code.

Aperture ships a 98-item public OEM/ATA hardware catalog (`pkg/hardware/defaults/hardware_catalog.json`, including `wing_pylon_launcher` swept underwing pylons + LAU-128 slider rails, air intake tunnels, exhaust shrouds, and fuel pipe manifolds), 4,332-tri 6-material industrial CAD engine assemblies (`pkg/render/scene/engine_mesh.go`), auto-routed 3D fuel pipes and air tunnels (`pkg/render/scene/hardware_mesh.go`), a bounded pure-Go STL/OBJ mesh importer (`pkg/render/scene/mesh_import.go`), and headless Blender 5.1+ Cycles Studio PBR rendering (`pkg/render/cycles`). Visual ergonomics follow the 13 local reference plates cataloged in `docs/reference/editor-visuals/INDEX.md`.

## Deferred Roadmap Notes

Do not start implementing these unless requested:

1. **Curated 250+ Aerospace/Engineering Material Catalog + Custom Importer:** Expand `pkg/materials` with 250+ verified aerospace materials (MIL-HDBK-5J, FAA/NIAR NCAMP/CMH-17, NIST MDR, NASA MAPTIS) plus a custom MatML, CSV, JSON, and `.FCMat` importer.

## Mandatory Skill Maintenance Rule

Every code change that alters packages, CLI flags, MCP tools, UI schemas, shaders, physics invariants, or security boundaries MUST update the matching `skills/*/SKILL.md` (and `AGENTS.md` if top-level routing changes) in the same commit or PR. Stale skills fail review.

## Related Skills

- `aperture-cad-physics`: `pkg/` physics solvers, CAD geometry, hardware packaging, and invariants
- `aperture-vulkan-ui`: Hardware Vulkan 4x MSAA renderer, Gio 4-zone IDE, JSON schemas, and interactive charts
- `aperture-mcp-qa`: 92-tool MCP server, live IDE IPC, `--human-mode` usability testing, and V&V suite
- `aperture-blueprints-evo-server`: MIL-DTL-31000B blueprints, GPU/Colab evolution, and client/server storage
