---
name: aperture-blueprints-evo-server
description: Use when editing Aperture MIL-DTL-31000B blueprint/CAD exporters, GPU/Colab wing evolution and neural surrogates, encrypted .aperture vaults, Linux RAM guards, or client/server VCS and RBAC.
---

# Aperture Blueprints, GPU Evolution, and Client/Server

## Production Blueprints, CAD Export, and PLM (`pkg/blueprint`, `pkg/plm`, `pkg/allowables`)

| Package | Responsibility |
| :--- | :--- |
| `pkg/blueprint/cad/` | STEP AP242 (`step_ap242.go`) and IGES/DXF/SVG exporters (`exporters.go`). IGES global section uses exact Hollerith string `8HAperture` (length prefix MUST match character count); IGES, STEP, and DXF writers escape control characters and format delimiters on metadata/entity strings |
| `pkg/blueprint/sheets/`, `bridge/`, `layout/`, `hlr/`, `vector/`, `standards/` | Full-sheet ASME Y14.5-2018 / ISO 128-24 / ISO 128-50 / ISO 1302 / AWS A2.4 / MIL-DTL-31000B multi-view General Arrangement (`sheets.go`: clean external Top/Port/Front/Aft views with zero internal wireframe bleed-through, strict 4-tier line-weight hierarchy `OML_VISIBLE 0.70mm`, `SECTION_CUT 0.65mm`, `IML_VISIBLE 0.42mm`, `HIDDEN 0.24mm` dashed, `DIM_GDT 0.15mm`, `CENTERLINE/HATCH 0.14mm`, unbroken above-the-line ISO 129-1 / GB/T 4458.4 dimensions with 15° `3:1` filled arrowheads, exact feature-anchored non-crossing leaders with alloy/finish callouts, ISO 1302 `Ra 1.6` / `Ra 0.8` surface-finish checkmarks, AWS A2.4 `EBW` / `FILLET` weld symbols, true multi-body cross-sections `1-1..6-6` with distinct material-specific ISO 128-50 annular hatching and asymmetric internal systems routing, engineering-grade wing airfoil sections `A-A..C-C` with true `t/c`, chord line, dashed mean camber line, `INC` angle, 22%/68% spars & GD&T profile FCF, Datums `A`/`B`/`C` + ASME Y14.5 vector GD&T Feature Control Frames, CG + Neutral Point `NP`, Top-Level Bill of Materials above Title Block + Principal Specifications & Manufacturing Notes + 3-row top-right Revision History Block `REV A/B/C` + Sign-Off & Approval Block with vector blue fountain-pen calligraphic signatures on `LayerSignatureInk` and red QA release stamp chop on `LayerApprovalStamp`, and clickable `PartHitRegions`), **3D-to-2D Spatial-Grid HLR & Planar Section Slicer** (`hlr/mesh_project.go`: `ExtractFeatureEdges` keeping only silhouette, boundary, and `>=30°` hard crease edges; `ProjectMeshHLR` `32×32` grid Möller-Trumbore visibility; `SliceMeshPlaneX` closed `(Y, Z)` loop slicer), **ISO 128 / ASME Y14.5 Per-Part Blueprints** (`sheets/part_plans.go`: every hardware item projects its real `pkg/render/scene` 3D CAD mesh into aligned Side/Top/Front ortho + visible-only Isometric 3D + material-specific ISO 128-50 hatched `SECTION A-A` (`7050-T7451 AL` 45°, `Ti-6Al-4V` paired double-45°, `IM7/8552 CFRP` ±45° crosshatch, `Inconel 718` alt-dash, `Quartz` stipple), asymmetric bulkhead systems routing on Page 2, `Ra` surface-finish & weld symbols, `3:1` arrowheads, 90°-elbow cutting planes, Datum `A`/`B`, GD&T FCFs, and mechanism overlays; dense-scale `buildSystemsPlumbingSheet` with full airframe OML, exterior callout balloons, thermal plumes, and 3 bordered ISO tables; physics-driven `BuildAeroLoadsSheet` (`sheets/aero_loads_sheet.go`: 4-panel A1 sheet with Eminton-Lord/Sears-Haack Area Rule, Mach 2.0 `ShockExpansion2DProfile` `Cp(x/c)`, `EvaluateTransonic` `V-n` buffet envelope, and `ComputeLoadDrivenRibEtas` bending-moment/shear + non-uniform wing rib spacing wired into `buildWingPartSheet`); `CountTextOverlaps() == 0`), lossless **10x user-space** layered SVG (`pkg/blueprint/vector/svg.go`: `viewBox="0 0 8410 5940"` on A1, condensed technical plotter typography `font-stretch="condensed"`), plus deterministic offline `bridge.ExportInteractiveBlueprintZip` (`index.html` native-vector zoom/pan compatible with 1x & 10x `viewBox`, per-part `metric_label`, `parts_index.json`, `parts_list.csv`, and `blueprints/*.svg`) |
| `pkg/blueprint/bom/`, `dfm/`, `flatpattern/`, `composite/`, `cmm/` | Indented Bills of Materials (CSV/JSON), DFM release gate checks with fail-closed `NaN`/`Inf` guards, Physical Buildability Gate (`dfm.EvaluateBuildability`, `BG-1..BG-8`), 1:1 CNC flat patterns, composite ply-books, CMM inspection points |
| `pkg/blueprint/tdp/` | SHA-256-signed Technical Data Package `.zip` archive assembly with Zip-Slip path validation |
| `pkg/plm/`, `pkg/allowables/` | Requirements verification (`VerifyRequirementsAtRevision` flags suspect links when `RevisionID` drifts from baseline), Engineering Change Notices (`ecn.go`), material allowables |

