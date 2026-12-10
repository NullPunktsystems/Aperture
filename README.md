# AeroSym

**Industrial-Grade Aerospace Engineering IDE, Parametric Aircraft CAD Modeler, Multi-Fidelity Aerodynamics & 6-DOF Flight-Dynamics Simulator, Production Blueprint/TDP Engine, and AI-Native MCP Server** — built from scratch in **Go (1.26+)** + **Native UI (`gioui.org` v0.10+, zero Electron/webviews)**.

---

## Core Engineering Pillars

- **Strict SI Internal Units (`pkg/units`)**: Meters, kilograms, seconds, radians, kelvin, pascals, newtons, watts everywhere inside the physics kernel; lossless Aviation/Imperial/SI display conversions strictly at UI, CLI, MCP, and file-I/O edges.
- **Deterministic, Content-Addressed Provenance (`pkg/model`, `pkg/sim`)**: Immutable Copy-on-Write `AircraftModel` snapshots with SHA-256 `RevisionID`, deterministic `ProvenanceHash` caching, explicit PRNG seeding, and atomic branching undo/redo command history.
- **Headless-First Core, Native-First UI**: Every solver, mesher, 6-DOF simulator, 3D software rasterizer (`pkg/render`), 2D scientific plotter (`pkg/plot`), MDAO optimizer (`pkg/mdao`), and blueprint/TDP generator (`pkg/blueprint`) compiles with `CGO_ENABLED=0` and zero UI dependencies.
- **Production-Ready Manufacturing Export (`pkg/blueprint`)**: Generates ASME Y14.5-2018 GD&T multi-sheet PDF/A-1b + DXF R2018 + SVG drawings, exact trimmed NURBS STEP AP242 Ed.3 + semantic PMI, 1:1 CNC flat-pattern nesting, composite ply-books, indented BOM/fastener schedules, 24-rule DFM gating, QIF/DMIS CMM inspection clouds, and SHA-256-signed MIL-DTL-31000B TDP `.zip` bundles.
- **Military Fighter Radar, LO Stealth RCS, IR & BVR Suite (`pkg/radar`)**: Multilayer RAM transfer-matrix (Salisbury/Jaumann/radome), 3D PO/SBR/PTD RCS solver with per-facet hot-spot overlays, planform edge-alignment & S-duct compressor-face LOS audits, Planck MWIR/LWIR IR & IRST range, airborne AESA fire-control radar & LPI/RWR, Internal Weapons Bay (IWB) packaging (AIM-120D/AIM-260/SDB/JDAM/JASSM), and BVR First-Look / First-Shot engagement analysis.
- **AI-First Engineering via MCP (`cmd/aerosym-mcp`, `pkg/mcp`)**: **58 typed engineering tools** over MCP `2025-03-26` (`stdio` & Streamable HTTP/SSE), multimodal 3D/2D PNG inspection, and Live IDE Attached Mode with 3D ghost-diff approve/reject transactions.

---

## System Architecture

```mermaid
flowchart TD
    L0["Layer 0: Foundations<br/>pkg/units · pkg/math3d · pkg/coord"]
    L1["Layer 1: Model, CAD & Atmosphere<br/>pkg/model · pkg/geom/... · pkg/atmo"]
    L2["Layer 2: Multi-Fidelity Physics & Stealth<br/>pkg/aero/{l0,l1,l2,l3,highspeed,db,surrogate,cfd}<br/>pkg/prop · pkg/mass · pkg/structures · pkg/systems · pkg/radar/..."]
    L3["Layer 3: Flight Dynamics, Control & Mission<br/>pkg/flight · pkg/fcs · pkg/mission"]
    L4["Layer 4: Orchestration, Viz, Blueprints & MDAO<br/>pkg/sim · pkg/storage · pkg/mdao<br/>pkg/render/... · pkg/plot · pkg/blueprint/..."]
    L5["Layer 5: Protocols, Reference Data & V&V<br/>pkg/mcp · pkg/refdata · pkg/vv"]
    L6["Layer 6: Native Desktop UI & Executables<br/>internal/ui/... · cmd/aerosym · cmd/aerosym-mcp · cmd/aerosym-cli"]

    L0 --> L1 --> L2 --> L3 --> L4 --> L5 --> L6
```

