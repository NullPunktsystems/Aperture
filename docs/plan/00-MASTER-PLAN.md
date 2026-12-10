# 00 — Aperture Master Engineering Plan & Cross-Team Architecture Index

**Repository**: `github.com/cinderflaer/aperture`  
**Stack**: Go (1.26+ / Nix `pkgs.go`) + Native GPU-Accelerated UI (`gioui.org` v0.10+, zero Electron/webviews) + NixOS `flake.nix` DevShell  
**Mission**: Industrial-grade aerospace engineering IDE, parametric aircraft CAD modeler, multi-fidelity aerodynamics & 6-DOF flight-dynamics simulator, production blueprint/TDP generator (ASME Y14.5-2018 / ISO 10303-242 / MIL-DTL-31000B), and AI-native MCP server.

---

## 1. Specification Index (`docs/plan/01`–`10`)

| Doc | Domain | Primary Packages |
| :--- | :--- | :--- |
| [01-system-architecture.md](01-system-architecture.md) | Monorepo layout, 8-layer acyclic DAG, SI invariants, provenance hashing, CoW `AircraftModel`, coordinate systems, persistence/bulk exports, compute/concurrency, NixOS `flake.nix`, Phases 0–8 roadmap | `pkg/units`, `pkg/math3d`, `pkg/coord`, `pkg/model`, `pkg/storage`, `cmd/aperture-cli` |
| [02-geometry-cad-kernel.md](02-geometry-cad-kernel.md) | Pure-Go OpenVSP-class CAD kernel: NURBS, CST, NACA/SC(2)/supersonic/Selig airfoils, wings/fuselages/inlets/nozzles/stores, control kinematics, wingbox & free-surface fuel CG, VLM/watertight-3D/Mach-plane meshers, exact trimmed NURBS B-Rep & PMI/clash hooks | `pkg/geom/{airfoil,nurbs,component,control,layout,mesh,io}` |
| [03-aerodynamics-solvers.md](03-aerodynamics-solvers.md) | ISA 1976 & MIL-HDBK-310 atmosphere, Dryden/von Kármán turbulence, L0 DATCOM, L1 XFoil-class 2D viscous airfoil, L2 VLM + Trefftz + viscous strip coupling, L3 3D source-doublet panel, transonic/supersonic/Eminton-Lord area rule/Polhamus vortex lift, L4 SU2/OpenFOAM CFD bridge, zero-alloc `AeroDB` & Kriging surrogates | `pkg/atmo`, `pkg/aero/{l0,l1,l2,l3,highspeed,cfd,db,surrogate,linalg}`, `internal/cfd/{su2,openfoam}` |
| [04-propulsion-structures-systems.md](04-propulsion-structures-systems.md) | SAE ARP755A Station `0..9` variable-$\gamma$ Brayton cycle (turbojet/turbofan+AB/turboprop), supersonic inlets/nozzles/TVC, BEMT prop, electric/rocket, mass/inertia/fuel-burn CG, FAR/MIL V-n envelopes, wingbox/composite/fastener sizing (`StructuralSizingResult`), $p$-$k$ flutter, actuators & landing gear | `pkg/prop`, `pkg/mass`, `pkg/structures`, `pkg/systems` |
| [05-flight-dynamics-control-mission.md](05-flight-dynamics-control-mission.md) | Rotating WGS-84 6-DOF EOM (Body FRD + Hamilton quaternions, `<50 µs` step), LM/Newton trim, 12-state `(A,B,C,D)` linearization & eigenmodes, MIL-STD-1797A HQ, compiled zero-alloc `FCSGraph` FBW/LQR/NDI/INDI, mission segments, fighter $P_s$ E-M envelopes, lock-free `TelemetryRing` & Monte Carlo | `pkg/flight`, `pkg/fcs`, `pkg/mission`, `pkg/sim` |
| [06-native-ui-ide.md](06-native-ui-ide.md) | Native `gioui.org` v0.10+ desktop IDE (`<4 ms` @ 240 Hz, Wayland/Hyprland fractional scaling), custom docking, 6 engineering modes (CAD, Aero, Prop/Struct, 6-DOF/FBW, Blueprint Studio, AI Co-Engineer), Vulkan 1.3 + deterministic pure-Go `swrast` 3D viewport, headless `pkg/render/plot` charts, live MCP Unix-socket IPC | `pkg/render/{scene,gpu,swrast,colormap,camera,pick,plot}`, `internal/ui/...`, `cmd/aperture` |
| [07-mcp-ai-automation-mdao.md](07-mcp-ai-automation-mdao.md) | Pure-Go MCP `2025-03-26` server (`stdio` + Streamable HTTP), 52 typed engineering tools, `aperture://` resources, Headless & Live IDE Attached Mode (3D ghost-preview + approve/reject undo transactions), pure-Go MDAO (LHS/Sobol, Nelder-Mead, DE/JADE, NSGA-II, Kriging EGO), declarative CLI pipelines | `pkg/mcp`, `pkg/mdao`, `cmd/aperture-mcp` |
| [08-vv-benchmarks-testing.md](08-vv-benchmarks-testing.md) | AIAA G-077-1998 & NASA-STD-7009B V&V suite: exact analytical truth tests, published wind-tunnel/flight-test benchmarks, 4 embedded reference aircraft (C172/Navion, B747-100/CRM, F-16 TP-1538, HALE UAV), fuzzing, headless NixOS visual regression, Blueprint/DFM gates & certification dossier | `pkg/vv`, `pkg/refdata` |
| [09-production-blueprints-tdp.md](09-production-blueprints-tdp.md) | Zero-cleanup shop-floor Production Blueprint & MIL-DTL-31000B TDP engine: ASME Y14.5-2018 GD&T, NURBS HLR, PDF/A-1b + DXF R2018 + SVG, Sheet Sets 1–7, 1:1 CNC flat-pattern nesting, composite ply-books, exact STEP AP242 Ed.3 NURBS B-Rep + PMI, BOM/fastener schedule, 24-rule DFM gate, QIF/DMIS CMM points | `pkg/blueprint/{standards,hlr,layout,vector,sheets,flatpattern,composite,cad,bom,dfm,cmm,tdp}` |
| [10-radar-stealth-military.md](10-radar-stealth-military.md) | Military 4th/5th/6th-gen fighter electromagnetic stealth & radar suite: multilayer RAM transfer-matrix (Salisbury/Jaumann/radome), 3D PO/SBR/PTD RCS solver + per-facet hot-spot overlays, planform edge alignment & S-duct LOS audit, Planck MWIR/LWIR IR & IRST range, airborne AESA fire-control radar & LPI/RWR, Internal Weapons Bay (IWB) ordnance packaging, and BVR First-Look / First-Shot engagement analyzer | `pkg/radar/{ram,rcs,ir,aesa,iwb,engagement,bridge}` |