**Physical Buildability Gate (`BG-1..BG-8` in `pkg/blueprint/dfm/`):**
- `BG-1` (`BUILD-GEOM-001`): rejects out-of-order fuselage `StationX` axial sequences.
- `BG-2` (`BUILD-GEOM-001`): rejects extreme wing sweep (`>= 85°`).
- `BG-3` (`BUILD-GEOM-004`): rejects duplicate overlapping main wings.
- `BG-4` (`BUILD-AERO-003`): rejects zero total aircraft mass (accepting positive mass from placed hardware items).
- `BG-5` (`BUILD-CONN-001`): verifies true 3D strip attachment (`>= 40%` root-chord coverage), rejecting floating stabilizers inside a swept wing AABB while accepting symmetric twin-tail `-Y` attachments.
- `BG-6`: scales minimum root spar depth to span so small tactical UAVs (for example `1.8m` span with `21.6mm` root spar) pass without false blockers.
- `BG-7` (`BUILD-GEOM-002`): defaults unrecognized custom airfoil names to a safe thickness-to-chord ratio while still flagging thin recognized NACA profiles (for example `NACA 0001`).
- `BG-8`: accepts wing-mounted V-tails and unpowered gliders without spurious propulsion or connectivity blockers.
- `BUILD-GEOM-005`: rejects unsealed `OpenLoop` fuselage cutouts (cheek/sill openings not sealed by a canopy within width/sill tolerances), floating/sunk cockpit canopies outside `[-0.35m, +0.10m]` of the primary fuselage spine, and collapsed interior fuselage stations (`<= 5mm`, `ContourYZ`-aware).
- **Propulsion, Fuel, Weapons & Systems Realism Rules (`BUILD-PROP-001..004`, `BUILD-FUEL-001`, `BUILD-SYS-002`, `BUILD-HW-004`):** Audit engine intake/exhaust ducting and MIL-E-5008B breathing clearance, fuel tank-to-engine plumbing connectivity, required flight-control/avionics subsystems against `pkg/hardware/plumbing.go`, and advisory `BUILD-HW-004` warnings when external weapons/pods/drop-tanks float `> 0.14m` below wing/fuselage OML without a supporting pylon/rail/rack (`wing_pylon_launcher`, `lau128_rail`, `bru61_rack`) within `0.35m`.