All architectural invariants (strict acyclic DAG, zero `gioui.org`/`internal/ui` leakage into headless `pkg/`, `cmd/aerosym-mcp`, or `cmd/aerosym-cli`) are enforced programmatically by [`internal/archcheck/dag_test.go`](internal/archcheck/dag_test.go).

---

## Quick Start (`nix develop`)

AeroSym manages Go, `pkg-config`, Wayland, X11/XCB, `libxkbcommon`, Vulkan, OpenGL, and shader toolchains declaratively via [`flake.nix`](flake.nix):

```bash
# Enter the reproducible NixOS/Linux/macOS development shell
nix develop

# Run the entire test suite with the race detector
nix develop --command go test -race -count=1 ./...

# Static pure-Go builds for headless CLI & MCP server (zero CGO)
nix develop --command bash -c 'CGO_ENABLED=0 go build ./cmd/aerosym-cli ./cmd/aerosym-mcp'

# Native GPU-accelerated Gio desktop IDE (Wayland/Hyprland + X11)
nix develop --command go build ./cmd/aerosym
```

---

## Running the Native Desktop IDE (`cmd/aerosym`)

```bash
nix develop --command go run ./cmd/aerosym
```

`cmd/aerosym` opens a native, high-DPI (`165–240 Hz`, `<4 ms` frame budget, `0%` idle CPU) engineering IDE with Precision Dark & Technical Daylight themes, live SI/Aviation/Imperial unit toggling, `[C172] [B747] [F-16] [HALE] [5th-Gen]` preset switcher, and **7 integrated engineering workspaces**:

1. **CAD Modeler** (`Ctrl+1`): Parametric wing/LERX/winglet, fuselage, nacelle, control-surface, and wingbox tree with interactive 3D viewport (MatCap shading, hidden-line wireframe, quad-view, cross-section slicer, `R32_UINT` picking).
2. **Wind Tunnel & Aerodynamics** (`Ctrl+2`): Level 0–3 aero solvers, 2D airfoil polars, 3D VLM/panel $C_p/C_f$ colormaps, streamlines, vortex wake sheets, supersonic Mach cones, and `AeroDB` builder.
3. **Propulsion & Structures** (`Ctrl+3`): SAE ARP755A Station `0..9` Brayton cycle schematic, FAR 23/25 & MIL-A-8861 V-n envelopes, spanwise $V(y)/M(y)/T(y)$ & wingbox stress/MoS, and $p$-$k$ flutter screening.
4. **6-DOF Flight & FBW** (`Ctrl+4`): Real-time rotating WGS-84 6-DOF simulator with vector PFD/HUD, lock-free SPSC telemetry strip charts, `FCSGraph` block-diagram editor, MIL-STD-1797A s-plane & Bode/Nichols margins, and fighter $P_s$ energy-maneuverability doghouse contours.
5. **Blueprint Studio & TDP Inspector** (`Ctrl+5`): Live ASME Y14.5-2018 vector sheet viewer (Sets 1–7), 2D↔3D DFM violation highlighting, radome/RAM callouts, and one-click MIL-DTL-31000B TDP `.zip` export.
6. **AI / MCP Co-Engineer** (`Ctrl+6`): Live Unix-domain socket IPC (`$XDG_RUNTIME_DIR/aerosym/ide-<pid>.sock`) rendering AI-proposed geometry diffs as 3D ghost overlays with atomic Accept/Reject undo checkpoints.
7. **Stealth & Radar Studio** (`Ctrl+7`): Live 360° azimuth dBsm RCS polar, 3D per-facet RCS hot-spot overlay, planform edge-alignment & S-duct LOS audit, MWIR/LWIR IR & IRST range, airborne AESA fire-control detection & BVR First-Look vs threat comparison, and Internal Weapons Bay (IWB) ordnance packaging.

---

## Configuring the AI-Native MCP Server (`cmd/aerosym-mcp`)

AeroSym ships a pure-Go MCP `2025-03-26` server exposing **58 typed engineering tools** (including `stealth_rcs_sweep`, `stealth_planform_audit`, `stealth_ir_signature`, `radar_aesa_configure`, `radar_detection_envelope`, and `radar_bvr_engagement`), `aerosym://` resources, and 5 industrial aerospace prompts over both `stdio` and Streamable HTTP/SSE.

