<div align="center">

<img src="assets/icon/icon.png" alt="Aperture Icon" width="128" height="128" />

# Aperture

**Design a fighter jet from scratch, pack real engines and radar inside, test its stealth and aerodynamics, evolve its wings on a GPU, and export shop-floor blueprints in one native desktop app.**

Built in Go with a native GPU-accelerated UI (no Electron, no browser wrapper) · Vulkan 4× MSAA at **0.42 ms/frame** (RX 9060 XT) · **25** real hardware components · **90** AI/MCP tools

*Named for AESA radar arrays and the curved framing brackets in the icon.*

<br />

<img src="docs/images/hero_dark_vulkan.png" alt="Aperture native Vulkan 3D viewport showing a 5th-generation stealth fighter in Precision Dark theme" width="100%" />

</div>

---

## What you can do with Aperture

### Sculpt and X-Ray your jet
Shape wings, blended fuselages, canted twin tails, strakes, intakes, and control surfaces in real time. Orbit in a native Vulkan 4× MSAA viewport, switch between **Precision Dark** and **Technical Daylight** CAD themes, or toggle **X-Ray Cutaway** mode to inspect the skeleton and internal bays through the outer skin.

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/xray_cutaway.png" alt="X-Ray cutaway view showing internal engines, fuel tanks, radar, and weapons bay" width="100%" />
      <p align="center"><em>X-Ray cutaway: inspect engines, fuel, radar, and weapons bays inside the airframe</em></p>
    </td>
    <td width="50%">
      <img src="docs/images/light_cad.png" alt="F-16 Fighting Falcon in Technical Daylight CAD theme" width="100%" />
      <p align="center"><em>Technical Daylight theme: crisp CAD presentation with live drag and lift feedback</em></p>
    </td>
  </tr>
</table>

### Pack real engines, fuel, and radar inside
Drop **25 real hardware parts** into your airframe: afterburning turbofans, AESA radar arrays, internal weapons bays, fuel cells, ejection seats, avionics racks, and landing gear. When you move or swap a part, Aperture recalculates total weight, center of gravity, inertia, available thrust, and mission range on the spot.

### Test stealth before you build
Check your jet's radar signature while it is still on the drawing board. Aperture sweeps a full **360° radar cross-section polar**, paints **3D hot-spot reflections** onto your airframe so you see which panels light up enemy radar, audits leading- and trailing-edge alignment, checks infrared engine heat signatures, and simulates long-range **first-look / first-shot radar duels** against rival fighters.

<p align="center">
  <img src="docs/images/stealth_radar.png" alt="Stealth and Radar Studio showing 360-degree RCS polar, edge alignment audit, and BVR radar detection comparison" width="100%" />
</p>

### Evolve better wings with AI and GPUs
Skip manual trial-and-error on sweep angle and taper ratio. Pick your targets (higher lift-to-drag, lower wave drag, or lighter wings) and let Aperture's multi-objective optimizer evolve new planforms. Connect **Google Colab L4 GPU** neural surrogates to sweep thousands of designs in seconds while improved wings morph live in 3D.

### Fly your design in 6-DOF
Take your aircraft out for a test flight in a built-in **6-DOF flight simulator** with a live vector HUD and attitude display. Tune fly-by-wire control loops, inspect stability modes, check structural G-load envelopes, and plot fighter energy-maneuverability ("doghouse") curves to see how hard your jet turns without bleeding speed.

### Export shop-floor blueprints
Turn a finished design into manufacturing deliverables in one click: multi-sheet **PDF, DXF, and SVG engineering drawings**, exact **STEP 3D CAD** solids, **1:1 CNC flat patterns**, composite ply-books, indented bills of materials, manufacturability checks, and SHA-256-signed **Technical Data Packages** (`.zip`).

<p align="center">
  <img src="docs/images/blueprints.png" alt="Blueprint Studio showing multi-view engineering drawings and export controls" width="100%" />
</p>

