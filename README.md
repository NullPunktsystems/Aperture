<div align="center">

<img src="assets/icon/icon.png" alt="Aperture Icon" width="128" height="128" />

# Aperture

<!-- LOC:START -->
> **Codebase:** 190,281 lines of code (164,678 Go · 19,288 JSON · 4,539 Python · 1,776 Other) across 698 source files
<!-- LOC:END -->

**Native Go + Vulkan aircraft CAD, aerodynamics, stealth, 6-DOF flight, neural optimization, and ISO blueprint IDE.**

Built in Go with Gio + Hardware Vulkan 4× MSAA (no Electron) · **154** OEM/ATA & open-data hardware parts (**35** embedded Blender 5.1.1 3D models) · **326** aerospace materials · **12** embedded GPU-trained neural models · **112** MCP tools · ASME Y14.5 / ISO 128 SVG blueprints

*Named for AESA radar arrays and the curved framing brackets in the icon.*

<br />

<img src="docs/images/hero_dark_vulkan.png" alt="Nara-X1 rhomboid diamond joined-wing stealth demonstrator in Aperture native Vulkan 4x MSAA PBR 3D viewport" width="100%" />

*Featured example: [`Nara-X1`](examples/nara-x1/) (rhomboid diamond joined-wing supersonic stealth demonstrator, `13,345 kg`, `L/D = 11.47`, `+10.83% MAC`, `T/W = 1.50 AB`, `BUILDABLE 0B/0W`, `CERTIFIABLE 3/3`, 33 ASME Y14.5 / ISO 128 blueprints).*

</div>

---

## Capabilities

### Sculpt airframes in native Vulkan 4× MSAA PBR
Shape multi-section wings, blended LERX strakes, chined or freeform `ContourYZ` fuselages, open-loop cockpit bays, Caret/DSI intakes, canted twin tails, and frameless gold-ITO glass canopies. Wings, canards, tailerons, and V-tails split into physical 3D control surfaces (inboard flaps, outboard ailerons, LE slats, and ruddervators) separated by open hinge slots and bridged by 3D clevis brackets and actuator fairings.

Edit parts in 3D with working Move (`G`), Scale (`S`), and Rotate (`R`) gizmos, Inspector `Roll/Pitch/Yaw` and `Skin Gauge (mm)` sliders, a 2D Cross-Section Loop Editor, **Part Focus (`F`)** isolation, and interior fly-through zoom. Project custom PNG liveries and squadron emblems at native 512×512 per-fragment GPU texture sharpness. Default rendering runs **Hardware Vulkan 4× MSAA PBR** with staggered dual-bevel normal-mapped panel seams and countersunk rivets, a **`SHADED | EDGES | WIRE`** viewport switch (rendering crisp black topological hard edges and grazing silhouette contours without triangulation clutter), **X-Ray Cutaway**, **Live GPU Path Tracing**, and headless **Blender Cycles Studio** export.

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/shaded_with_edges.png" alt="Nara-X1 in Vulkan Shaded with Edges CAD mode showing closed 3D diamond joined-wing truss, black topological hard edges, normal-mapped panel seams, gold emblems, and 18-petal C-D nozzles" width="100%" />
      <p align="center"><em>Shaded with Edges CAD mode: closed 3D diamond joined-wing truss, topological hard edges, staggered panel-gap normal maps, gold emblems, and flush 18-petal C-D nozzles</em></p>
    </td>
    <td width="50%">
      <img src="docs/images/xray_cutaway.png" alt="Nara-X1 X-Ray cutaway showing twin F414 turbofans, DSI S-ducts, AESA radar, ACES II cockpit, M61A2 Vulcan cannon, conformal fuel cells, weapons bay, landing gear, and afterburner plumes" width="100%" />
      <p align="center"><em>X-Ray cutaway on Nara-X1: inspect twin F414-GE-400 turbofans, DSI S-ducts, M61A2 Vulcan cannon, conformal fuel cells, AESA radar, ACES II cockpit, weapons bay, and exhaust plumes</em></p>
    </td>
  </tr>