---

## 2. Locked Cross-Team Interface Matrix

| Contract | Locked Specification |
| :--- | :--- |
| **Go Module & Binaries** | `github.com/cinderflaer/aperture` — `cmd/aperture`, `cmd/aperture-mcp`, `cmd/aperture-cli` (`CGO_ENABLED=0` for CLI & MCP). |
| **Units** | Strict SI internal everywhere (`m`, `kg`, `s`, `rad`, `K`, `Pa`, `N`, `N·m`, `W`, `J`). Conversions strictly at UI/CLI/MCP/I/O edges (`pkg/units`). |
| **Coordinate Frames (`pkg/coord`)** | `CAD`: `+X` aft (FS/STA), `+Y` right (BL), `+Z` up (WL). `Body` (FRD): `+X` fwd, `+Y` right, `+Z` down (`X_cad = X_ref - X_b`, `Y_cad = Y_ref + Y_b`, `Z_cad = Z_ref - Z_b`). `Stab` (`-alpha` about `+Yb`), `Wind` (`+beta` about `+Zs`), `NED` (ZYX Euler $\psi,\theta,\phi$), `ECEF`/`LLA` (WGS-84: $a=6378137.0\;\text{m}$, $f=1/298.257223563$). |
| **Sign Conventions** | $+\alpha$ nose up (`atan2(w,u)`), $+\beta$ wind from right (`asin(v/V)`), $+p/+q/+r$ & $+l/+m/+n$ = roll right / pitch up / yaw right. Controls (NASA/Roskam): `de > 0` TE down (`Cm_de < 0`), `dr > 0` TE left (`Cn_dr < 0`), `da > 0` right TE down / left TE up (`Cl_da < 0`). `Controls [16]float64` indexed by canonical `ControlSlot`. |
| **Immutability & Provenance** | Copy-on-Write `AircraftModel` with `RevisionID = "rev:" + hex(sha256(canonical))`, `ProvenanceHash = "prov:" + hex(sha256(rev, solver, config, atmo, seed))`. Atomic `Command` / `BatchCommand` history. |
| **Schemas** | `aperture.project.v1`, `aperture.aircraft.v1`, `aperture.aerodb.v1`, `aperture.telemetry.v1`, `aperture.provenance.v1`. |
| **3D/2D Viz & IPC** | Flat `[]float32` SoA buffers (`std430` Vulkan compute compatible), `pkg/render.RenderViewport` (Vulkan + pure-Go `swrast`), `pkg/render/plot`, Live IDE IPC via `$XDG_RUNTIME_DIR/aperture/ide-<pid>.sock` NDJSON JSON-RPC 2.0. |
| **Maximum Data & TDP** | Raw bulk export (Parquet-compatible binary, CSV, JSON, MATLAB `.mat`, `.aerodb`, JSBSim, DATCOM) + `pkg/blueprint` consuming `BRepSolid` (`pkg/geom`) & `StructuralSizingResult` (`pkg/mass`). |

