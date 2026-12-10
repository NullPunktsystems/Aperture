<div align="center">

<img src="assets/icon/icon.png" alt="Aperture Icon" width="128" height="128" />

# Aperture

**Design an aircraft from scratch, pack real engines, ducts, radar, and weapons inside, test aerodynamics, stealth, and 6-DOF flight, evolve wings on a GPU, and export shop-floor blueprints in one native desktop app.**

Written in Go with a native Gio + Vulkan 4× MSAA desktop UI (no Electron) · **98** OEM/ATA hardware parts · **92** AI/MCP tools · MIL-DTL-31000B SVG/PDF/STEP blueprints

*Named for AESA radar arrays and the curved framing brackets in the icon.*

<br />

<img src="docs/images/hero_dark_vulkan.png" alt="Aperture native Vulkan 3D viewport showing a 5th-generation stealth fighter in Precision Dark theme" width="100%" />

</div>

---

## What you can do with Aperture

### Sculpt and inspect your airframe in 3D
Build wings, chined or blended fuselages (`ContourYZ` cross-sections), canted twin tails, strakes, open-loop cockpit bays, intakes, and canopies with live 3D Move/Scale/Rotate gizmos, a 2D Cross-Section Loop Editor, and interior fly-through camera zoom. Switch between **Precision Dark** and **Technical Daylight** CAD themes, isolate any component with **Part Focus (`F`)**, toggle **X-Ray Cutaway** to inspect internal structure and propulsion plumbing, or switch on **Live GPU Path Tracing** and **Blender Cycles Studio** exports for photorealistic renders.

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/xray_cutaway.png" alt="X-Ray cutaway view showing internal engines, S-ducts, fuel tanks, radar, and exhaust plumes" width="100%" />
      <p align="center"><em>X-Ray cutaway: inspect twin engines, S-ducts, fuel tanks, radar, and aft exhaust thermal plumes</em></p>
    </td>
    <td width="50%">
      <img src="docs/images/light_cad.png" alt="F-16 Fighting Falcon in Technical Daylight CAD theme" width="100%" />
      <p align="center"><em>Technical Daylight theme: crisp CAD presentation with live drag, static margin, and mass feedback</em></p>
    </td>
  </tr>
</table>

### Pack 98 real OEM hardware components and plumbing
Install **98 public-data OEM and ATA-chapter parts** directly inside or under your airframe: 22 afterburning turbofans and turbojets (`F119`, `F135`, `EJ200`, `M88-2`, `AL-41F1S`, `RD-33`, `Jumo 004`), air intake tunnels, exhaust shrouds, fuel tanks and feed manifolds, AESA radars, ejection seats (`ACES II`, `Mk.16`), internal weapons bays, underwing pylons with `LAU-128` rails, missiles (`AIM-120D`, `AIM-9X`, `Meteor`), landing gear, and flight-control actuators. Aperture recalculates total mass, center of gravity, inertia, breathing efficiency, OML clashes, and **3D jet exhaust heatbeam thermal impingement** against downstream surfaces on every edit.

### Audit stealth, radar, and infrared signatures
Sweep a full **360° radar cross-section polar** across VHF through Ku bands with PEC, Ferrite, Salisbury, or Jaumann RAM coatings. Paint **3D hot-spot reflections** onto your airframe, audit leading- and trailing-edge planform alignment, inspect MWIR/LWIR engine heat signatures, and run **first-look / first-shot BVR engagements** against rival fighters, SAMs, and AWACS.

<p align="center">
  <img src="docs/images/stealth_radar.png" alt="Stealth and Radar Studio showing 360-degree RCS polar, edge alignment audit, and BVR radar detection comparison" width="100%" />
</p>

### Fly your aircraft in 6-DOF
Link movable control surfaces to cockpit axes, custom switches, and sliders in the control mixer, then launch **6-DOF flight testing** directly inside Aperture. Inspect trimmed attitude, MIL-STD-1797 flying-qualities eigenmodes, fly-by-wire stability margins, structural V-n envelopes, and live interactive RK4 maneuvers (`Pitch Doublet`, `4g Pull-Up`, `Roll`), or take the stick yourself in **Live 3D Fly Mode** (`FLY`).

<p align="center">
  <img src="docs/images/live_fly_mode.png" alt="Flight Dynamics Studio showing 6-DOF PFD HUD, live RK4 Nz telemetry chart, and 3D aircraft viewport" width="100%" />
</p>

