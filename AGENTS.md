# Aperture Agent Entrypoint

Aperture (`github.com/NullPunktsystems/Aperture`) is a pure-Go aerospace engineering IDE, parametric CAD kernel, multi-fidelity aero/stealth/6-DOF suite, GPU evolutionary optimizer, and MIL-DTL-31000B blueprint exporter.

## Zero-Context Skills Index

Skills live in the standalone `NullPunktsystems/Docs` repository (`/mnt/bigdrive/Projects/Docs`). Read the matching skill before changing code:

| Skill | Read When Working On |
| :--- | :--- |
| [aperture-overview/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-overview/SKILL.md) | Repo layout, `internal/archcheck` DAG rules, Nix builds/tests, security hardening boundaries, deferred roadmap |
| [aperture-cad-physics/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-cad-physics/SKILL.md) | `pkg/` CAD geometry, aerodynamics (`l0`..`l3`), propulsion, structures, 6-DOF flight, stealth radar, 154-item OEM/ATA + open-data hardware packaging & plumbing |
| [aperture-vulkan-ui/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-vulkan-ui/SKILL.md) | Hardware Vulkan 4x MSAA viewport (`pkg/render/gpuvk`), Blender 5.1+ Cycles Studio PBR (`pkg/render/cycles`), GLSL shaders, Gio 4-zone IDE, JSON UI schemas, interactive charts |
| [aperture-mcp-qa/SKILL.md](/mnt/bigdrive/Projects/Docs/apps/aperture/aperture-mcp-qa/SKILL.md) | 108-tool MCP server (`cmd/aperture-mcp`, `pkg/mcp`), live IDE Unix IPC, `--human-mode` usability audits, `pkg/vv` benchmarks |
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
```

## Mandatory Skill Maintenance Rule

Whenever you add, rename, or change packages, CLI flags, MCP tools, UI schemas, Vulkan shaders, physics invariants, or security boundaries, update the corresponding skill in `/mnt/bigdrive/Projects/Docs/apps/aperture/` (and this `AGENTS.md` if top-level routing changes) in the same milestone. Reviewers (`@professor`) audit for stale skills and block merges when skills drift from code.

## Mandatory Internal AI Training & Benchmark Rule

All internal AI training scripts (`train_aero.py`, `aperture/`, `trace/`), unified **Aero** checkpoints (`Docs/ai/models/aero_v*.json.gz`), and automated benchmark + SVG scorecard code live exclusively in `/mnt/bigdrive/Projects/Docs/ai/`. Whenever you train or update any neural model or weights in Aperture, run:

```bash
cd /mnt/bigdrive/Projects/Docs
nix develop --command python3 ai/benchmarks/run_ai_benchmarks.py --record --label "<version-or-change>"
```

and inspect `Docs/ai/benchmarks/README.md` plus the 4 generated SVG graphics in `Docs/ai/benchmarks/graphics/` before committing.
