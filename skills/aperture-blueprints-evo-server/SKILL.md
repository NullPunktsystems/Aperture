---
name: aperture-blueprints-evo-server
description: Use when editing Aperture MIL-DTL-31000B blueprint/CAD exporters, GPU/Colab wing evolution and neural surrogates, or client/server storage and RBAC.
---

# Aperture Blueprints, GPU Evolution, and Client/Server

## Production Blueprints, CAD Export, and PLM (`pkg/blueprint`, `pkg/plm`, `pkg/allowables`)

| Package | Responsibility |
| :--- | :--- |
| `pkg/blueprint/cad/` | STEP AP242 (`step_ap242.go`) and IGES/DXF/SVG exporters (`exporters.go`). IGES global section uses exact Hollerith string `8HAperture` (length prefix MUST match character count) |
| `pkg/blueprint/sheets/`, `layout/`, `hlr/`, `vector/`, `standards/` | Multi-sheet MIL-DTL-31000B title blocks, hidden-line removal, orthographic projections, dimensioning |
| `pkg/blueprint/bom/`, `dfm/`, `flatpattern/`, `composite/`, `cmm/` | Indented Bills of Materials (CSV/JSON), DFM release gate checks, 1:1 CNC flat patterns, composite ply-books, CMM inspection points |
| `pkg/blueprint/tdp/` | SHA-256-signed Technical Data Package `.zip` archive assembly with Zip-Slip path validation |
| `pkg/plm/`, `pkg/allowables/` | Requirements verification (`VerifyRequirementsAtRevision` flags suspect links when `RevisionID` drifts from baseline), Engineering Change Notices (`ecn.go`), material allowables |

**Common mistake:** Changing the IGES producer string without updating its Hollerith byte count (`8HAperture`) corrupts downstream CAD parsers.

## GPU/Colab Wing Evolution and Surrogates (`pkg/evo`, `cmd/aperture-datagen`)

| Path | Responsibility |
| :--- | :--- |
| `pkg/evo/engine.go`, `types.go` | Multi-objective NSGA-style part evolution including `PartWingPlanform` (sweep propagation across wing geometry), structural wingbox coupling, and candidate application |
| `pkg/evo/neural/`, `pkg/evo/neural/weights/` | Embedded pretrained L4 ResNet-MLP neural surrogates (`airfoil_surrogate_v1.json.gz`, `fighter_wing_surrogate_v1.json.gz`) for rapid fitness screening |
| `pkg/evo/colab/client.go` | Safe non-interactive wrapper for `google-colab-cli`; `ValidateSessionName` rejects flag injection (leading `-`) and unsafe characters |
| `pkg/evo/topology/`, `compute/`, `datagen/` | Rib topology optimization, local GPU probe, parallel Latin Hypercube exact-physics dataset generation |
| `cmd/aperture-datagen/` | Standalone CLI (`--task=airfoil|fighter_wing`, `--samples`, `--seed`, `--workers`, `--format=csv|jsonl`, `--out`) |
| `internal/ui/app/evo_compete.go` | `Controller.InitEvoDefaults()` initializes Mode 8 defaults and probes local GPU and `colab-cli` non-blockingly; keep it idempotent because reference switches and undo/accept flows call it repeatedly |

## Decoupled Client/Server and Project Storage (`cmd/aperture-server`, `pkg/server`, `pkg/storage`)

Aperture runs a Minecraft-style decoupled architecture: launching `cmd/aperture` without `-server` boots an in-process local server (`server.StartIntegrated`), while `-server http://host:port` connects to a standalone `cmd/aperture-server`.

| Component | Path | Key Invariants |
| :--- | :--- | :--- |
| Standalone server | `cmd/aperture-server/main.go` | Flags: `-listen` (`:8443`), `-data` (`./aperture-data`), `-dev-users` (`user:pass:role`), `-seed-refs`, `-tls-cert`, `-tls-key` |
| Auth and RBAC | `pkg/server/server.go`, `protocol.go` | PBKDF2-HMAC-SHA256 (`100_000` iterations, 32-byte key); 4 roles: `admin`, `lead`, `engineer`, `viewer` |
| Optimistic Concurrency (OCC) | `pkg/server/server.go` | Mutating endpoints require `base_revision`; stale revisions fail with conflict instead of silently overwriting |
| Project bundles (`.aperture`) | `pkg/storage/storage.go`, `colstore.go`, `export.go` | Content-addressed `AircraftModel` snapshots (`RevisionID`), columnar run artifacts, strict path-traversal rejection on archive I/O |

## Verification Commands

```bash
nix develop --command go test -race -count=1 ./pkg/blueprint/... ./pkg/plm/... ./pkg/allowables/...
nix develop --command go test -race -count=1 ./pkg/evo/... ./pkg/server/... ./pkg/storage/...
```
