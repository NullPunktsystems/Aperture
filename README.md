<div align="center">

<img src="assets/icon/icon.png" alt="Aperture Icon" width="128" height="128" />

# Aperture

**Native Go + Vulkan aircraft CAD, aerodynamics, stealth, 6-DOF flight, and ISO blueprint IDE.**

Built in Go with Gio + Hardware Vulkan 4× MSAA (no Electron) · **98** OEM/ATA hardware parts · **92** AI/MCP tools · ASME Y14.5 / ISO 128 interactive SVG blueprints

*Named for AESA radar arrays and the curved framing brackets in the icon.*

<br />

<img src="docs/images/hero_dark_vulkan.png" alt="Aperture native Vulkan 4x MSAA PBR 3D viewport showing the 5th-generation stealth fighter in Precision Dark industrial CAD theme" width="100%" />

</div>

---

## Capabilities

### Sculpt and inspect airframes in native Vulkan 4× MSAA PBR
Shape multi-section wings, blended LERX strakes, chined or freeform `ContourYZ` fuselages, open-loop cockpit bays with beveled coaming collars, visible Caret/DSI intakes, canted twin tails, and frameless glass canopies. Edit directly in 3D with Move/Scale/Rotate gizmos, Inspector dimension sliders, a 2D Cross-Section Loop Editor, **Part Focus (`F`)** isolation, and interior fly-through zoom. Default rendering uses fast **Hardware Vulkan 4× MSAA PBR** (studio reflections, anti-aliased panel seams, Fresnel translucent glass, contact AO) with optional **X-Ray Cutaway**, **Live GPU Path Tracing**, and headless **Blender Cycles Studio** export.

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/xray_cutaway.png" alt="X-Ray cutaway view showing twin F119 engines, S-ducts, internal fuel tank, weapons bay, AESA radar, ACES II cockpit, and exhaust plumes" width="100%" />
      <p align="center"><em>X-Ray cutaway: inspect twin engines, S-ducts, fuel cells, radar, weapons bay, and aft exhaust thermal plumes</em></p>
    </td>
    <td width="50%">
      <img src="docs/images/light_cad.png" alt="F-16 Fighting Falcon in Technical Daylight CAD theme" width="100%" />
      <p align="center"><em>Technical Daylight CAD theme: crisp daytime presentation with live L/D, static margin, and mass feedback</em></p>
    </td>
  </tr>
</table>

### Pack 98 OEM hardware parts and propulsion plumbing
Install **98 public-data OEM and ATA-chapter components** directly inside or under the airframe: 22 afterburning turbofans and turbojets (`F119`, `F135`, `EJ200`, `M88-2`, `AL-41F1S`, `RD-33`, `Jumo 004`), air intake tunnels, exhaust shrouds, fuel tanks and feed manifolds, AESA radars, ejection seats (`ACES II`, `Mk.16`), internal weapons bays, swept underwing pylons with `LAU-128` rails, missiles (`AIM-120D`, `AIM-9X`, `Meteor`), landing gear, and flight-control actuators. Every move recalculates built-up mass, center of gravity, inertia, OML clashes, duct breathing efficiency, and **3D jet exhaust heatbeam thermal impingement** on downstream structure.

### Audit stealth, radar, and infrared signatures
Sweep a **360° radar cross-section polar** across VHF through Ku bands with PEC, Ferrite, Salisbury, or Jaumann RAM coatings. Project **3D hot-spot reflections** onto the airframe, audit leading- and trailing-edge planform alignment, inspect MWIR/LWIR engine heat signatures, and compare **first-look / first-shot BVR detection ranges** against rival fighters, SAMs, and AWACS.

<p align="center">
  <img src="docs/images/stealth_radar.png" alt="Stealth and Radar Studio showing 360-degree RCS polar, edge alignment audit, and BVR detection table" width="100%" />
</p>

### Fly designs in 6-DOF
Link movable control surfaces to cockpit axes, custom switches, and sliders in the control mixer, then test-fly the aircraft in **6-DOF**. Inspect trimmed attitude, MIL-STD-1797 flying-qualities eigenmodes, fly-by-wire stability margins, structural V-n envelopes, and live interactive RK4 maneuvers (`Pitch Doublet`, `4g Pull-Up`, `Roll`), or fly directly in **Live 3D Fly Mode** (`FLY`).

<p align="center">
  <img src="docs/images/live_fly_mode.png" alt="Flight Dynamics Studio showing 6-DOF PFD HUD, live RK4 Nz telemetry chart, and 3D viewport" width="100%" />
</p>