</table>

### Pack 110 OEM hardware parts backed by 35 Blender 5.1.1 3D models
Install **110 public-data OEM and ATA-chapter parts** inside or under the airframe, rendered with **35 embedded multi-material Blender 5.1.1 `.obj.gz` models** covering every catalog family:

- **Engines and nozzles**: afterburning turbofans (`F119`, `F135`, `EJ200`, `M88-2`, `AL-41F1S`, `RD-33`, `Jumo 004`), 2D stealth wedge TVC, 3D sawtooth TVC, high-bypass commercial turbofans, VTOL 4-nozzle Pegasus, 6-blade turboprops, 6-cylinder boxer piston-props, spike-inlet ramjets, and hollow 18-petal convergent-divergent afterburner nozzles with corrugated flame-liners and V-gutter flameholders.
- **Cockpit, sensors, and armament**: `ACES II` / `Mk.16` ejection seats with holographic HUD and HOTAS, gimbaled `AN/APG-77` AESA radars, 7-pane sapphire `EOTS/IRST` turrets, `M61A2` 20mm 6-barrel Vulcan rotary cannon with 511-round drum, internal weapons bays with `AIM-120D` / `AIM-9X` / `Meteor` / `GBU-39` / `JDAM` / `JASSM`, wingtip `LAU-128` rails, and `AN/ALE-47` countermeasures.
- **Landing gear and airframe systems**: twin-wheel nose gear, fighter main gear, heavy 4-wheel airliner bogies, tailwheel gear, Caret/DSI and pitot intake ducts, conformal fuel cells and braided titanium fuel manifolds, `5,000 PSI` hydraulic reservoirs, Moog EHA servos, dorsal speedbrakes, retractable refueling probes, and arresting tailhooks.

Every placement recalculates built-up mass, center of gravity, inertia, rotated-AABB OML clashes, wall-thickness gauges, intake breathing efficiency, and **3D jet exhaust heatbeam thermal impingement** on downstream structure.

### Audit stealth, radar, and infrared signatures
Sweep a **360° radar cross-section polar** across VHF through Ku bands with PEC, Ferrite, Salisbury, or Jaumann RAM coatings. Project **3D hot-spot reflections** onto the airframe, audit leading- and trailing-edge planform alignment, inspect MWIR/LWIR engine heat signatures, and compare **first-look / first-shot BVR detection ranges** against rival fighters, SAMs, and AWACS.

<p align="center">
  <img src="docs/images/stealth_radar.png" alt="Stealth and Radar Studio on Nara-X1 showing 360-degree RCS polar, edge alignment audit, and BVR detection table" width="100%" />
</p>

### Interactive Cockpit, Vehicle Systems & Coupled 6-DOF Test-Flight
Step into the **Cockpit & Vehicle Systems Studio** to operate a full cold-and-dark twin-engine aircraft plant coupled directly to the 3D Vulkan viewport and 6-DOF flight simulator. Flip guarded master battery and avionics switches, monitor **28V dual-battery / dual-IDG electrical buses** with 10 $I^2 t$ thermal-magnetic circuit breakers, pressurize **3-tank Jet-A1 fuel crossfeed** and **3,000 psi hydraulic piping**, and inject live faults (breaker trips, cable shorts, fuel starvation, or hydraulic loss). Watch flaps, ailerons, LE slats, elevators, canards, twin V-tail ruddervators, landing gear, canopy, and spinning engine fan blades articulate around their exact 3D hinge axes in real time.

Fly designs in **6-DOF** (`FLY`) with live **3-way closed-loop Trace PCB/EWIS co-simulation** (`aperture-harness/v1`, `airframe-env/v1`, `hil-telemetry/v1`), inspecting trimmed attitude, MIL-STD-1797 flying-qualities eigenmodes, Bode stability margins, and live RK4 maneuvers (`Pitch Doublet`, `4g Pull-Up`, `Roll`), or click **AI Auto-FBW Tune** to synthesize Level-1 pitch/roll/yaw PID gains in under a millisecond.

