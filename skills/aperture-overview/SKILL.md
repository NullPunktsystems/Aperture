---
name: aperture-overview
description: Use when onboarding to the Aperture repository, checking package DAG rules, running Nix build/test/vet commands, verifying security boundaries, or updating project skills after code changes.
---

# Aperture Overview

## Project Identity

Aperture (`github.com/cinderflaer/aperture`) is a pure-Go aerospace engineering IDE, parametric CAD kernel, multi-fidelity aerodynamics and stealth suite, 6-DOF flight simulator, GPU evolutionary optimizer, and MIL-DTL-31000B blueprint exporter. The name comes from AESA radar arrays and the curved framing brackets in `assets/icon/icon.png`.

## Repository Layout

| Path | Role |
| :--- | :--- |
| `cmd/aperture/` | Native Gio + Hardware Vulkan 4x MSAA desktop IDE (CGO on Linux) |
| `cmd/aperture-cli/` | Headless batch/CI CLI (`CGO_ENABLED=0`) |
| `cmd/aperture-mcp/` | 90-tool Model Context Protocol server over stdio or HTTP/SSE (`CGO_ENABLED=0`) |
| `cmd/aperture-server/` | Multi-user enterprise HTTP + SSE backend server (`CGO_ENABLED=0`) |
| `cmd/aperture-datagen/` | Parallel physics dataset generator for Colab L4 ResNet-MLP surrogates (`CGO_ENABLED=0`) |
| `internal/archcheck/` | Static AST package DAG and headless-isolation verifier (`dag_test.go`) |
| `internal/ui/` | Native desktop IDE: `app`, `assets`, `charts`, `components`, `dock`, `ipc`, `panels`, `schema`, `theme` |
| `pkg/` | Pure-Go headless engineering kernel, renderers, MCP server, blueprints, evo, storage, and V&V |
| `assets/icon/` | Application icons (`icon.png`) |
| `docs/plan/` | Detailed technical architecture plans (`00-MASTER-PLAN.md` through `13-enterprise-feature-roadmap.md`) |
| `skills/` | Zero-context agent reference skills |

## Package DAG Invariants

`internal/archcheck/dag_test.go` (`TestArchitectureInvariants`) enforces five rules via `go/parser` on every non-test `.go` file:

1. No `pkg/...` package may import `internal/...`.
2. Only `internal/ui/...` and `cmd/aperture` may import `gioui.org/...`.
3. Neither `pkg/...` nor `cmd/aperture-mcp` nor `cmd/aperture-cli` may import `internal/ui/...`.
4. Layer 0 foundation packages (`pkg/units`, `pkg/math3d`, `pkg/coord`) may only import stdlib or other Layer 0 packages.
5. Intra-module imports must form a strict DAG (DFS 3-color cycle check).

## Nix DevShell and Build/Test Commands

`flake.nix` pins the reproducible devShell (`go` 1.27.4, `pkg-config`, `golangci-lint`, `gopls`, `glslang`, `git`, plus Wayland, X11, Vulkan loader/headers, fontconfig, and freetype on Linux). `go.mod` targets `go 1.26` with `gioui.org v0.10.3`.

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

Aperture enforces six hardening boundaries (remediated in commit `7c7a2d3` for CVE-SWARM-2026-001 through CVE-SWARM-2026-006 and hardened further in `01984a3`):

| Boundary | Enforcement Point | Rule |
| :--- | :--- | :--- |
| Zip-Slip and path traversal | `pkg/storage/storage.go`, `pkg/blueprint/tdp/tdp.go` | Reject `..`, absolute paths, and paths escaping target root before extraction or archive write |
| Auth, RBAC, and OCC | `pkg/server/server.go`, `pkg/server/protocol.go` | PBKDF2-HMAC-SHA256 (100,000 iterations, 32-byte key), 4 roles (`admin`, `lead`, `engineer`, `viewer`), mandatory `base_revision` optimistic concurrency checks |
| IPC socket and render caps | `internal/ui/ipc/server.go`, `pkg/render/api.go` | Per-UID private socket path (`$XDG_RUNTIME_DIR/aperture/ide-<pid>.sock`), bounded render dimensions (`render.MaxRenderDim`, `render.MaxRenderPixels`) |
| Temp-dir symlink containment | `internal/ui/ipc/human.go` (`verifyTempContainedPath`) | Resolve symlinks via `filepath.EvalSymlinks` on existing ancestors and confine all `--human-mode` screenshots inside `os.TempDir()` |
| Colab CLI flag validation | `pkg/evo/colab/client.go` (`ValidateSessionName`) | Reject leading `-` flags and unsafe characters before invoking `google-colab-cli` |
| Finite-value physics guards | `pkg/aero/l2/vlm.go`, `pkg/aero/linalg/linalg.go`, `pkg/flight/eom.go`, `pkg/hardware/coupling.go`, `pkg/radar/rcs/solver.go` | Reject `NaN`, `Inf`, and non-positive physical geometry before solver execution |

## Deferred Roadmap Notes

- **Two-tier photorealistic rendering (deferred for later):** Combine a real-time Vulkan Studio PBR viewport tier with an optional on-demand Blender 5.1.1 Cycles path-traced render mode for studio stills. Do not start implementing this unless requested.

## Mandatory Skill Maintenance Rule

Every code change that alters packages, CLI flags, MCP tools, UI schemas, shaders, physics invariants, or security boundaries MUST update the matching `skills/*/SKILL.md` (and `AGENTS.md` if top-level routing changes) in the same commit or PR. Stale skills fail review.

## Related Skills

- `aperture-cad-physics`: `pkg/` physics solvers, CAD geometry, hardware packaging, and invariants
- `aperture-vulkan-ui`: Hardware Vulkan 4x MSAA renderer, Gio 4-zone IDE, JSON schemas, and interactive charts
- `aperture-mcp-qa`: 90-tool MCP server, live IDE IPC, `--human-mode` usability testing, and V&V suite
- `aperture-blueprints-evo-server`: MIL-DTL-31000B blueprints, GPU/Colab evolution, and client/server storage