### Claude Desktop / Cursor / Antigravity / MCP Client (`stdio`)

```json
{
  "mcpServers": {
    "aerosym": {
      "command": "/path/to/aerosym-mcp",
      "args": ["--stdio", "--project", "/path/to/aircraft.aerosym"]
    }
  }
}
```

### Streamable HTTP & Live IDE Attached Mode

```bash
# Headless Streamable HTTP/SSE server
./aerosym-mcp --http 127.0.0.1:8765 --project ./my-aircraft.aerosym

# Attach directly to a running Native IDE window for 3D ghost-diff proposals
./aerosym-mcp --stdio --attach-ide
```

---

## Headless Batch & CI CLI (`cmd/aerosym-cli`)

```bash
aerosym-cli version                                  # Print CLI and Go runtime version
aerosym-cli validate <project-or-aircraft.json>      # Verify schema & SHA-256 RevisionID
aerosym-cli info <project-or-aircraft.json>          # Display metrics & component summary
aerosym-cli aero ...                                 # Run L0/L1/L2/L3/High-Speed sweeps & AeroDB
aerosym-cli trim ...                                 # Solve 6-DOF trim & 12-state eigenmodes
aerosym-cli mission ...                              # Run mission profile & Ps E-M envelopes
aerosym-cli radar --ref=5thgen|f16 --band=X          # Run PO/SBR/PTD RCS, IR, AESA & BVR engagement analysis
aerosym-cli render ...                               # Headless deterministic 3D PNG viewport export
aerosym-cli blueprint ...                            # Validate 24-rule DFM & export PDF/A-1b/DXF/STEP
aerosym-cli tdp ...                                  # Generate SHA-256-signed MIL-DTL-31000B TDP .zip
aerosym-cli optimize ...                             # Run MDAO (NSGA-II, Kriging EGO, LHS/Sobol)
aerosym-cli export ...                               # Bulk export (CSV, JSON, MATLAB .mat, JSBSim, DATCOM)
aerosym-cli vv ...                                   # Run AIAA G-077 / NASA-STD-7009B V&V certification dossier
```

---

## Production Blueprint & MIL-DTL-31000B TDP Engine (`pkg/blueprint`)

Every validated aircraft revision can be compiled directly into a deterministic, SHA-256-signed **MIL-DTL-31000B Technical Data Package (`.zip`)** containing:
- **7 Production Drawing Sets** (ISO A0–A3 / ANSI C–E, ASME Y14.5-2018 GD&T, HLR) in **PDF/A-1b**, **DXF AC1032 (R2018)**, and **SVG 1.1**: General Arrangement, Master Lofting/OML Tables, Primary Wingbox/Fuselage Structure, 1:1 CNC Flat-Patterns, Composite Ply-Book, Kinematics/ICDs, and Systems/Harness Routing.
- **Exact Trimmed NURBS B-Rep CAD**: **STEP AP242 Ed.3** with embedded semantic PMI, **IGES 5.3**, **OpenVSP `.vsp3`**, and **STL/3MF** with an automated Wind-Tunnel Sting-Mount Cavity Generator.
- **Shop-Floor Manufacturing & QA**: Indented multi-level BOM, load-driven AN/MS/NAS/Hi-Lok fastener schedule, **24-rule DFM release gate (`DFM-001..024`)**, and **QIF 3.0 / DMIS 5.3 / CSV** CMM inspection point clouds.

---

## Verification & Validation (V&V) Benchmarks (`pkg/refdata`, `pkg/vv`)

AeroSym ships **4 built-in validated reference aircraft** and published analytical/wind-tunnel truth benchmarks aligned with **AIAA G-077-1998** and **NASA-STD-7009B**:

| Reference Vehicle | Discipline Benchmark | Key Verified Targets |
| :--- | :--- | :--- |
| **Ref-1: Cessna 172 / Navion** | General Aviation (Roskam / Nelson) | Static/dynamic stability derivatives, short-period/phugoid/Dutch-roll eigenmodes, MDAO wing optimization smoke test |
| **Ref-2: Boeing 747-100 / NASA CRM** | Transonic Airliner (NASA CR-2144) | Transonic drag polar, high-BPR turbofan deck (CFM56-class), full longitudinal & lateral-directional eigenmodes |
| **Ref-3: F-16 Fighting Falcon** | Supersonic Fighter (NASA TP-1538) | Relaxed static stability, Polhamus vortex lift, LQR/FBW stabilization, low-BPR AB turbofan (F100-class), $P_s$ E-M envelopes |
| **Ref-4: Tactical HALE UAV** | High-Aspect-Ratio / Aeroelasticity | Low-$Re$ viscous airfoils, wingbox structural sizing, Goland wing $p$-$k$ flutter & divergence screening |
| **Ref-5: 5th-Gen Stealth Fighter** | Military LO Stealth / AESA / BVR (`pkg/radar/bridge`) | Diamond aligned planform (100/100 alignment), canted twin tails, S-duct, 4× AIM-120D IWB, `-58.65 dBsm` frontal X-band RCS (`57.52 dB` below F-16), `+208.3 km` (`3.65×`) BVR First-Look advantage |

Additional analytical truth gates include: 9-checkpoint ISA 1976 (`<1e-5`), thin-airfoil $2\pi$, Prandtl elliptic wing ($e \approx 1.000$), exact oblique shock & Prandtl-Meyer (`<1e-10`), exact Sears-Haack $A(x)$ (`<1e-3`) & Eminton-Lord wave drag $D_w/q$ (`0.0003%`), PEC 1 m² plate PO (`0.0000%`), PEC sphere PO (`0.16%`), 90° dihedral SBR (`32.40` vs `32.42 dBsm`), Salisbury RAM null (`<-40 dB`), closed-form Radar Range Equation (`0.000e+00`), Planck blackbody integral (`0.014%`), Poinsot 6-DOF energy/angular-momentum conservation (`<1e-10`), quaternion norm drift (`<1e-12`), zero-alloc `AeroDB.Lookup` (`~73 ns/op`), and bit-exact deterministic software rendering & TDP SHA-256 hashes.

---

## Master Engineering Plan (`docs/plan/`)

- [00 — Master Engineering Plan & Cross-Team Interface Index](docs/plan/00-MASTER-PLAN.md)
- [01 — System Architecture, Coordinate Systems, Persistence, Nix Flake & Roadmap](docs/plan/01-system-architecture.md)
- [02 — Parametric Geometry & CAD Kernel (`pkg/geom`)](docs/plan/02-geometry-cad-kernel.md)
- [03 — Atmosphere & Multi-Fidelity Aerodynamics Solvers (`pkg/atmo`, `pkg/aero`)](docs/plan/03-aerodynamics-solvers.md)
- [04 — Propulsion, Mass/Inertia, Structures & Systems (`pkg/prop`, `pkg/mass`, `pkg/structures`, `pkg/systems`)](docs/plan/04-propulsion-structures-systems.md)
- [05 — 6-DOF Flight Dynamics, FCS/FBW, Mission & E-M (`pkg/flight`, `pkg/fcs`, `pkg/mission`, `pkg/sim`)](docs/plan/05-flight-dynamics-control-mission.md)
- [06 — Native Gio Desktop IDE, 3D Renderer & 2D Plotting (`pkg/render`, `pkg/plot`, `internal/ui`)](docs/plan/06-native-ui-ide.md)
- [07 — AI-Native MCP Server, Live IPC, MDAO & CLI (`pkg/mcp`, `pkg/mdao`, `cmd/aerosym-mcp`)](docs/plan/07-mcp-ai-automation-mdao.md)
- [08 — Verification, Validation, Aerospace Benchmarks & QA (`pkg/refdata`, `pkg/vv`)](docs/plan/08-vv-benchmarks-testing.md)
- [09 — Production Blueprints, STEP AP242+PMI, DFM & MIL-DTL-31000B TDP (`pkg/blueprint`)](docs/plan/09-production-blueprints-tdp.md)
- [10 — Military Radar, LO Stealth RCS, RAM, IR, AESA, IWB & BVR Engagement (`pkg/radar`)](docs/plan/10-radar-stealth-military.md)