<p align="center">
  <img src="docs/images/live_fly_mode.png" alt="Flight Dynamics Studio on Nara-X1 showing 6-DOF PFD HUD, live RK4 Nz telemetry chart, and 3D viewport" width="100%" />
</p>

### Evolve full aircraft with Differentiable MAP-Elites and 12 embedded GPU-trained neural models
Optimize **Full Aircraft** (11 coupled wing, tail, fuselage, propulsion, and CG genes), wing planforms, CST airfoils, SIMP rib topology, stealth chines, or S-duct nozzles with **Hybrid Differentiable MAP-Elites** or NSGA-II. Configure **Evolution Loops (`5..500`)**, population size (`8..128`), mutation sigma, analytical surrogate gradient steps, archive grid resolution (`4×4..10×10`), and hard `Min Static Margin` and `Max RCS` gates. Click any cell in the **2D Quality-Diversity Heatmap** to inspect or apply that design, or switch to the **Mission Inverse Designer** tab to synthesize a starting airframe from Mach, range, payload, and stealth targets.

Aperture embeds **12 GPU-trained ResNet-MLP neural models** (7 multi-seed physics surrogates trained on **362,546 exact-physics samples** on NVIDIA A100 GPUs plus 5 L4 GPU-trained Always-On Airframe AI Copilot checkpoints running in `79.3 µs` CPU inference with `R² = 0.99731`, paired with the unified Spatial Bug-Finder and 1-click auto-fix), alongside a **326-material verified aerospace catalog** (MatML 3.1, `.FCMat`, CSV, JSON): `InverseDesigner-v1` (`R² = 0.9969`), `StructuresFlutter-v1` (`R² = 0.9883`), `AirfoilSurrogate-v1` (`R² = 0.9634`), `FBWAutotuner-v1` (`R² = 0.9471`), `StealthRCS-v1` (`R² = 0.9126`), `FighterWingStealthSurrogate-v1` (`R² = 0.8580`), and `PropulsionCycle-v1` (`R² = 0.8299`).

<p align="center">
  <img src="docs/images/evo_studio.png" alt="Evolution Studio on Nara-X1 showing 7/7 loaded Colab A100 AI models, Full Aircraft co-evolution, MAP-Elites, and configurable 5-500 evolution loops" width="100%" />
</p>

### Generate ASME Y14.5 / ISO 128 blueprints and physics load sheets
Generate multi-view ASME Y14.5-2018 / ISO 128-20 General Arrangement drawings in 10× user-space lossless SVG (`viewBox="0 0 8410 5940"` for razor-sharp text across all browsers). Sheet 1 GA separates line weights (`0.60 mm` OML and phantom cutting planes, `0.28 mm` functional seams, `0.20 mm` centerlines and dimensions), attaches Datums `A`/`B`/`C` and vector GD&T Feature Control Frames, slices all fuselage, canopy, twin-nacelle, and wing/tail bodies into uniform-scale `SEC 1-1..6-6` cross-sections, draws engineering airfoil sections `A-A..C-C` with chord, mean camber, incidence, and spar lines, and places a Top-Level Bill of Materials above the Title Block alongside a top-right Revision History Block.

Every hardware assembly projects directly from its embedded Blender 5.1.1 3D mesh via spatial-grid Möller-Trumbore HLR (`>= 30°` hard creases and silhouettes only) into aligned Side, Top, Front, and Isometric 3D views plus planar 45°-hatched `SECTION A-A` and mechanism deployment arcs. Aperture also generates a physics-driven **Aerodynamic Loads, Area Rule & Flight Envelope** sheet (Eminton-Lord / Sears-Haack Area Rule, Mach 2.0 Shock-Expansion `Cp(x/c)`, `V-n` buffet diagram, and aero-load-driven wing rib schedules) and a full-scale **Systems, Air Tunnels & Fuel Plumbing** plan. Export an offline **`HTML+SVG ZIP`** portal (`index.html`), **STEP AP242**, **IGES**, **3MF**, **glTF 2.0**, **PDF/DXF**, CNC flat patterns, or SHA-256-signed **MIL-DTL-31000B TDP** archives. Browse the certified 33-sheet **`Nara-X1`** pack in [`examples/nara-x1/`](examples/nara-x1/).