### Generate interactive ASME Y14.5 / ISO 128 blueprints and HTML+SVG bundles
Generate full-sheet multi-view General Arrangement drawings (Top Planform, Port Elevation, Front View, inline fuselage cross-sections `1-1..6-6`, wing airfoil cuts `A-A..C-C`, millimeter dimension chains, callout leaders, graphic scale bar, and Principal Specifications) plus a dedicated **ISO 128 per-part blueprint with 45° hatched section cuts** for every airframe and hardware component. Click any part directly on the sheet (or in the `ISO Blueprints` index) to open its part drawing, press `Esc` to jump back, or export a self-contained offline **`HTML+SVG ZIP`** bundle (`index.html` interactive viewer + `parts_index.json` + `parts_list.csv` + named lossless `blueprints/*.svg`), **STEP AP242** CAD, **PDF/DXF**, CNC flat patterns, and SHA-256-signed **MIL-DTL-31000B TDP** archives.

<p align="center">
  <img src="docs/images/blueprints.png" alt="Blueprint Studio showing ASME Y14.5 multi-view General Arrangement, cross-section cuts, airfoil sections, clickable ISO Blueprints index, and HTML+SVG ZIP export" width="100%" />
</p>

### Evolve wings with multi-objective optimization and GPUs
Run Aperture's multi-objective optimizer across wing planforms, CST airfoils, wingbox ribs, stealth chines, and S-duct nozzles, or connect **Google Colab L4 GPU** neural surrogates to screen thousands of candidates in seconds while best designs update live in 3D.

### Encrypted projects and collaborative team server
Create password-locked zero-knowledge encrypted `.aperture` project vaults from the Start Screen. By default, the desktop app runs a local integrated server; for team workflows, run `aperture-server` (with built-in Git-style branching, commits, and 3-way merge conflict detection) and connect desktop clients with `-server`.

### AI-native MCP server
Aperture includes a pure-Go **Model Context Protocol (MCP)** server with **92 typed engineering tools** over `stdio` or HTTP/SSE. Attach an AI client (`--attach-ide`) to inspect geometry, place hardware with millimeter clearance and thermal feedback, run buildability and 6-DOF certification (`aircraft_certify_build`), render headless **Blender Cycles Studio** previews (`render_cycles_studio`), or propose changes as **3D ghost overlays**. Combine `--human-mode` on `aperture-mcp` with `-allow-human-mcp` on `aperture` to run automated **human-interaction usability audits**.

---

## Quick Start

Aperture ships a Nix flake (`flake.nix`) so Go, Vulkan, GLSL, and Wayland/X11 dependencies match out of the box.

```bash
# 1. Clone the repository
git clone https://github.com/cinderflaer/aperture.git
cd aperture

# 2. Enter the dev shell
nix develop

# 3. Launch the native desktop app
go run ./cmd/aperture
```

### Launch flags

```bash
# 5th-Gen Stealth Fighter in default Vulkan 4x MSAA PBR
go run ./cmd/aperture -ref=5thgen

# 5th-Gen Stealth Fighter in X-Ray Cutaway mode
go run ./cmd/aperture -ref=5thgen -shading=xray

# F-16 in Technical Daylight CAD theme
go run ./cmd/aperture -ref=f16 -theme=light

# Jump straight into Blueprint Studio or Stealth Studio
go run ./cmd/aperture -ref=5thgen -mode=blueprint
go run ./cmd/aperture -ref=5thgen -mode=stealth

# Open the Start Screen (create or unlock encrypted .aperture vaults)
go run ./cmd/aperture -start

# Start from an empty hangar
go run ./cmd/aperture -ref=blank
```

### Included binaries

```bash
# Headless batch CLI (aero sweeps, stealth analysis, blueprints, optimization)
go run ./cmd/aperture-cli --help

# AI-native MCP server (92 tools; add --attach-ide for live 3D IPC, --human-mode for UI QA)
go run ./cmd/aperture-mcp --stdio --attach-ide

# Shared team server with encrypted vault storage and Git-style VCS
go run ./cmd/aperture-server
```

---

## Built-in Aircraft

Switch between six presets from the top header or via `-ref=<name>`:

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

Aperture splits its **pure-Go headless physics and CAD kernel** (`pkg/`, `CGO_ENABLED=0`) from its **native Gio + Vulkan desktop IDE** (`internal/ui/`, `cmd/aperture`). Physics solvers run in strict SI units internally while the UI switches between SI, Aviation, and Imperial units on demand.

Browse the technical architecture in [`docs/plan/`](docs/plan/), or start with [`AGENTS.md`](AGENTS.md) and [`skills/`](skills/) for package-level references:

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
- [11: GPU Wing Evolution & Google Colab L4 Surrogates](docs/plan/11-gpu-evolution-colab.md)
- [12: Client/Server & Collaborative Engineering](docs/plan/12-client-server-enterprise.md)
- [13: Enterprise Feature Roadmap](docs/plan/13-enterprise-feature-roadmap.md)
