# Aperture Agent Entrypoint

Aperture (`github.com/NullPunktsystems/Aperture`) is a pure-Go aerospace engineering IDE, parametric CAD kernel, multi-fidelity aero/stealth/6-DOF suite, GPU evolutionary optimizer, and MIL-DTL-31000B blueprint exporter.

## Zero-Context Skills Index

Skills live in the standalone `NullPunktsystems/Docs` repository (`/mnt/bigdrive/Projects/Docs`). Read the matching skill before changing code:

| Skill | Read When Working On |
| :--- | :--- |
| [aperture-overview/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-overview/SKILL.md) | Repo layout, `internal/archcheck` DAG rules, Nix builds/tests, security hardening boundaries, deferred roadmap |
| [aperture-cad-physics/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-cad-physics/SKILL.md) | `pkg/` CAD geometry, aerodynamics (`l0`..`l3`), propulsion, structures, 6-DOF flight, stealth radar, 154-item OEM/ATA + open-data hardware packaging & plumbing |
| [aperture-vulkan-ui/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-vulkan-ui/SKILL.md) | Hardware Vulkan 4x MSAA viewport (`pkg/render/gpuvk`), Blender 5.1+ Cycles Studio PBR (`pkg/render/cycles`), GLSL shaders, Gio 4-zone IDE, JSON UI schemas, interactive charts |
| [aperture-mcp-qa/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-mcp-qa/SKILL.md) | 111-tool commercial MCP server (`119` under `-tags internal_research`; `cmd/aperture-mcp`, `pkg/mcp`), live IDE Unix IPC, `--human-mode` usability audits, `pkg/vv` benchmarks |
| [aperture-blueprints-evo-server/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-blueprints-evo-server/SKILL.md) | MIL-DTL-31000B blueprints, per-part mm plans, STEP/IGES/TDP, GPU/Colab wing evolution & surrogates, `aperture-server`, encrypted `.aperture` vaults, Git-style VCS |

## Golden Nix Build and Test Commands

Run all Go and shader commands inside the `flake.nix` devShell (Go toolchain from `nixpkgs/nixos-unstable`, Vulkan, GLSL, Wayland/X11):

```bash
# Headless binaries (pure Go, CGO_ENABLED=0)
nix develop --command env CGO_ENABLED=0 go build ./cmd/aperture-cli ./cmd/aperture-mcp ./cmd/aperture-server ./cmd/aperture-datagen

# Native desktop IDE (Linux CGO + Vulkan 4x MSAA)
nix develop --command go build ./cmd/aperture

# Static analysis + core invariants
nix develop --command go vet ./...
nix develop --command go test -race -count=1 ./internal/archcheck/... ./pkg/mcp/...

# Full test suite
nix develop --command go test -race -count=1 ./...

# Mandatory fail-closed verification gate (includes Syubil v0.7.0)
nix develop --command ./scripts/np-vv verify
```

## Mandatory Syubil v0.7.0 Verification Gate

- Every commit (`pre-commit`), `./scripts/np-vv verify`, and `pre-push` enforces fail-closed **Syubil v0.7.0** (`syubil.toml` + `.syubil-baseline.json` ratchet) inside Gate 4.
- `pre-commit` runs `syubil diff --base HEAD`, `verify`/`full`/`release` run `syubil check ./...`, and `pre-push` requires `"syubil": "PASS"` in `.git/np-vv-stamps/<HEAD>.json`.
- `nix develop` exposes `.nix-bin/syubil` on `$PATH` (resolving `$NP_SYUBIL_BIN`, `/nix/store/*-syubil-*/bin/syubil`, or sibling `../syubil` cached under `~/.cache/nullpunkt/syubil-<sha>`).

## PR-Only `main` & Zero-Wait Continuous PR Mode (Default)

- **PR-Only `main`:** Direct pushes to `main`/`master` are hard-blocked (`BLOCKED_DIRECT_MAIN_PUSH`) by `.githooks/pre-push`. Never run `git push origin main` and never run `gh pr merge` (only the human merges PRs in GitHub).
- **Zero-Wait Continuous PR Mode:** Never run blocking `./scripts/np-vv pr wait` (or `--wait`) or pause waiting for a human to merge a PR unless the user explicitly asks to wait. Keep committing and pushing to the open feature PR branch, run `./scripts/np-vv verify`, open/update the PR via `./scripts/np-vv pr`, clean up worker worktrees, print the clickable PR URL, and exit cleanly.
- **Cross-Repo Dependency Without Waiting (`0` `replace`):** When `Aperture` needs unmerged `Gongjang-core` changes, pin `go.mod` directly to the pushed `Gongjang-core` commit SHA via `GOPRIVATE=github.com/NullPunktsystems/* GOPROXY=direct go get github.com/NullPunktsystems/Gongjang-core@<commit-sha>` (`0` local `replace` directives). Tagging `vX.Y.Z` and bumping to semver happens post-merge once the human batch-merges the PRs.

## Mandatory Skill Maintenance Rule

Whenever you add, rename, or change packages, CLI flags, MCP tools, UI schemas, Vulkan shaders, physics invariants, or security boundaries, update the corresponding skill in `/mnt/bigdrive/Projects/Docs/apps/aperture/` (and this `AGENTS.md` if top-level routing changes) in the same milestone. Reviewers (`@professor`) audit for stale skills and block merges when skills drift from code.

## Mandatory Internal AI Training & Benchmark Rule

All internal AI training (`Docs/ai/training/gotrainer/`), unified **Aero** checkpoints (`Docs/ai/models/aero_v<major>.<minor>-<a..z>.json.gz`), and automated benchmark + SVG scorecard tooling (`Docs/ai/benchmarks/go_harness/`) live exclusively in `/mnt/bigdrive/Projects/Docs/ai/` and are 100% pure Go (zero Python). Whenever you train or update any neural model or weights in Aperture, run:

```bash
cd /mnt/bigdrive/Projects/Docs/ai/benchmarks/go_harness
nix develop /mnt/bigdrive/Projects/Docs --command go run . bench --aero /mnt/bigdrive/Projects/Docs/ai/models/<file>.json.gz --record --label "<version-or-change>"
```

and inspect `Docs/ai/benchmarks/README.md` plus the 4 generated SVG graphics in `Docs/ai/benchmarks/graphics/` before committing.