<p align="center">
  <img src="docs/images/blueprints.png" alt="Nara-X1 Sheet 1 General Arrangement ASME Y14.5 / ISO 128 blueprint showing rhomboid diamond joined-wing multi-body cross-sections, airfoil cuts, GD&T frames, and top-level BOM" width="100%" />
</p>

### Encrypted projects, team server, and AI-native MCP
Create password-locked encrypted `.aperture` project vaults from the Start Screen, or connect desktop clients to `aperture-server` for shared Git-style branching, commits, and 3-way merges.

Attach any MCP client to `aperture-mcp` (**112 typed tools** over `stdio` or HTTP/SSE) to query exact per-component 3D envelopes, signed OML/neighbor clearances, intake-to-engine-to-nozzle airflow and thermal plume reports, per-surface stability breakdowns, live cockpit/electrical/fluid plant control (`vehicle_systems_control`), AI copilot bug audits (`airframe_copilot_and_bugs`), 326-material catalog search, and one-shot `feasibility_summary` verdicts (`aircraft_certify_build`), render headless **Blender Cycles Studio** previews (`render_cycles_studio`), or propose edits as **3D ghost overlays**.

---

## Performance & Benchmarks

Measured on **AMD Ryzen 5 7600** (6C/12T), **AMD Radeon RX 9060 XT** (RADV Vulkan), and **32 GiB DDR5** running Linux / NixOS against [`examples/nara-x1/nara_x1.aperture`](examples/nara-x1/nara_x1.aperture) (`104k+` combined airframe + OEM triangles, `21` hardware assemblies, `33` ASME Y14.5 blueprints, `7` embedded ResNet-MLP ensembles totaling `3.36M` parameters).

### Startup & Cold Boot

| Operation | Measured Latency | Notes |
| :--- | ---: | :--- |
| `aperture-cli --help` cold start | **2.75 ms** | Pure Go (`CGO_ENABLED=0`), median of 5 runs |
| `aperture-mcp` cold start + JSON-RPC init | **3.13 ms** | 112 registered MCP tools, median of 5 runs |
| Stripped binary size | **~45 MB** | Includes ~30 MB embedded local neural weights |
| Native IDE Start Screen cold boot | **10.7 ms** | `NewControllerWithOptions` (`SkipDefaultBuild` + async evo init) |
| Native IDE cold boot + open `nara_x1.aperture` | **477.5 ms** | Full `.aperture` load, integrated server, mesh build, and initial solvers |
| Load `.aperture` project bundle from disk | **3.81 ms** | `925 KB` bundle with 22 hardware items and embedded 512 px decals |
| Vulkan renderer initialization (`gpuvk.New`) | **25.85 ms** | Device selection, swapchain/MSAA targets, and SPIR-V pipelines |

### 3D Viewport, CAD Meshing & Blueprints

