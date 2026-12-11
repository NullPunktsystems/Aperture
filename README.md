<div align="center">

<img src="assets/icon/icon.png" alt="Aperture Icon" width="128" height="128" />

# Aperture

**Native Go + Vulkan aircraft CAD, aerodynamics, stealth, 6-DOF flight, neural optimization, and ISO blueprint IDE.**

Built in Go with Gio + Hardware Vulkan 4× MSAA (no Electron) · **110** OEM/ATA parts (**35** embedded Blender 5.1.1 3D models) · **7** embedded Colab A100 neural surrogates · **92** MCP tools · ASME Y14.5 / ISO 128 SVG blueprints

*Named for AESA radar arrays and the curved framing brackets in the icon.*

<br />

<img src="docs/images/hero_dark_vulkan.png" alt="Daphne-02 forward-swept stealth interceptor in Aperture native Vulkan 4x MSAA PBR 3D viewport" width="100%" />

*Featured example: [`Daphne-02`](examples/daphne-02/) (`-26°` forward-swept stealth interceptor, `16,074 kg`, `BUILDABLE 0B/0W`, `CERTIFIABLE 3/3`, `MIL-STD-1797 Level 1`, 33 ISO 128 blueprints).*

</div>

---

## Capabilities

### Sculpt airframes in native Vulkan 4× MSAA PBR
Shape multi-section wings, blended LERX strakes, chined or freeform `ContourYZ` fuselages, open-loop cockpit bays, Caret/DSI intakes, canted twin tails, and frameless gold-ITO glass canopies. Wings, canards, tailerons, and V-tails split into physical 3D control surfaces (inboard flaps, outboard ailerons, LE slats, and ruddervators) separated by open hinge slots and bridged by 3D clevis brackets and actuator fairings.

Edit parts in 3D with working Move (`G`), Scale (`S`), and Rotate (`R`) gizmos, Inspector `Roll/Pitch/Yaw` and `Skin Gauge (mm)` sliders, a 2D Cross-Section Loop Editor, **Part Focus (`F`)** isolation, and interior fly-through zoom. Project custom PNG liveries and squadron emblems at native 512×512 per-fragment GPU texture sharpness. Default rendering runs fast **Hardware Vulkan 4× MSAA PBR** with optional **X-Ray Cutaway**, **Live GPU Path Tracing**, and headless **Blender Cycles Studio** export.

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/xray_cutaway.png" alt="Daphne-02 X-Ray cutaway showing twin EJ200 turbofans, Caret S-ducts, AESA radar, ACES II cockpit, M61A2 Vulcan cannon, conformal fuel cells, weapons bay, landing gear, and afterburner plumes" width="100%" />
      <p align="center"><em>X-Ray cutaway on Daphne-02: inspect twin EJ200 turbofans, Caret S-ducts, M61A2 Vulcan cannon, conformal fuel cells, AESA radar, ACES II cockpit, weapons bay, and exhaust plumes</em></p>
    </td>
    <td width="50%">
      <img src="docs/images/light_cad.png" alt="Daphne-02 in Technical Daylight CAD theme" width="100%" />
      <p align="center"><em>Technical Daylight CAD theme: crisp daytime presentation with Skin Gauge, Roll/Pitch/Yaw controls, and live buildability status</em></p>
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
  <img src="docs/images/stealth_radar.png" alt="Stealth and Radar Studio on Daphne-02 showing 360-degree RCS polar, edge alignment audit, and BVR detection table" width="100%" />
</p>

### Fly designs in 6-DOF with articulated 3D control surfaces
Link flaps, ailerons, LE slats, elevators, canards, and twin V-tail ruddervators to cockpit axes, custom switches, and sliders, then fly the aircraft in **6-DOF** (`FLY`). Split 3D control surfaces rotate around their swept hinge axes in live response to roll, pitch, yaw, and flap deployment with aerodynamic right-hand-rule directions. Inspect trimmed attitude, MIL-STD-1797 flying-qualities eigenmodes, Bode stability margins, and live RK4 maneuvers (`Pitch Doublet`, `4g Pull-Up`, `Roll`), or click **AI Auto-FBW Tune** to synthesize Level-1 pitch/roll/yaw PID gains in under a millisecond.

<p align="center">
  <img src="docs/images/live_fly_mode.png" alt="Flight Dynamics Studio on Daphne-02 showing 6-DOF PFD HUD, live RK4 Nz telemetry chart, and 3D viewport" width="100%" />
</p>

### Evolve full aircraft with Differentiable MAP-Elites and 7 embedded Colab A100 AI models
Optimize **Full Aircraft** (11 coupled wing, tail, fuselage, propulsion, and CG genes), wing planforms, CST airfoils, SIMP rib topology, stealth chines, or S-duct nozzles with **Hybrid Differentiable MAP-Elites** or NSGA-II. Configure **Evolution Loops (`5..500`)**, population size (`8..128`), mutation sigma, analytical surrogate gradient steps, archive grid resolution (`4×4..10×10`), and hard `Min Static Margin` and `Max RCS` gates. Click any cell in the **2D Quality-Diversity Heatmap** to inspect or apply that design, or switch to the **Mission Inverse Designer** tab to synthesize a starting airframe from Mach, range, payload, and stealth targets.

