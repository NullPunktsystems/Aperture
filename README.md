<div align="center">

<img src="assets/icon/icon.png" alt="Nullpunkt Aperture Icon" width="128" height="128" />

# Nullpunkt Aperture

<!-- LOC:START -->
> **Codebase:** 326,247 lines of code (301,280 Go · 19,707 JSON · 3,483 Python · 1,777 Other) across 1,094 source files
<!-- LOC:END -->

**Local-first native Go + Vulkan parametric aerospace CAD, multi-fidelity physics, 6-DOF flight dynamics, and ASME Y14.5 / ISO 128 engineering TDP IDE.**

Native Linux x86_64 Wayland/Vulkan 4x MSAA (zero Electron, automatic 422.8 FPS CPU `swrast` fallback) · **6-workspace layout** (`Design`, `Studio`, `Simulate`, `Flight`, `Optimize`, `Release`) · **326** verified aerospace materials · **12** embedded local CPU neural models · **104** commercial MCP tools · **29** Lean 4 formal proofs (`0 sorry`) · Hybrid PQC (`ML-KEM-768+X25519` vaults, `Ed25519+ML-DSA-65` `.nplic`)

<br />

<img src="docs/images/hero_dark_vulkan.png" alt="Nullpunkt Aperture native Vulkan 4x MSAA PBR 3D CAD workspace" width="100%" />

</div>

---

## Quickstart & Install

### Standalone Linux Binary

Aperture ships as a single native binary (`~47 MB`, zero installer, zero cloud sync, zero license daemon).

1. **System libraries (Debian / Ubuntu):** Ensure Vulkan 1.x drivers (or use automatic CPU `swrast` fallback) and the XKB X11 runtime library are installed:
   ```bash
   sudo apt install libxkbcommon-x11-0
   ```
2. **Launch the desktop IDE (262.2 ms OS cold start):**
   ```bash
   chmod +x aperture && ./aperture
   ```
3. **Offline `.nplic` activation (optional air-gapped mode):**
   ```bash
   ./aperture --license ~/.config/nullpunkt/license.nplic
   ```

### Build from Source (Nix DevShell)

Aperture pins Go, Vulkan, GLSL, and Wayland/X11 toolchains via `flake.nix`:

```bash
# Enter the pinned Nix devShell
nix develop

# Launch the native Vulkan desktop IDE on a blank canvas
go run ./cmd/aperture -ref=blank

# Or build pure-Go headless CLI / MCP / Server binaries (CGO_ENABLED=0)
CGO_ENABLED=0 go build ./cmd/aperture-cli ./cmd/aperture-mcp ./cmd/aperture-server
```

---

## Blank-Canvas Guide: 2 m UAV & Sounding Rocket

Aperture organizes every stage across six focused workspaces: **Design**, **Studio**, **Simulate**, **Flight**, **Optimize**, and **Release**.

### 1. Build a 2 m Civilian UAV from Blank Canvas

1. **Design (Direct 3D CAD):** Launch with `-ref=blank` (or pick **Blank Canvas** on the Start Screen). Pull the 3D Front and Rear fuselage end-handles to extrude cosine-tapered NURBS stations, add a 2 m span main wing using a Selig `.dat` airfoil, and mirror the empennage with Live Symmetry (`M`). Press `F` on any part for Part Focus Isolation with studio ghost glass.
2. **Simulate (Multi-Surface VLM & BEMT Propulsion):** Run multi-surface Vortex Lattice Method (VLM) lift and drag polars (verified within 3.6% of MIT AVL 3.40b), size electric or piston propulsion with Blade Element Momentum Theory (BEMT), and balance discrete internal payload/battery masses against the real-time CG vs. NP static margin readout.
3. **Flight (6-DOF Test-Flight HUD):** Switch to **Flight** (`FLY`) to verify trim, stability derivatives, and RK4 6-DOF nonlinear maneuvers with the live artificial horizon, pitch ladder, airspeed/altitude tapes, and coupled 28V electrical / fuel / hydraulic systems.
4. **Release (STEP AP242, CNC DXF & ASME Y14.5 TDP):** Export FreeCAD/OCCT and Xometry Europe STEP-DFM verified watertight **STEP AP242** (`0` free edges), **1:1 mm CNC/laser DXF** wing ribs and fuselage bulkheads, **IGES 5.3**, **3MF**, **glTF 2.0**, and zoomable **ASME Y14.5 / ISO 128** vector drawings.

### 2. Build a Sounding Rocket from Blank Canvas

1. **Design:** Loft an axisymmetric nosecone and airframe tube on a blank canvas and attach a radial 3- or 4-fold fin set.
2. **Simulate:** Evaluate **Barrowman Center of Pressure (CP)** alongside **wet and dry caliber static margins** across motor burn using discrete motor propellant and payload mass budgets.
3. **Release:** Export watertight STEP AP242 airframe/fin solids, 1:1 mm laser-cut fin/centering-ring DXF profiles, and dimensioned ASME Y14.5 drawings.

---

## Core Capabilities