**Common mistake:** Changing the IGES producer string without updating its Hollerith byte count (`8HAperture`) corrupts downstream CAD parsers.

## GPU/Colab Wing Evolution and Surrogates (`pkg/evo`, `cmd/aperture-datagen`)

| Path | Responsibility |
| :--- | :--- |
| `pkg/evo/engine.go`, `types.go`, `map_elites.go` | Multi-objective NSGA-II part evolution including `PartWingPlanform` (sweep propagation across wing geometry) and `PartFullAircraft` (11-gene full-aircraft co-evolution: sweep `-35..+55°`, span, taper, t/c, tail area/arm, V-tail cant, fineness, OPR/BPR, CG fraction), Hybrid Differentiable MAP-Elites + Active Learning (`RunMAPElites`: 6×6 behavioral niche archive across Speed/Efficiency vs Stealth/Agility with named archetype champions, analytical gradient refinement, and epistemic `σ` exact-physics verification), `verifyBestWithRealPhysics` gate, and atomic undo/redo candidate application |
| `pkg/evo/neural/`, `pkg/evo/neural/weights/` | Pure-Go (`CGO_ENABLED=0`) Pre-Norm ResNet-MLP & MLP Deep Ensembles with exact analytical input backpropagation (`ForwardWithGrad`, `ScalarGrad` across LayerNorm, SiLU/GELU/ReLU/Tanh, residual skips, and z-score normalization), auto-embedded `//go:embed weights/*.json.gz` checkpoints (`airfoil_surrogate_v1.json.gz`, `fighter_wing_surrogate_v1.json.gz`, plus drop-in `*_v1.json.gz`), and thread-safe typed multi-physics AI suite registry (`suite.go`: `PredictStealthRCS`, `PredictPropulsionCycle`, `SynthesizeFBWGains`, `PredictStructuresFlutter`, `GenerateInverseAirframe`, `LoadedSuiteStatus`) |
| `pkg/evo/colab/client.go`, `scripts/colab_train_ai_suite.py` | Safe non-interactive wrapper for `google-colab-cli` (`ValidateSessionName` rejects flag injection) plus PyTorch H100/A100/L4 multi-seed ResNet-MLP ensemble trainer exporting `<1e-5`-parity `*_v1.json.gz` checkpoints and gradient parity fixtures |
| `pkg/evo/topology/`, `compute/`, `datagen/` | Rib topology optimization, local GPU probe, parallel Latin Hypercube exact-physics dataset generators (`datagen.go`, `multi_physics.go`) |
| `cmd/aperture-datagen/` | Standalone CLI (`--task=airfoil|fighter_wing|stealth_rcs|propulsion_cycle|fbw_autotuner|structures_flutter|inverse_designer`, `--samples`, `--seed`, `--workers`, `--format=csv|jsonl`, `--out`) |
| `internal/ui/app/evo_compete.go` | `Controller.InitEvoDefaults()` initializes Mode 8 defaults and probes local GPU and `colab-cli` non-blockingly; keep it idempotent because reference switches and undo/accept flows call it repeatedly |

## Decoupled Client/Server and Project Storage (`cmd/aperture-server`, `pkg/server`, `pkg/storage`)

Aperture runs a Minecraft-style decoupled architecture: launching `cmd/aperture` without `-server` boots an in-process local server (`server.StartIntegrated`), while `-server http://host:port` connects to a standalone `cmd/aperture-server`.