Aperture embeds **7 multi-seed 3-member ResNet-MLP ensembles** trained on **362,546 exact-physics samples** on NVIDIA A100 GPUs (verified to `< 1e-11` pure-Go vs PyTorch parity, with exact physics verification on every archive champion): `InverseDesigner-v1` (`R² = 0.9969`), `StructuresFlutter-v1` (`R² = 0.9883`), `AirfoilSurrogate-v1` (`R² = 0.9634`), `FBWAutotuner-v1` (`R² = 0.9471`), `StealthRCS-v1` (`R² = 0.9126`), `FighterWingStealthSurrogate-v1` (`R² = 0.8580`), and `PropulsionCycle-v1` (`R² = 0.8299`).

<p align="center">
  <img src="docs/images/evo_studio.png" alt="Evolution Studio on Daphne-02 showing 7/7 loaded Colab A100 AI models, Full Aircraft co-evolution, MAP-Elites, and configurable 5-500 evolution loops" width="100%" />
</p>

### Generate dense ISO 128 blueprints and offline Engineering Review portals
Generate multi-view ASME Y14.5 / ISO 128 General Arrangement drawings with true 2D HLR wing-root clipping, vertical fuselage bulkhead cuts (`1-1..6-6`) on Port Side Elevation, streamwise airfoil cuts (`A-A..C-C`) on Top Planform, Z-occluded Front and Aft nozzle views, internal packaging cutaways, CG and Aerodynamic Neutral Point (`NP`) datum markers, and an **Engineering Feasibility & Verification Matrix** showing whether the aircraft passes buildability, stability, airflow, and load gates.

Every airframe and hardware component gets its own **45°-hatched ISO 128 per-part SVG blueprint** (including multi-stage turbofans with PCD bolt-circle flanges, CNC airfoil ribs with lightening holes, and 6-barrel rotary cannons). Click any part in Blueprint Studio to open its ISO sheet (`Esc` returns), or export a self-contained offline **`HTML+SVG ZIP`** dashboard (`index.html` with Feasibility KPI strip, System Fit checklist, and smooth pan/zoom SVG viewer), **STEP AP242** CAD, **PDF/DXF**, CNC flat patterns, and SHA-256-signed **MIL-DTL-31000B TDP** archives. Browse the complete certified **`Daphne-02`** blueprint pack in [`examples/daphne-02/`](examples/daphne-02/).

<p align="center">
  <img src="docs/images/blueprints.png" alt="Blueprint Studio on Daphne-02 showing ISO 128 General Arrangement Sheet 1 with Engineering Feasibility Matrix, Front and Aft views, and 40 clickable ISO sheets" width="100%" />
</p>

### Encrypted projects, team server, and AI-native MCP
Create password-locked encrypted `.aperture` project vaults from the Start Screen, or connect desktop clients to `aperture-server` for shared Git-style branching, commits, and 3-way merges.

Attach any MCP client to `aperture-mcp` (**92 typed tools** over `stdio` or HTTP/SSE) to query exact per-component 3D envelopes, signed OML/neighbor clearances, intake-to-engine-to-nozzle airflow and thermal plume reports, per-surface stability breakdowns, and one-shot `feasibility_summary` verdicts (`aircraft_certify_build`), render headless **Blender Cycles Studio** previews (`render_cycles_studio`), or propose edits as **3D ghost overlays**.

---

## Quick Start

Aperture ships a Nix flake (`flake.nix`) pinning Go, Vulkan, GLSL, and Wayland/X11 toolchains.

```bash
# 1. Clone the repository
git clone https://github.com/cinderflaer/aperture.git
cd aperture

# 2. Enter the dev shell
nix develop

# 3. Open the certified Daphne-02 reference aircraft
go run ./cmd/aperture -open examples/daphne-02/daphne_02.aperture
```

### Launch flags

```bash
# Open Daphne-02 in Technical Daylight CAD theme
go run ./cmd/aperture -open examples/daphne-02/daphne_02.aperture -theme=light

# Open Daphne-02 in X-Ray Cutaway, Blueprint Studio, or Evolution Studio
go run ./cmd/aperture -open examples/daphne-02/daphne_02.aperture -shading=xray
go run ./cmd/aperture -open examples/daphne-02/daphne_02.aperture -mode=blueprint
go run ./cmd/aperture -open examples/daphne-02/daphne_02.aperture -mode=evo

# Built-in presets or Start Screen
go run ./cmd/aperture -ref=5thgen
go run ./cmd/aperture -start
go run ./cmd/aperture -ref=blank
```

### Included binaries

```bash
# Headless batch CLI (aero sweeps, stealth analysis, blueprints, optimization)
go run ./cmd/aperture-cli --help

# AI-native MCP server (92 tools; add --attach-ide for live 3D IPC, --human-mode for UI QA)
go run ./cmd/aperture-mcp --stdio --attach-ide

# Multi-physics exact dataset generator for Colab GPU surrogate training
go run ./cmd/aperture-datagen --help

# Shared team server with encrypted vault storage and Git-style VCS
go run ./cmd/aperture-server
```

---

## Example Aircraft & Built-in Presets

- **[`examples/daphne-02/`](examples/daphne-02/)** — Complete certified **`Daphne-02`** `.aperture` bundle, 33 lossless ISO 128 SVG blueprints, offline HTML Engineering Review Dashboard (`index.html`), ZIP archive, BOM, and MCP certification report.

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