| Workload (`Nara-X1`) | Measured Time | Throughput / Allocations |
| :--- | ---: | :--- |
| Vulkan 1920×1080 4× MSAA `SHADED` (incl. CPU readback) | **0.74 ms/frame** | ~1,350 FPS equivalent (`104k` tris + normal-mapped seams + GPU decals) |
| Vulkan 1920×1080 4× MSAA `EDGES` (SolidWorks hard edges) | **0.95 ms/frame** | ~1,050 FPS equivalent (`7,372` CAD hard edges + grazing silhouettes) |
| Build airframe preview mesh (`42,752` tris) | **7.9–12.7 ms** | Split 3D flaps/ailerons/slats/ruddervators + smooth vertex normals |
| Instance 22 Blender 5.1.1 OEM parts (`61,496` tris, warm) | **3.21 ms** | Precomputed local normals; **18.6 ms** cold `.obj.gz` parse |
| Extract CAD hard edges (`42,752` tris -> `7,372` edges) | **3.5–5.3 ms** | **7 allocs/op** (flat open-addressed vertex weld + adjacency list) |
| DFM Buildability + Propulsion Plumbing & Thermal Audit | **0.77 ms** | Full OML clash check, air tunnels, fuel routing, and plume clearance |
| Sheet 1–8 master drawing sets | **4.00 ms** | Includes multi-body `SEC 1-1..6-6`, airfoils, GD&T, and BOM |
| Sheet 1 GA SVG serialization (`195 KB`) | **0.27 ms** | **21 allocs/op**, zero-format `strconv.AppendFloat` writer |
| All 33 per-part 3D-to-2D HLR blueprints | **29.07 ms** | Parallel 32×32 spatial-grid Möller-Trumbore HLR + planar `Section A-A` |
| Full 34-sheet Interactive HTML + SVG ZIP (`2.0 MB`) | **54.38 ms** | All 34 SVGs validated, parallel deflated, and embedded in `index.html` |

### Physics & Embedded Neural Suite

| Workload | Measured Time | Throughput / Parity |
| :--- | ---: | :--- |
| Cold load all 7 embedded AI ensembles (`29.3 MB` `.json.gz`) | **124.0 ms** | Parallel goroutine decompression across all 7 models (`95.8 ms` single) |
| Pure-Go ResNet-MLP 3-member ensemble inference | **59.5 µs/eval** | **16,800 evals/s**, `3 allocs/op`, `< 3.25e-12` Go vs PyTorch parity |
| Supersonic 2D Shock-Expansion `Cp(x/c)` (`M=2.0`, `α=5°`) | **3.95 µs/eval** | **253,000 evals/s** (oblique shock + Prandtl-Meyer marching) |

Reproduce the Go benchmarks locally inside the Nix devShell:

```bash
nix develop --command go test -bench=. -benchmem ./pkg/blueprint/bridge ./pkg/render/gpuvk ./pkg/evo/neural
```

---

## Quick Start

Aperture ships a Nix flake (`flake.nix`) pinning Go, Vulkan, GLSL, and Wayland/X11 toolchains.

```bash
# 1. Clone the repository
git clone https://github.com/cinderflaer/aperture.git
cd aperture

# 2. Enter the dev shell
nix develop

# 3. Open the certified Nara-X1 reference aircraft
go run ./cmd/aperture -open examples/nara-x1/nara_x1.aperture
```

### Launch flags

```bash
# Open Nara-X1 in Technical Daylight CAD theme
go run ./cmd/aperture -open examples/nara-x1/nara_x1.aperture -theme=light

# Open Nara-X1 in X-Ray Cutaway, Blueprint Studio, or Evolution Studio
go run ./cmd/aperture -open examples/nara-x1/nara_x1.aperture -shading=xray
go run ./cmd/aperture -open examples/nara-x1/nara_x1.aperture -mode=blueprint
go run ./cmd/aperture -open examples/nara-x1/nara_x1.aperture -mode=optimize

# Built-in presets or Start Screen
go run ./cmd/aperture -ref=5thgen
go run ./cmd/aperture -start
go run ./cmd/aperture -ref=blank
```

### Included binaries

```bash
# Headless batch CLI (aero sweeps, stealth analysis, blueprints, optimization)
go run ./cmd/aperture-cli --help

# AI-native MCP server (109 tools; add --attach-ide for live 3D IPC, --human-mode for UI QA)
go run ./cmd/aperture-mcp --stdio --attach-ide

# Multi-physics exact dataset generator for Colab GPU surrogate training
go run ./cmd/aperture-datagen --help

# Shared team server with encrypted vault storage and Git-style VCS
go run ./cmd/aperture-server
```