- **Direct 3D Parametric CAD & Studio (`Design` / `Studio`):** Draggable 3D fuselage rounding end-handles and station centerline nodes, multi-segment wing handles, CAD Mirror (`M`), `SHADED | EDGES | WIRE | X-Ray` modes, Part Focus (`F`), hardware PBR, opt-in local GPU Path Tracing, and Blender Cycles Studio export.
- **Multi-Fidelity Aerodynamics, Rocketry & Propulsion (`Simulate`):** Multi-surface VLM (MIT AVL 3.40b verified), 3D panel and compressible Euler solvers, Barrowman rocket CP & wet/dry caliber static margin, electric/piston BEMT and rocket thrust curves, and 326 verified aerospace materials (MatML 3.1, `.FCMat`, CSV, JSON).
- **Interactive Cockpit, Vehicle Systems & 6-DOF (`Flight`):** Guarded cockpit switches, 28V dual-battery electrical buses with 10 I2t circuit breakers, 3-tank fuel crossfeed, 3,000 psi hydraulic piping, 19-joint articulated 3D kinematics, and RK4 6-DOF flight dynamics.
- **Evolution & Offline AI (`Optimize`):** NSGA-II Pareto and Differentiable MAP-Elites optimization, SIMP topology optimization, and 12 embedded local CPU neural models (7 physics surrogates + 5 airframe design assistants).
- **Manufacturing, Security & Automation (`Release` / CLI / MCP):** Xometry Europe STEP-DFM & OCCT verified watertight STEP AP242, 33-sheet ASME Y14.5 / ISO 128 vector TDP, 1:1 mm CNC nesting/DXF, Hybrid PQC encrypted `.aperture` vaults (`ML-KEM-768+X25519` + `AES-256-GCM`), `Ed25519+ML-DSA-65` offline `.nplic` licenses, `aperture-server` Git-style Hardware VCS, **104 commercial MCP tools** (`aperture-mcp`), sandboxed user plugins (`--plugins`), and headless `aperture-cli`.

---

## Verified Wave-12 Benchmarks

Measured uncontended on **AMD Ryzen 5 7600** (6C/12T), **AMD Radeon RX 9060 XT** (RADV Vulkan), and **30 GiB RAM** running Linux x86_64:

| Workload | Wave-12 Result | Notes |
| :--- | ---: | :--- |
| 1080p Vulkan 4x MSAA Live Orbit | **854.2 FPS** (`1.17 ms`) | `0 B/op`, `83.6 MB` VRAM |
| 4K@2x Vulkan 4x MSAA Live Orbit | **250.0 FPS** (`4.00 ms`) | `0 B/op`, `296.6 MB` VRAM |
| 1080p CPU `swrast` Fallback Orbit | **422.8 FPS** (`2.37 ms`) | `0` allocs/op, zero GPU required |
| OS Process Cold Start | **262.2 ms** | Full desktop binary launch |
| Watertight STEP AP242 Export (Nara-X1) | **17.16 ms** | `0` free edges, Xometry Europe STEP-DFM & OCCT verified |
| 2D CNC Sheet Nesting (Nara-X1) | **104.0 ms** | `66.0 ms` on 2 m UAV |
| ONERA M6 Multi-Surface VLM | **0.25 ms** | `<= 3.6%` delta vs. MIT AVL 3.40b |
| MAP-Elites Optimization (All Cores) | **36.55 ms** | Parallel quality-diversity search |
| Cycles Studio 1080p Render (All Cores) | **31.04 ms** | `153.8 MB` HWM |
| Idle CPU Footprint | **0.02%** | `0` wakeups, `119.6-136.8 MB` RSS |
| Formal Verification | **29 Lean 4 proofs** | `0 sorry`, `0` custom axioms |

---

## Included Binaries & Civilian Presets

```bash
# Headless batch CLI (VLM sweeps, Barrowman stability, clash checks, STEP/DXF/TDP)
aperture-cli --help

# Commercial MCP server (104 tools; add --attach-ide for live 3D IPC)
aperture-mcp --stdio --attach-ide

# Self-hosted team server (Hybrid PQC encrypted vaults & Git-style VCS)
aperture-server
```

| Preset | Flag | Description |
| :--- | :--- | :--- |
| **Blank Canvas** | `-ref=blank` | Empty hangar floor for building a 2 m UAV, glider, or sounding rocket from scratch. |
| **Cessna 172** | `-ref=c172` | High-wing single-engine general aviation reference aircraft. |
| **Boeing 747** | `-ref=b747` | Four-engine widebody transonic transport reference for sweep and cruise studies. |
| **HALE UAV** | `-ref=hale` | High-aspect-ratio long-endurance civilian UAV for range and structural studies. |
| **Nara-X1** | `-open examples/nara-x1/nara_x1.aperture` | 17.8 m rhomboid joined-wing experimental reference with 33 ASME Y14.5 / ISO 128 sheets. |

---

## License

Nullpunkt Aperture is licensed under the **Apache License, Version 2.0** (`Apache-2.0`, Copyright 2026 Nullpunkt Systems; see [LICENSE](LICENSE)).
