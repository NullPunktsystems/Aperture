<div align="center">

<img src="assets/icon/aerosym.svg" alt="AeroSym Icon" width="112" height="112" />

# AeroSym

**Design a fighter jet from scratch, pack real engines & radar inside it, test its stealth & aerodynamics, evolve its wings on a GPU, and export shop-floor blueprints — all in one fast native desktop app.**

Built in Go with a native GPU-accelerated UI (zero Electron, zero browser bloat) · Vulkan 4× MSAA at **0.42 ms/frame** (RX 9060 XT) · **25** real hardware components · **88** AI/MCP tools

<br />

<img src="docs/images/hero_dark_vulkan.png" alt="AeroSym native Vulkan 3D viewport showing a 5th-generation stealth fighter in Precision Dark theme" width="100%" />

</div>

---

## What can you actually do with it?

### Sculpt & X-Ray your jet
Shape wings, blended fuselages, canted twin tails, strakes, intakes, and control surfaces in real time. Orbit smoothly in a native Vulkan 4× MSAA viewport, switch between **Precision Dark** and **Technical Daylight** CAD themes, or toggle **X-Ray Cutaway** mode to see right through the skin into the skeleton and internals.

<table>
  <tr>
    <td width="50%">
      <img src="docs/images/xray_cutaway.png" alt="X-Ray cutaway view showing internal engines, fuel tanks, radar, and weapons bay" width="100%" />
      <p align="center"><em>X-Ray cutaway — inspect engines, fuel, radar &amp; weapons bays inside the airframe</em></p>
    </td>
    <td width="50%">
      <img src="docs/images/light_cad.png" alt="F-16 Fighting Falcon in Technical Daylight CAD theme" width="100%" />
      <p align="center"><em>Technical Daylight theme — crisp CAD presentation with live drag &amp; lift feedback</em></p>
    </td>
  </tr>
</table>

### Pack real engines, fuel & radar inside
An airplane isn't just an empty shell. Drop **25 real hardware parts** directly into your airframe — afterburning turbofans, AESA radar arrays, internal weapons bays, fuel cells, ejection seats, avionics racks, and landing gear. As you move or swap parts, AeroSym automatically recalculates total weight, center of gravity, inertia, available thrust, and mission range.

### See if it's actually stealthy
Test your jet's radar signature before it ever leaves the drawing board. AeroSym sweeps a full **360° radar cross-section polar**, paints **3D hot-spot reflections** straight onto your airframe so you can spot the exact panels lighting up enemy radar, audits leading- and trailing-edge alignment, checks infrared engine heat signatures, and simulates long-range **first-look / first-shot radar duels** against rival fighters.

<p align="center">
  <img src="docs/images/stealth_radar.png" alt="Stealth & Radar Studio showing 360-degree RCS polar, edge alignment audit, and BVR radar detection comparison" width="100%" />
</p>

### Let AI + GPU evolve better wings
Don't guess your sweep angle or taper ratio by hand. Set goals — like higher lift-to-drag, lower wave drag, or lighter wings — and let AeroSym's multi-objective optimizer evolve new planforms automatically. When you want to explore thousands of designs in seconds, hook up **Google Colab L4 GPU** neural surrogates to accelerate aerodynamic sweeps and watch improved wings morph live in 3D.

### Fly it before you build it
Take your own creation out for a test flight in a built-in **6-DOF flight simulator** with a live vector HUD and attitude display. Tune fly-by-wire control loops, inspect stability modes, check structural G-load envelopes, and plot fighter energy-maneuverability ("doghouse") curves to see how hard your jet can turn without bleeding speed.

### Export real factory blueprints
When your design is dialed in, turn it into shop-floor deliverables with one click: multi-sheet **PDF, DXF, and SVG engineering drawings**, exact **STEP 3D CAD** solids, **1:1 CNC flat patterns**, composite ply-books, indented bills of materials, automated manufacturability checks, and SHA-256-signed **Technical Data Packages** (`.zip`).

<p align="center">
  <img src="docs/images/blueprints.png" alt="Blueprint Studio showing multi-view engineering drawings and export controls" width="100%" />
</p>

### Multiplayer-ready client/server
Out of the box, the desktop app runs a local integrated server behind the scenes (just like single-player Minecraft). Ready to work with a team? Spin up `aerosym-server` and point everyone's desktop client at it with `-server` to share live aircraft projects, revisions, and collaborative engineering sessions.

### AI-native MCP control
AeroSym ships a pure-Go **Model Context Protocol (MCP)** server with **88 typed engineering tools** over `stdio` or HTTP/SSE. Connect Claude, Cursor, Antigravity, or any MCP client to inspect your aircraft, run aerodynamic or stealth sweeps, optimize wings, or attach directly to a running desktop window (`--attach-ide`) so AI-proposed geometry changes appear as **3D ghost overlays** you can accept or reject with a click.