---

## Example Aircraft & Built-in Presets

- **[`examples/nara-x1/`](examples/nara-x1/)** — Complete certified **`Nara-X1`** `.aperture` bundle, 33 lossless ASME Y14.5 / ISO 128 SVG blueprints (including the Aero Loads / Area Rule / `V-n` sheet and 3D-projected hardware plans), STEP AP242 / IGES / 3MF / glTF 2.0 CAD exports, offline HTML Engineering Review Dashboard (`index.html`), ZIP archive, BOM, 7-suite multidisciplinary verification report, and MCP certification report.

Switch between six built-in presets from the top header or via `-ref=<name>`:

| Preset | Flag | Description |
| :--- | :--- | :--- |
| **Blank Canvas** | `-ref=blank` | Empty hangar floor for building an aircraft from scratch. |
| **5th-Gen Stealth Fighter** | `-ref=5thgen` | Twin-engine low-observable fighter with chined twin-hump fuselage, Caret/DSI side intakes, LERX diamond wing, canted V-tails, AESA radar, and internal weapons bay. |
| **F-16 Fighting Falcon** | `-ref=f16` | Supersonic dogfighter with blended wing-body strakes, relaxed static stability, and fly-by-wire handling. |
| **Boeing 747** | `-ref=b747` | Four-engine widebody transonic airliner for high-subsonic cruise, sweep, and stability studies. |
| **Cessna 172** | `-ref=c172` | High-wing single-engine trainer for subsonic aerodynamics and flight dynamics. |
| **HALE UAV** | `-ref=hale` | High-aspect-ratio long-endurance drone for structural bending, flutter, and range studies. |

---

## Architecture and Documentation

Aperture separates its **pure-Go headless physics and CAD kernel** (`pkg/`, `CGO_ENABLED=0`) from its **native Gio + Vulkan desktop IDE** (`internal/ui/`, `cmd/aperture`). Physics solvers run in SI units internally while the UI switches between SI, Aviation, and Imperial units on demand.

Browse [`docs/plan/`](docs/plan/), [`AGENTS.md`](AGENTS.md), and [`skills/`](skills/) for package-level references:

- [00: Master Engineering Plan & Module Index](docs/plan/00-MASTER-PLAN.md)
- [01: System Architecture, Coordinates & Persistence](docs/plan/01-system-architecture.md)
- [02: Parametric Geometry & CAD Kernel](docs/plan/02-geometry-cad-kernel.md)
- [03: Atmosphere & Multi-Fidelity Aerodynamics](docs/plan/03-aerodynamics-solvers.md)
- [04: Propulsion, Mass/Inertia, Structures & Systems](docs/plan/04-propulsion-structures-systems.md)
- [05: 6-DOF Flight Dynamics, Fly-By-Wire & Mission Analysis](docs/plan/05-flight-dynamics-control-mission.md)
- [06: Native Gio Desktop IDE, Vulkan Renderer & Plotting](docs/plan/06-native-ui-ide.md)
- [07: AI-Native MCP Server, Live IPC & MDAO Optimization](docs/plan/07-mcp-ai-automation-mdao.md)
- [08: Verification, Validation & Aerospace Benchmarks](docs/plan/08-vv-benchmarks-testing.md)
- [09: Production Blueprints, STEP AP242 & TDP Export](docs/plan/09-production-blueprints-tdp.md)
- [10: Military Radar, Stealth RCS, IR, AESA & BVR](docs/plan/10-radar-stealth-military.md)
- [11: GPU Wing Evolution & Google Colab Surrogates](docs/plan/11-gpu-evolution-colab.md)
- [12: Client/Server & Collaborative Engineering](docs/plan/12-client-server-enterprise.md)
- [13: Enterprise Feature Roadmap](docs/plan/13-enterprise-feature-roadmap.md)