### Evolve wings with multi-objective optimization and GPUs
Pick aerodynamic, wave-drag, structural, and stealth objectives and run Aperture's evolutionary optimizer across wing planforms, CST airfoils, wingbox ribs, chines, and S-duct nozzles. Connect **Google Colab L4 GPU** neural surrogates to evaluate thousands of candidates in seconds while top designs update in 3D.

### Export shop-floor blueprints and Technical Data Packages
Generate manufacturing packages in one click: multi-sheet **MIL-DTL-31000B / ASME Y14.5** drawings with lossless zoomable **SVG**, **PDF**, and **DXF** exports, per-part millimeter build plans, **STEP AP242** 3D CAD solids, 1:1 CNC flat patterns, composite ply-books, indented BOMs, physical buildability DFM checks, and SHA-256-signed **TDP `.zip`** archives.

<p align="center">
  <img src="docs/images/blueprints.png" alt="Blueprint Studio showing MIL-DTL-31000B multi-view engineering drawings, SVG export, and DFM gate" width="100%" />
</p>

### Encrypted projects and collaborative team server
Create password-locked zero-knowledge encrypted `.aperture` project vaults right from the Start Screen. By default, the desktop app runs a local integrated server; to collaborate with a team, run `aperture-server` (with built-in Git-style version control, branching, and conflict detection) and point desktop clients at it with `-server`.

### AI-native MCP server
Aperture includes a pure-Go **Model Context Protocol (MCP)** server with **92 typed engineering tools** over `stdio` or HTTP/SSE. Attach an AI client (`--attach-ide`) to inspect geometry, run aero/stealth/6-DOF certification (`aircraft_certify_build`), place hardware with clearance and thermal feedback, render headless **Blender Cycles Studio** previews (`render_cycles_studio`), or propose changes as **3D ghost overlays**. Enable `--human-mode` on `aperture-mcp` together with `-allow-human-mcp` on `aperture` to run automated **human-interaction usability audits** (`ide_human_interact`, `ide_human_usability_audit`).

---

## Quick Start

Aperture uses a Nix flake (`flake.nix`) so Go, Vulkan, GLSL, and Wayland/X11 dependencies match out of the box.

```bash
# 1. Clone the repository
git clone https://github.com/cinderflaer/aperture.git
cd aperture

# 2. Enter the dev shell
nix develop

# 3. Launch the native desktop app
go run ./cmd/aperture
```

### Useful launch flags

```bash
# Start with the 5th-Gen Stealth Fighter in X-Ray Cutaway mode
go run ./cmd/aperture -ref=5thgen -shading=xray

# Open the F-16 in Technical Daylight mode
go run ./cmd/aperture -ref=f16 -theme=light

# Jump straight into the Stealth & Radar Studio
go run ./cmd/aperture -ref=5thgen -mode=stealth

# Open the Start Screen (create or unlock encrypted .aperture projects)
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

Switch between six starting points from the top toolbar or via `-ref=<name>`:

| Preset | Flag | Description |
| :--- | :--- | :--- |
| **Blank Canvas** | `-ref=blank` | Empty hangar floor for building an aircraft from scratch. |
| **5th-Gen Stealth Fighter** | `-ref=5thgen` | Twin-engine low-observable fighter with aligned diamond wings, canted twin tails, S-duct intakes, AESA radar, and internal weapons bay. |
| **F-16 Fighting Falcon** | `-ref=f16` | Supersonic dogfighter with blended wing-body strakes, relaxed static stability, and fly-by-wire handling. |
| **Boeing 747** | `-ref=b747` | Four-engine widebody transonic airliner for high-subsonic cruise, sweep, and stability studies. |
| **Cessna 172** | `-ref=c172` | High-wing single-engine trainer for subsonic aerodynamics and flight dynamics. |
| **HALE UAV** | `-ref=hale` | High-aspect-ratio long-endurance drone for bending, flutter, and range studies. |

---

## Architecture and Documentation

Aperture splits its **pure-Go headless physics and CAD kernel** (`pkg/`, `CGO_ENABLED=0`) from its **native Gio + Vulkan desktop IDE** (`internal/ui/`, `cmd/aperture`). Every physics solver runs in strict SI units internally while the UI switches between SI, Aviation, and Imperial units on demand.

Browse the full technical architecture in [`docs/plan/`](docs/plan/), or start with [`AGENTS.md`](AGENTS.md) and [`skills/`](skills/) for agent-oriented package references:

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