---

## 3. Phased Execution Checklist

- [x] **Phase 0**: `flake.nix`, `go.mod`, `pkg/units`, `pkg/math3d`, `pkg/coord`, `pkg/model`, `pkg/storage`, `cmd/aperture-cli` + `pkg/refdata/data/` datasets.
- [x] **Phase 1**: `pkg/geom` (airfoils, NURBS/CST, components, control kinematics, wingbox/fuel CG, VLM/watertight-3D/Mach-plane meshers, B-Rep, CAD I/O).
- [x] **Phase 2**: `pkg/atmo` (ISA 1976, turbulence) + `pkg/aero/{l0,l1,l2,db,linalg}` + `pkg/sim` scheduler.
- [x] **Phase 3**: `pkg/prop`, `pkg/mass`, `pkg/flight` (6-DOF EOM, trim, linearization, eigenmodes) + Ref-1/Ref-2 V&V.
- [x] **Phase 4**: `pkg/render/{scene,gpu,swrast,colormap,camera,pick}`, `pkg/plot`, `internal/ui/...`, `cmd/aperture` (Native Gio IDE, Modes 1–7).
- [x] **Phase 5**: `pkg/aero/{l3,highspeed,surrogate,geombridge}` (3D panel, transonic/supersonic, Eminton-Lord area rule, Polhamus vortex lift).
- [x] **Phase 6**: `pkg/fcs`, `pkg/structures`, `pkg/systems`, `pkg/mission`, `pkg/radar/...` (FBW, V-n, wingbox sizing, flutter, $P_s$ E-M, LO stealth RCS/RAM/IR/AESA/IWB/BVR).
- [x] **Phase 7**: `pkg/mcp` (58 tools), `pkg/mdao`, `pkg/blueprint/...`, `internal/ui/ipc`, `cmd/aperture-mcp` (AI MCP + MDAO + Production Blueprints/TDP).
- [x] **Phase 8**: `pkg/aero/cfd` (SU2/OpenFOAM), full `pkg/vv` AIAA G-077 / NASA-STD-7009B certification suite & `internal/archcheck` DAG gate.