| Component | Path | Key Invariants |
| :--- | :--- | :--- |
| Standalone server | `cmd/aperture-server/main.go` | Flags: `-listen` (`:8443`), `-data` (`./aperture-data`), `-dev-users` (`user:pass:role`), `-seed-refs`, `-tls-cert`, `-tls-key` |
| Auth and RBAC | `pkg/server/server.go`, `protocol.go` | PBKDF2-HMAC-SHA256 (`100_000` iterations, 32-byte key); 4 roles: `admin`, `lead`, `engineer`, `viewer` |
| Optimistic Concurrency (OCC) | `pkg/server/server.go` | Mutating endpoints require `base_revision`; stale revisions fail with conflict instead of silently overwriting |
| Project bundles (`.aperture`) | `pkg/storage/storage.go`, `colstore.go`, `export.go` | Content-addressed `AircraftModel` snapshots (`RevisionID`), columnar run artifacts, strict path-traversal rejection on archive I/O |
| Encrypted `.aperture` vault | `pkg/storage/vault.go` | Zero-knowledge pattern-free vault: `APTVLT01` 64-byte AAD-authenticated header, AES-256-GCM, 600,000-iteration PBKDF2-HMAC-SHA512 floor (`VaultMinIterations = 600_000`, max `10_000_000`), HKDF-SHA512, fresh 32-byte salt and 12-byte nonce per save, no pre-encryption compression, power-of-two CSPRNG bucket padding (`64 KiB` to `64 MiB`), `ErrVaultLocked` on plaintext loaders, atomic `0600` writes |
| Linux RAM guard | `pkg/storage/memguard_linux.go` | `HardenProcessMemory()` sets `PR_SET_DUMPABLE=0` and `RLIMIT_CORE=0`; `SecretBuf` stores secrets in off-heap anonymous `mmap` pages with `mlock`, `MADV_DONTDUMP`, `MADV_WIPEONFORK`, and `PROT_NONE` at rest |

## Git-Style Multi-Worker VCS and Blind Vault DAG (`pkg/server`)

Implemented across `pkg/server/{vault,vcs,merge,vault_vcs,client}.go`:

- **Project VCS:** SHA-256 Commit DAG with named branches (`main` protected from deletion) exposed on `/api/v1/projects/{id}/commits`, `/api/v1/projects/{id}/commits/{commit_id}`, `/api/v1/projects/{id}/branches`, `/api/v1/projects/{id}/branches/{branch...}`, `/api/v1/projects/{id}/diff`, and `/api/v1/projects/{id}/merge`. Divergent edits run automatic 3-way structural JSON/component merge (`Merge3Way` in `pkg/server/merge.go`) into 2-parent merge commits; overlapping field edits return `409 Conflict` with structured conflict paths for explicit resolution.
- **Blind Vault Endpoints & Encrypted DAG:** Stores opaque encrypted commit blobs under `<DataDir>/vaults/<id>.commits/`. Access control enforces `OwnerID` plus owner-managed `PUT /api/v1/vaults/{id}/collaborators` and returns `404` for non-members. Exposes `GET`/`POST /api/v1/vaults`, `GET`/`PUT`/`DELETE /api/v1/vaults/{id}`, `GET /api/v1/vaults/{id}/branches`, and `GET`/`POST /api/v1/vaults/{id}/commits`.
- **Zero-Knowledge Auto-Merge (`Client.PushEncryptedVaultWithAutoMerge`):** On branch divergence, the client fetches the encrypted LCA and remote head, decrypts both in local RAM using `SecretBuf`, runs `Merge3Way`, re-seals with fresh salt/nonce/padding, and pushes a 2-parent encrypted merge commit with zero server plaintext exposure.
- **DoS Quotas (`pkg/server/server.go`, `pkg/server/vault.go`):** Configurable caps default to `MaxVaultsPerUser = 64`, `MaxTotalVaultBytes = 512 MiB`, `MaxCommitsPerVault = 256`, `MaxCommitsPerProject = 1000`, and a `96 MiB` HTTP request body cap on encrypted vault uploads.

## Verification Commands

```bash
nix develop --command go test -race -count=1 ./pkg/blueprint/... ./pkg/plm/... ./pkg/allowables/...
nix develop --command go test -race -count=1 ./pkg/evo/... ./pkg/server/... ./pkg/storage/...
```