### Multiplayer-ready client/server
Out of the box, the desktop app runs a local integrated server behind the scenes (like single-player Minecraft). Ready to work with a team? Run `aperture-server` and point each desktop client at it with `-server` to share live aircraft projects, revisions, and collaborative engineering sessions.

### AI-native MCP control
Aperture ships a pure-Go **Model Context Protocol (MCP)** server with **90 typed engineering tools** over `stdio` or HTTP/SSE. Connect Claude, Cursor, Antigravity, or any MCP client to inspect your aircraft, run aerodynamic or stealth sweeps, optimize wings, or attach to a running desktop window (`--attach-ide`) so AI-proposed geometry changes appear as **3D ghost overlays** you can accept or reject with a click. Pass `--human-mode` on `aperture-mcp` with `-allow-human-mcp` on `aperture` to run automated **human-interaction usability audits** (`ide_human_interact`, `ide_human_usability_audit`) with live camera, energy, and physics telemetry.

---

## Quick Start in 30 Seconds

Aperture uses a reproducible Nix development shell (`flake.nix`) so Go, Vulkan, Wayland/X11, and shaders work with zero manual setup.

```bash
# 1. Clone the repository
git clone https://github.com/cinderflaer/aperture.git
cd aperture

# 2. Enter the dev shell
nix develop

# 3. Launch the native desktop app
go run ./cmd/aperture
```

### Flags to try right away

```bash
# Start with the 5th-Gen Stealth Fighter in X-Ray Cutaway mode
go run ./cmd/aperture -ref=5thgen -shading=xray

# Open the F-16 in Technical Daylight mode
go run ./cmd/aperture -ref=f16 -theme=light

# Jump into the Stealth & Radar Studio
go run ./cmd/aperture -ref=5thgen -mode=stealth

# Start from an empty hangar
go run ./cmd/aperture -ref=blank
```

### Other included binaries

```bash
# Headless batch CLI (aero sweeps, stealth analysis, blueprints, optimization)
go run ./cmd/aperture-cli --help

# AI-native MCP server (90 tools; add --attach-ide for live 3D ghost-diff mode, --human-mode for UI usability QA)
go run ./cmd/aperture-mcp --stdio --attach-ide

# Shared team server (connect desktop clients with -server http://host:port)
go run ./cmd/aperture-server
```

---

## Built-in Aircraft

Switch between six starting points at any time from the top toolbar or via `-ref=<name>`:

| Preset | Flag | What it is |
| :--- | :--- | :--- |
| **Blank Canvas** | `-ref=blank` | An empty hangar floor for building an original aircraft from square one. |
| **5th-Gen Stealth Fighter** | `-ref=5thgen` | Twin-engine low-observable air-superiority fighter with aligned diamond wings, canted twin tails, S-duct intakes, AESA radar, and an internal weapons bay. |
| **F-16 Fighting Falcon** | `-ref=f16` | Agile supersonic dogfighter with blended wing-body strakes, relaxed static stability, and fly-by-wire handling. |
| **Boeing 747** | `-ref=b747` | Four-engine widebody transonic airliner for high-subsonic cruise, sweep, and stability studies. |
| **Cessna 172** | `-ref=c172` | High-wing single-engine trainer for learning aerodynamics and flight dynamics. |
| **HALE UAV** | `-ref=hale` | Long-wing High-Altitude Long-Endurance drone for high-aspect-ratio aerodynamics, structural bending, and flutter studies. |

---

## Under the Hood and Deep-Dive Docs

Aperture is written in **Go** with a clean split between its **pure-Go headless physics and CAD kernel** (`pkg/`) and its **native Gio + Vulkan desktop UI** (`internal/ui/`, `cmd/aperture`). Every physics calculation runs in strict SI units internally while letting you view and edit in Aviation, Imperial, or SI units on the fly, backed by deterministic revision hashing and verification benchmarks across aerodynamics, stealth, propulsion, and flight dynamics.

Read the full technical architecture, solver equations, and engineering roadmaps in [`docs/plan/`](docs/plan/), or start from [`AGENTS.md`](AGENTS.md) and [`skills/`](skills/) for zero-context agent reference guides:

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