---

## Quick Start in 30 Seconds

AeroSym uses a reproducible Nix development shell (`flake.nix`) so Go, Vulkan, Wayland/X11, and shaders work out of the box.

```bash
# 1. Enter the dev shell
nix develop

# 2. Launch the native desktop app
go run ./cmd/aerosym
```

### Fun flags to try right away

```bash
# Start with the 5th-Gen Stealth Fighter in X-Ray Cutaway mode
go run ./cmd/aerosym -ref=5thgen -shading=xray

# Open the F-16 in crisp Technical Daylight mode
go run ./cmd/aerosym -ref=f16 -theme=light

# Jump straight into the Stealth & Radar Studio
go run ./cmd/aerosym -ref=5thgen -mode=stealth

# Start from a completely empty hangar
go run ./cmd/aerosym -ref=blank
```

### Other included binaries

```bash
# Headless batch CLI (aero sweeps, stealth analysis, blueprints, optimization)
go run ./cmd/aerosym-cli --help

# AI-native MCP server (88 tools; add --attach-ide for live 3D ghost-diff mode)
go run ./cmd/aerosym-mcp --stdio --attach-ide

# Shared team server (connect desktop clients with -server http://host:port)
go run ./cmd/aerosym-server
```

---

## Built-in Aircraft

Switch between six ready-to-fly starting points at any time from the top toolbar or via `-ref=<name>`:

| Preset | Flag | What it is |
| :--- | :--- | :--- |
| **Blank Canvas** | `-ref=blank` | An empty hangar floor for building a completely original aircraft from square one. |
| **5th-Gen Stealth Fighter** | `-ref=5thgen` | Twin-engine low-observable air-superiority fighter with aligned diamond wings, canted twin tails, S-duct intakes, AESA radar, and an internal weapons bay. |
| **F-16 Fighting Falcon** | `-ref=f16` | Classic agile supersonic dogfighter with blended wing-body strakes, relaxed static stability, and fly-by-wire handling. |
| **Boeing 747** | `-ref=b747` | Iconic four-engine widebody transonic airliner for high-subsonic cruise, sweep, and stability studies. |
| **Cessna 172** | `-ref=c172` | The world's favorite high-wing single-engine trainer — simple, stable, and great for learning aero & flight dynamics. |
| **HALE UAV** | `-ref=hale` | Ultra-long-wing High-Altitude Long-Endurance drone built to explore high-aspect-ratio aerodynamics, structural bending, and flutter. |

---

## Under the Hood & Deep-Dive Docs

AeroSym is written in **Go** with a strict separation between its **pure-Go headless physics/CAD kernel** (`pkg/`) and its **native Gio + Vulkan desktop UI** (`internal/ui/`, `cmd/aerosym`). Every physics calculation uses strict SI units internally while letting you view and edit in Aviation, Imperial, or SI units on the fly, with deterministic revision hashing and automated verification benchmarks across aerodynamics, stealth, propulsion, and flight dynamics.

Want the full technical architecture, solver equations, and engineering roadmaps? Dive into [`docs/plan/`](docs/plan/):

- [00 — Master Engineering Plan & Module Index](docs/plan/00-MASTER-PLAN.md)
- [01 — System Architecture, Coordinates & Persistence](docs/plan/01-system-architecture.md)
- [02 — Parametric Geometry & CAD Kernel](docs/plan/02-geometry-cad-kernel.md)
- [03 — Atmosphere & Multi-Fidelity Aerodynamics](docs/plan/03-aerodynamics-solvers.md)
- [04 — Propulsion, Mass/Inertia, Structures & Systems](docs/plan/04-propulsion-structures-systems.md)
- [05 — 6-DOF Flight Dynamics, Fly-By-Wire & Mission Analysis](docs/plan/05-flight-dynamics-control-mission.md)
- [06 — Native Gio Desktop IDE, Vulkan Renderer & Plotting](docs/plan/06-native-ui-ide.md)
- [07 — AI-Native MCP Server, Live IPC & MDAO Optimization](docs/plan/07-mcp-ai-automation-mdao.md)
- [08 — Verification, Validation & Aerospace Benchmarks](docs/plan/08-vv-benchmarks-testing.md)
- [09 — Production Blueprints, STEP AP242 & TDP Export](docs/plan/09-production-blueprints-tdp.md)
- [10 — Military Radar, Stealth RCS, IR, AESA & BVR](docs/plan/10-radar-stealth-military.md)
- [11 — GPU Wing Evolution & Google Colab L4 Surrogates](docs/plan/11-gpu-evolution-colab.md)
- [12 — Client/Server & Collaborative Engineering](docs/plan/12-client-server-enterprise.md)
- [13 — Enterprise Feature Roadmap](docs/plan/13-enterprise-feature-roadmap.md)
