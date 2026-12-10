# 06 — Native UI IDE, 3D CAD/CAE Viewport & Scientific Visualization Architecture

**Module:** `github.com/cinderflaer/aperture`  
**Scope:** Native Desktop IDE (`cmd/aperture`), Immediate-Mode Workbench (`internal/ui/...`), Hardware & Software 3D CAD/Aero Renderer (`pkg/render/...`), 2D Scientific Plotting Engine (`internal/ui/charts`, `pkg/plot`), and Live MCP/IDE IPC (`internal/ui/ipc`).  
**Target Stack:** Go `1.26+`, `gioui.org` `v0.10+` (zero Electron, zero WebView, zero browser runtime), Vulkan `1.3` (Linux Wayland/RADV, Windows, macOS via MoltenVK) + Pure-Go Software Rasterizer Fallback (`pkg/render/swrast`).

---

## 1. Executive Summary & Architectural Invariants

Aperture's desktop application (`cmd/aperture`) is an **industrial aerospace engineering IDE & simulator** — inspired by Siemens NX, CATIA, OpenVSP, ParaView, and MATLAB/Simulink — **not a game or arcade flight sim**. Every pixel, interaction, and threading boundary is engineered for dense quantitative inspection, deterministic reproducibility, and low-latency CAD/CAE workflows.

### 1.1 Hard Engineering Invariants

| Invariant | Specification | Verification Gate |
| :--- | :--- | :--- |
| **Zero Web/Electron Stack** | 100% native Go + `gioui.org` v0.10+ + native GPU graphics APIs. No Chromium, CEF, WebView2, or JS bridge. | `go list -deps ./cmd/aperture` |
| **SI Internal / Display-Edge Units** | All state, models, solvers, and scene graphs use strict SI (`m`, `kg`, `s`, `rad`, `K`, `Pa`, `N`). Unit conversions occur strictly at UI format/parse boundaries via `pkg/units`. | Static lint + unit tests |
| **Non-Blocking UI Thread** | Gio's `FrameEvent` loop **never** runs meshing, aerodynamic solves, 6-DOF integration, file I/O, or blocking mutexes. All heavy compute runs in background goroutines communicating via immutable snapshots (`atomic.Pointer[T]`) and lock-free SPSC ring buffers. | Race detector + `FrameMetrics` |
| **Frame Time & Idle Budget** | `< 4.0 ms` total frame time during active 3D orbit or 240 Hz telemetry streaming; **0.0% idle CPU/GPU burn** when static (zero `InvalidateCmd` emissions when dirty bitmask is `0`). | `pkg/vv` headless frame bench |
| **HiDPI Physical Pixel Fidelity** | Fractional Wayland scaling (e.g., `2560x1440 @ 1.3333x` on Hyprland/RADV) renders 3D viewports and 1px hairlines at exact integer physical pixels, never blurry upscaled logical buffers. | Wayland fractional scale audit |
| **Bit-Exact Headless Parity** | `pkg/render/swrast` (pure Go, zero GPU/display dependency) and `pkg/plot` (pure Go PNG/SVG) produce deterministic renders for NixOS CI golden-image visual regression and headless MCP `render_viewport` / `plot_export` calls. | Golden PNG perceptual diff (`pkg/vv`) |
| **Canonical Frame & Sign Alignment** | 3D CAD viewport renders in canonical CAD frame (`+X` aft, `+Y` right, `+Z` up) with explicit transforms to Body FRD (`+X` fwd, `+Y` right, `+Z` down), Stability, Wind, and NED per `docs/plan/01-system-architecture.md`. | Coordinate triad & sign unit tests |

### 1.2 Cross-Team Interface Alignment

Aperture's UI and rendering layers lock onto the canonical module contracts defined across the master plan:

- **`docs/plan/01-system-architecture.md` (`@lead-arch`):** Module `github.com/cinderflaer/aperture`, `pkg/units`, `pkg/math3d`, `pkg/coord`, immutable `pkg/model.AircraftModel` CoW snapshots with `RevisionID` (`"rev:" + hex(sha256)`), `pkg/model.Command` / `BatchCommand` undo/redo log, and Nix `flake.nix` Wayland/Vulkan/XKB/Fontconfig devShell dependencies.
- **`docs/plan/02-geometry-cad-kernel.md` (`@lead-arch`):** `pkg/geom.AirfoilSection`, `VLMMesh`, `PanelMesh` (watertight `V-E+F=2` with `ComponentID`/`SurfaceID` for picking), and `AreaDistribution` (`A(x, theta)`).
- **`docs/plan/03-aerodynamics-solvers.md` (`@lead-aero`):** Flat `[]float32` SoA overlay buffers (`AeroFieldMesh` with `Cp`, `Cf`, `Gamma`, `MachLocal`, `Vorticity`), CSR-packed `StreamlineSet` / `VortexSheet`, `SpanLoad`, `MachCone`, and `std430`-aligned Vulkan SSBO interop.
- **`docs/plan/04-propulsion-structures-systems.md` & `05-flight-dynamics-control-mission.md` (`@lead-flight`):** Lock-free SPSC `TelemetryFrame` ring buffer (100–400 Hz), `FCSGraph` (FBW block-diagram DAG), engine cycle stations `0..9`, V-n envelopes, `V(y)/M(y)/T(y)` beam loads, `EigenMode` / `BodeSweep` / `PsGrid` data structures.
- **`docs/plan/07-mcp-ai-automation-mdao.md` (`@lead-mcp`):** Live IDE Attached Mode over Unix domain socket (`$XDG_RUNTIME_DIR/aperture/ide-<pid>.sock`) using NDJSON JSON-RPC 2.0, ghost-diff approval checkpoints, and headless `pkg/render.RenderViewport` / `pkg/plot.Export` APIs.
- **`docs/plan/08-vv-benchmarks-testing.md` (`@lead-qa`):** Deterministic `pkg/render/swrast` golden PNG visual regression, `pkg/plot` golden SVG/PNG export tests, and `internal/ui/app.FrameMetrics` `<4ms` frame-budget CI harness.
- **`docs/plan/09-production-blueprints-tdp.md` (`@lead-mfg`):** `pkg/blueprint/vector.SheetDocument` pure-Go 2D vector display list, CAD layer visibility, DFM/GD&T violation anchors, and one-click MIL-DTL-31000B TDP bundle export in Blueprint Studio.

---

## 2. Design Philosophy & Industrial Visual System

### 2.1 Visual Language: Precision Engineering Workbench

Aperture adopts a strict **instrument-panel CAD/CAE aesthetic**:

1. **Information Density over Whitespace:** Engineers inspect 20–40 simultaneous parameters (MAC, static margin, `CL_alpha`, `Cm_q`, wingbox MoS, station temperatures). Compact `22–26 dp` control rows, `1 px` physical hairlines, and collapsible property groups maximize usable viewport area.
2. **Zero Decorative Bloat:** No drop shadows, no backdrop blur/glassmorphism, no spring-bounce animations, no rounded "card" padding waste. Corner radii are `0 px` on docked panels/splitters and `2 px` max on interactive buttons/inputs.
3. **Deterministic Focus & Selection:** Keyboard focus is always indicated by a crisp `1.5 px` accent outline; active CAD selection uses high-visibility orange (`#F59E0B`) wire/edge highlighting; AI-proposed ghost geometry uses translucent cyan/violet (`#38BDF8` / `#A855F7`) stippled wireframe so human-committed vs AI-proposed state is never ambiguous.
4. **Tabular Monospace Alignment:** Every numerical readout, table column, axis tick, and HUD tape uses strict tabular numerals (`tnum`, slashed `zero`) so rapid updates during 6-DOF flight or solver convergence produce zero horizontal glyph jitter.

### 2.2 Dual Engineering Themes (`internal/ui/theme`)

Both themes meet WCAG 2.1 AA+ contrast (`>= 4.5:1` normal text, `>= 3.0:1` graphical Hairlines/axes).

| Token | Precision Dark (Default) | Technical Daylight (Light) | Engineering Purpose |
| :--- | :--- | :--- | :--- |
| `BgCanvas` | `#0F1216` | `#E8ECF1` | 3D viewport background (vertical subtle gradient top/bottom) |
| `BgPanel` | `#161A20` | `#F4F6F9` | Docked panel background |
| `BgElevated` | `#1E242D` | `#FFFFFF` | Input fields, active tabs, dropdowns, floating popovers |
| `BgHeader` | `#1A1F27` | `#E2E7EE` | Panel title bars, table headers, mode switcher bar |
| `BorderSubtle` | `#262D38` | `#CDD5E0` | 1px panel dividers, table gridlines |
| `BorderStrong` | `#3A4556` | `#94A3B8` | Active splitter handles, focused input outlines |
| `TextPrimary` | `#E6EDF3` | `#0F172A` | Primary labels, active numeric values |
| `TextSecondary` | `#94A3B8` | `#475569` | Units, axis captions, inactive tab titles |
| `TextMuted` | `#64748B` | `#64748B` | Disabled controls, grid coordinates |
| `AccentPrimary` | `#3B82F6` | `#1D4ED8` | Active mode, primary actions, focus ring |
| `SelectionCAD` | `#F59E0B` | `#D97706` | Selected CAD component/panel/rib highlight |
| `StatusNominal` | `#22C55E` | `#15803D` | Converged solver, MIL-STD-1797A Level 1, MoS `>= 0.15` |
| `StatusCaution` | `#EAB308` | `#B45309` | Level 2 HQ, `0 <= MoS < 0.15`, extrapolated AeroDB |
| `StatusCritical` | `#EF4444` | `#DC2626` | Diverged solver, Level 3 HQ, `MoS < 0`, stall/flutter violation |
| `AIGhostAccent` | `#A855F7` | `#7E22CE` | MCP pending diff ghost geometry & delta curves |
| `AxisX / Y / Z` | `#E05252` / `#4CB963` / `#4A90E2` | `#DC2626` / `#16A34A` / `#2563EB` | Canonical CAD/Body coordinate triad axes |

### 2.3 Typography & Scale

Fonts are embedded into the binary via `//go:embed` (`internal/ui/theme/fonts`) using Gio's `text.Shaper` (`opentype.ParseCollection`), guaranteeing identical rendering across NixOS, Arch, Ubuntu, macOS, and Windows without relying on system font substitution:

- **UI Sans:** `IBM Plex Sans` (Regular 400, Medium 500, SemiBold 600) — panel titles, component tree labels, menus, engineering copy.
- **Engineering Mono:** `JetBrains Mono` / `IBM Plex Mono` (Regular 400, Medium 500) — all numerical inspectors, telemetry tapes, coordinate readouts, solver residuals, MCP JSON diffs, axis ticks.

| Style Token | Font | Size (`sp`) | Line Height | Usage |
| :--- | :--- | :---: | :---: | :--- |
| `TypeModeHeader` | Sans SemiBold | `14 sp` | `18 dp` | Top mode bar, modal titles |
| `TypePanelTitle` | Sans Medium | `12 sp` | `16 dp` | Dock tab headers, inspector section headers |
| `TypeBody` | Sans Regular | `12 sp` | `16 dp` | Tree items, form labels, status bar |
| `TypeNumeric` | Mono Regular | `12 sp` | `16 dp` | Inspector inputs, tables, telemetry values |
| `TypeNumericLg` | Mono Medium | `15 sp` | `20 dp` | PFD primary IAS/Mach/Alt/AoA/Nz readouts |
| `TypeMicro` | Mono Regular | `10 sp` | `13 dp` | Plot tick labels, colorbar ticks, unit badges |

### 2.4 Live Unit System & Expression-Evaluating Inputs

Aperture stores **SI units exclusively** in `pkg/model`. The UI exposes a live `UnitProfile` in `internal/ui/theme/units.go` backed by `pkg/units`:

- **One-Click Global Presets** (status bar selector):
  - **SI Engineering:** `m`, `m/s`, `N`, `Pa`, `kg`, `deg`, `K`
  - **Aviation (ICAO/US):** `ft`, `kt` / `Mach`, `lbf`, `inHg` / `psi`, `lbm`, `deg`, `°C`
  - **Imperial Aerospace:** `in` / `ft`, `ft/s`, `lbf`, `psf`, `slug`, `deg`, `°R`
  - **Per-Quantity Override:** Clicking any inline unit badge (e.g., `[m/s]`) cycles or opens a compact dropdown for that quantity (`m/s -> kt -> Mach -> ft/s`) without altering underlying SI data.
- **`NumericField` Widget (`internal/ui/widgets/numeric.go`):**
  - Displays the formatted SI value in the active display unit with fixed precision (e.g., `12.450 m` or `40.846 ft`).
  - Supports **inline unit-aware math parsing**: typing `350 kt`, `10.5 in`, `35000 ft`, or `0.25 * 4.2` evaluates the expression, converts to SI via `pkg/units.ParseQuantity`, validates domain bounds (`min/max`, NaN/Inf rejection), and dispatches a `pkg/model.Command` on `Enter` or focus-loss.
  - Supports **Alt+Drag / Mouse-Wheel Scrubbing** with `Shift` (10× coarse) and `Ctrl` (0.1× fine) modifiers, emitting coalesced preview commands during drag and a single atomic undo checkpoint on release.

### 2.5 Multi-Monitor, Wayland/Hyprland Fractional Scaling & High-Refresh Support

Linux engineering workstations frequently run Wayland compositors (Hyprland, Sway, KDE/GNOME) with mixed-DPI multi-monitor setups — specifically **fractional scales such as `2560×1440 @ 1.3333x` (`4/3`)** and **165–240 Hz VRR displays** on AMD RDNA4 (`RADV` Vulkan driver).

1. **Exact Physical-Pixel Viewport Sizing:**
   - Gio reports `gtx.Metric.PxPerDp` (derived from `wp_fractional_scale_v1` on Wayland, `CGDisplay` on macOS, `GetDpiForMonitor` on Windows).
   - For the 3D viewport widget, we **never** allocate a logical-pixel framebuffer and upscale it. Instead, we compute exact integer physical bounds from `gtx.Constraints.Max` (already in physical pixels in Gio `unit.Metric`):
     ```go
     physW := int(gtx.Constraints.Max.X)
     physH := int(gtx.Constraints.Max.Y)
     ```
   - The Vulkan/OpenGL offscreen FBO is resized (with a 16-pixel growth hysteresis or exact-match recreate on resize settle) to `(physW, physH)` and blitted 1:1 into Gio's `paint.ImageOp` with nearest/exact texel alignment (`scale = 1.0` in physical pixels). Result: razor-sharp 1px CAD wireframes and text at `1.3333x` fractional scaling with zero subpixel shimmer.
2. **1px Physical Hairlines:**
   - Panel dividers, plot gridlines, and PFD ticks snap to integer physical pixels (`math.Round(x) + 0.5` for stroke centers) so horizontal/vertical lines never blur across two physical pixels at `1.3333x` scale.
3. **High-Refresh (165–240 Hz) Adaptive Cadence & Cross-Platform Matrix:**
   - **Linux Wayland / Hyprland (Primary Dev Target):** `gioui.org` native Wayland backend (`wl_surface`, `xdg_toplevel`, `wp_fractional_scale_v1`, `libxkbcommon`), Vulkan 1.3 via Mesa `RADV` (AMD) / `ANV` (Intel) / NVIDIA proprietary; `VK_PRESENT_MODE_MAILBOX_KHR` or `FIFO_KHR` synchronized with Gio's frame callbacks (`wl_surface.frame`).
   - **macOS (Apple Silicon / Intel):** Gio Cocoa/Metal backend + Vulkan via MoltenVK (or native Metal offscreen FBO bridge in `pkg/render/gpu`).
   - **Windows 11:** Gio Win32 backend + Vulkan 1.3 offscreen FBO (fallback to OpenGL 4.5 WGL if Vulkan ICD unavailable).
   - **Multi-Monitor DPI Transitions:** When the window moves between monitors (e.g., `1.333x` 1440p 240Hz primary -> `1.0x` 1080p 60Hz secondary), Gio emits a `FrameEvent` with updated `Metric.PxPerDp`; `ViewportWidget` detects `(physW, physH, PxPerDp)` change, marks `DirtyCamera | DirtySceneGeom`, and reallocates the offscreen FBO cleanly on the next frame.

---

## 3. IDE Workbench & Immediate-Mode Docking Architecture (`internal/ui/dock` & `internal/ui/app`)

### 3.1 Immediate-Mode Binary-Tree Docking Engine (`internal/ui/dock`)

Gio (`gioui.org`) is an immediate-mode UI framework: every frame is a pure function `Layout(gtx layout.Context) layout.Dimensions` over retained state structs. To achieve Siemens NX / ParaView-class workspace flexibility without retained DOM bloat, Aperture implements a custom **Binary-Tree Split-Pane & Tabbed Docking Engine** (`internal/ui/dock`).

#### Core Data Model

```go
package dock

import (
    "gioui.org/layout"
    "gioui.org/widget"
)

type Axis uint8

const (
    AxisHorizontal Axis = iota // Left | Right
    AxisVertical               // Top / Bottom
)

type PanelID string

// Node is either a SplitNode (internal binary branch) or a TabGroupNode (leaf).
type Node struct {
    ID       string       `json:"id"`
    IsSplit  bool         `json:"is_split"`
    Axis     Axis         `json:"axis,omitempty"`
    Ratio    float32      `json:"ratio,omitempty"` // [0.08, 0.92]
    MinA     float32      `json:"min_a_dp,omitempty"`
    MinB     float32      `json:"min_b_dp,omitempty"`
    First    *Node        `json:"first,omitempty"`
    Second   *Node        `json:"second,omitempty"`
    Tabs     []PanelID    `json:"tabs,omitempty"`
    Active   int          `json:"active_tab,omitempty"`

    // Ephemeral UI interaction state (never serialized)
    splitterDrag splitterState `json:"-"`
    tabClicks    []widget.Clickable `json:"-"`
}

type WorkspaceLayout struct {
    Mode      EngineeringMode `json:"mode"`
    Root      *Node           `json:"root"`
    Collapsed map[string]bool `json:"collapsed,omitempty"` // Collapsible sidebars
}

type Panel interface {
    ID() PanelID
    Title() string
    MinSizeDp() (w, h float32)
    Layout(gtx layout.Context, ctx *PanelContext) layout.Dimensions
    DirtyMask() DirtyFlags
}
```

#### Drag-and-Drop Re-Docking & Serialization
- **Live Drop Zones:** Dragging a tab header overlays a translucent geometric compass over the hovered leaf `TabGroupNode` with 5 deterministic hit targets (`Left 25%`, `Right 25%`, `Top 25%`, `Bottom 25%`, `Center Tab Merge`). Releasing mutates the `DockTree` in-place (pruning empty leaf nodes and collapsing single-child splits) and marks `DirtyLayout`.
- **Splitter Snapping:** Dragging a `4 px` hit-target splitter (rendered as a `1 px` physical hairline) enforces `MinA`/`MinB` panel constraints so engineering inspectors never crush to unreadable widths. Double-clicking a splitter resets `Ratio = 0.50`.
- **Savable Layouts:** Each of the 5 engineering modes stores a default layout plus user-saved custom layouts in `$XDG_CONFIG_HOME/aperture/layouts/<mode>.json` and project-local overrides in `.aperture/layout.json`.

---

### 3.2 Six First-Class Engineering Modes

A permanent `32 dp` top **Mode Switcher Bar** (`Ctrl+1` .. `Ctrl+6`) switches workspaces instantaneously without destroying underlying solver results or 3D GPU buffers.

```text
+---------------------------------------------------------------------------------------------------+
| [Aperture] [1:CAD] [2:Aero] [3:Struct/Prop] [4:6-DOF/FBW] [5:Blueprint] [6:AI/MCP] | Rev:a8f | SI  |
+-------------------+---------------------------------------------------+---------------------------+
| Left Dock (260dp) | Center Primary Workspace (Flex)                   | Right Dock (320dp)        |
| (Trees / Decks)   | (3D Viewport / Quad-View / PFD / Sheet / Graph)   | (Inspectors / DFM / Diff) |
|                   +---------------------------------------------------+                           |
|                   | Bottom Dock (240dp, collapsible)                  |                           |
|                   | (2D Polars / V-n / s-Plane / BOM / Strip Charts)  |                           |
+-------------------+---------------------------------------------------+---------------------------+
| Ready | CAD Frame (+X aft,+Y right,+Z up) | CG: 4.82m (28.4% MAC) | GPU: RADV 1.8ms | MCP: Idle   |
+---------------------------------------------------------------------------------------------------+
```

#### Mode 1: Geometry / CAD Mode (`Ctrl+1`)
- **Left Dock (`ComponentTreePanel`):** Hierarchical tree of `pkg/model.AircraftModel` components (Wings, LERX, Fuselages, Canopies, Inlets, Nozzles, Tailplanes, Control Surfaces, Internal Spars/Ribs/Fuel Tanks, External Stores). Supports visibility eye-toggles, X-ray mode, lock, duplicate, and context-menu creation.
- **Center Primary (`ViewportPanel` — Single 3D or Quad-View):** Toggles between full 3D perspective/orthographic CAD viewport and classic **4-pane Quad-View** (`Top XY`, `Front YZ`, `Side XZ`, `3D Isometric`) with synchronized crosshair cursor and selection highlighting.
- **Right Dock (`PropertyInspectorPanel` + `MassCGPanel`):**
  - Parametric tabs for selected component (planform sweep/dihedral/twist/taper, section lofting, hinge-line bounds, CST/NACA parameters) with live `NumericField` unit-aware inputs.
  - Real-time computed metrics bar: `S_ref`, `b`, `AR`, `MAC`, `S_wet`, `Volume`, `CG (X,Y,Z)`, `%MAC`, and watertight Euler check (`V - E + F = 2`).
- **Bottom Dock (`AirfoilEditorPanel` & `AreaRulePanel`):**
  - Interactive 2D airfoil cross-section editor: draggable CST/NURBS control points, NACA 4/5/6 & Selig `.dat` generator/importer, live thickness (`t/c`), camber (`m/c`), LE radius, and TE gap readouts.
  - Live cross-sectional area distribution `A(x, theta)` curve overlaid against the ideal Sears-Haack equivalent body of equal length & volume.

#### Mode 2: Wind Tunnel / Aero Mode (`Ctrl+2`)
- **Left Dock (`SolverDeckPanel` & `SweepMatrixPanel`):**
  - Multi-fidelity solver selector: **L0** (DATCOM/Raymer buildup), **L1** (2D Viscous Airfoil), **L2** (3D VLM + viscous strip coupling), **L3** (3D Source-Doublet Panel), **Transonic/Supersonic** (Korn `M_dd` + Mach-cut Area Rule + Polhamus vortex lift), **L4** (External SU2/OpenFOAM bridge).
  - Compact grid editor for `(Mach, Alpha, Beta, Re, de, da, dr, df)` sweep ranges with estimated runtime & cache-hit badges (via `ProvenanceHash`), plus live job progress bars and one-click cancellation.
- **Center Primary (`ViewportPanel` — Aero Visualization):**
  - Renders `AeroFieldMesh` scalar overlays (`Cp`, `Cf`, `Gamma`, `MachLocal`, `Vorticity`) with perceptually uniform colorbar legend, translucent Mach cones, 3D streamlines/ribbons, trailing vortex wake sheet, and 3D spanwise `cl(y)` curtains.
- **Right Dock (`AeroSummaryPanel`):**
  - Tabular stability & control derivatives (`CL_alpha`, `Cm_alpha`, `CY_beta`, `Cl_beta`, `Cn_beta`, `CL_q`, `Cm_q`, `Cl_p`, `Cn_p`, `Cl_r`, `Cn_r`, `CL_de`, `Cm_de`, `Cl_da`, `Cn_dr`, hinge moments `Ch`), Trefftz vs near-field `CDi`, Oswald `e`, and `SolverDiagnostics` convergence residuals.
- **Bottom Dock (`PolarPlotPanel` & `SpanloadPlotPanel`):**
  - Synchronized 2D polars (`CL vs alpha`, `CL vs CD`, `Cm vs alpha`, `L/D vs alpha`, `CD0 + CDi + CDw vs Mach`) and spanload (`cl(y)`, `Gamma(y)`).
  - **Cross-Brushing:** Hovering any span station `y` on the 2D `cl(y)` chart highlights the corresponding chordwise strip on the 3D wing viewport; clicking a point on the `CL-alpha` polar switches the 3D `Cp` overlay to that exact flow condition.

#### Mode 3: Structures & Propulsion Mode (`Ctrl+3`)
- **Left Dock (`PropulsionDeckPanel` & `MassBalancePanel`):**
  - Engine architecture selector (Turbojet, Mixed-Flow Afterburning Turbofan, High-Bypass Turbofan, Turboprop, Piston+BEMT, Electric, Rocket) with cycle parameters (`OPR`, `BPR`, `TIT`, `FPR`, `eta_c/t/n`, inlet recovery schedule, TVC limits).
  - Mass/fuel/payload manager with CG travel envelope (`OEW -> ZFW -> MTOW -> Fuel Burn Sequence`) and asymmetric store jettison preview.
- **Center Primary (Split: `EngineStationSchematic` + `WingboxCrossSectionViewer`):**
  - **Engine Cycle Station Schematic (`0, 2, 2.5, 3, 4, 4.5, 5, 6, 7, 8, 9`):** Vector schematic of inlet, fan, compressor, burner, turbines, mixer, afterburner, and nozzle displaying live `StationState` callouts (`Tt`, `Pt`, `M`, `mdot`, `A`) at the currently hovered `(M, h, PLA)` operating point.
  - **Wingbox Cross-Section & 3D Stress Viewer:** Displays skin/spar/stringer cross-section at selected span station `y` with material properties (Al 7075-T6, Ti-6Al-4V, CFRP), bending/torsion stress color fill, Margin of Safety (`MoS`), and static divergence (`q_D`) / flutter (`V_f`) screening badges.
- **Bottom Dock (`VnEnvelopePanel`, `BeamLoadsPanel`, `CarpetPlotPanel`):**
  - Automated FAR 23/25 & MIL-A-8861 **V-n Maneuver & Gust Envelope** chart.
  - Spanwise **Shear `V(y)`, Bending `M(y)`, Torsion `T(y)`** multi-axis diagram.
  - Installed **Thrust & TSFC Carpet Plots** over `(M, h, PLA)`.

#### Mode 4: Flight Test / 6-DOF & FBW Mode (`Ctrl+4`)
- **Left Dock (`SimControlPanel` & `TrimPanel`):**
  - Flight condition initializer (`M/Vcas`, `h`, `gamma`, `phi`, `beta`, fuel fraction, `SimIsolationFlags`), one-click Nonlinear Trim solver (`Level`, `Climb`, `Coordinated Turn`, `Sideslip`, `OEI V_MC`), maneuver script launcher (`Step`, `Doublet`, `3-2-1-1`, `Pull-Up`, `Roll`, `Takeoff/Landing`), and simulation rate selector (`0.25x`, `1x RT`, `10x`, `Max Batch`).
- **Center Primary (Tabbed / Split):**
  - **Tab A — Engineering Flight Test View:** Side-by-side **3D Attitude/Trajectory Viewport** (live 6-DOF orientation, articulated control surfaces, velocity & force vectors, ground/runway reference) + **Pure-Vector Engineering PFD/HUD** (`internal/ui/panels/pfd.go`: pitch ladder, flight-path vector, AoA/beta brackets, calibrated IAS/Mach/Alt/VSI/Nz digital tapes, actuator saturation & envelope-protection annunciators).
  - **Tab B — Interactive FBW Control-Law Block-Diagram Editor (`FCSGraphEditor`):** Node-graph canvas backed by `pkg/flight/fcs.FCSGraph` (Sum, Gain, GainSchedule2D`(M, qbar)`, Integrator, LeadLag, Washout, RateLimiter, Saturation, LQR/NDI Matrix, Alpha/Nz Limiter blocks). Supports pan/zoom, typed port wiring with cycle/dimension validation, live signal-value tooltips during 6-DOF playback, and one-click linearization to Bode/Nichols/s-plane.
- **Right Dock (`FlyingQualitiesPanel`):**
  - Linearized `(A, B, C, D)` state/input matrix inspector, classified eigenmodes (Short Period, Phugoid, Dutch Roll, Roll Subsidence, Spiral) with `zeta`, `omega_n`, `T_1/2`/`T_2`, `CAP`, and automated **MIL-STD-1797A / FAR 25 Level 1/2/3** compliance badges.
- **Bottom Dock (`TelemetryStripPanel`, `SPlanePanel`, `BodeNicholsPanel`, `EMDoghousePanel`):**
  - High-frequency scrolling telemetry strip charts fed by `TelemetryRing` + deterministic **Timeline Scrubber** for post-flight replay.
  - **Complex s-Plane Root-Locus**, **Bode / Nichols Margin Plots**, and **Fighter Energy-Maneuverability (`Ps`) Doghouse Plot**.

#### Mode 5: Blueprint Studio & TDP Inspector (`Ctrl+5`)
- **Left Dock (`SheetSetTreePanel` & `LayerTogglePanel`):** Sheet browser across all 7 production drawing sets from `pkg/blueprint/sheets` (GA & Datum Control, Master Loft/OML, Primary Structure, 1:1 CNC Flat Patterns, Composite Ply-Book, Kinematics/ICDs, Systems Installation) plus per-layer visibility switches (`OML_VISIBLE`, `HIDDEN`, `CENTERLINE`, `DATUM_GRID`, `DIM_GDT`, `CUT_PROFILE_1TO1`, `BEND_LINE`, `TOOLING_HOLE`, `PLY_BOUNDARY`).
- **Center Primary (`BlueprintViewerPanel`):** High-precision Gio GPU vector renderer consuming `pkg/blueprint/vector.SheetDocument` with exact ASME Y14.5-2018 / ISO 128 line weights (`0.18–0.70 mm`), smooth pan/zoom, zone-grid coordinates (`A-H / 1-12`), and interactive GD&T feature-control frame inspection.
- **Right Dock (`DFMGatePanel` & `TDPExportPanel`):**
  - Live **Design for Manufacturability (DFM) Gate** checklist (`edge_dist < 2D`, `bend_radius`, `ply_dropoff > 1:20`, `MoS < 0`, CNC undercut, internal interference clash). Clicking any violation synchronizes both the 2D sheet anchor and a linked 3D CAD viewport (`ZoomToPoint`) highlighting the offending rib/spar/fastener.
  - One-click **MIL-DTL-31000B Signed TDP Export** (`<aircraft>_rev-<hash>_TDP.zip`), STEP AP242+PMI, 1:1 DXF flat-pattern batch, and PDF/A-1b drawing set generator.
- **Bottom Dock (`BOMFastenerTablePanel`):** Virtualized Indented Assembly BOM, AN/MS/NAS/Hi-Lok Fastener Schedule, and CMM Laser-Tracker QA inspection point table.

#### Mode 6: AI / MCP Co-Engineer Mode (`Ctrl+6`)
- **Left Dock (`MCPActivityFeedPanel`):** Live chronological stream of connected AI clients (Claude, Gemini, local LLM, MDAO worker), tool invocations, parameters, execution latency, and `ProvenanceHash` links.
- **Center Primary (`ViewportPanel` — Ghost Diff Overlay):** Renders active baseline `AircraftModel` in solid matte CAD shading simultaneously with AI-proposed `PendingProposal` geometry in translucent violet/cyan wireframe (`AIGhostAccent`), highlighting modified surfaces and CG/NP shift arrows.
- **Right Dock (`ProposalReviewPanel`):**
  - Structured parameter diff table (`Field | Baseline (SI/Display) | Proposed | Delta`).
  - Engineering delta summary (e.g., `CL_max: +0.08`, `CD_wave @ M1.4: -14 counts`, `Static Margin: 8.2% -> 6.5%`, `Wingbox Min MoS: +0.22`).
  - Atomic action bar: **`[Accept & Commit Checkpoint]`**, **`[Reject Proposal]`**, **`[Fork to Branch]`**, plus policy toggle (`Require Approval` default vs `Auto-Approve with Undo Checkpoint`).
- **Bottom Dock (`PolarDeltaPanel` & `MDAOParetoPanel`):** Baseline vs Proposed aero polar overlay + interactive NSGA-II / EGO Pareto frontier scatter plot (clicking any Pareto point previews that design in the 3D viewport!).

---

### 3.3 Keyboard-First CAD Shortcuts, Command Palette & Undo/Redo Tree

| Shortcut | Scope | Action |
| :--- | :--- | :--- |
| `Ctrl+1` .. `Ctrl+6` | Global | Switch Engineering Mode (CAD, Aero, Struct/Prop, 6-DOF/FBW, Blueprint/TDP, AI/MCP) |
| `Ctrl+K` / `F1` | Global | Open fuzzy **Command Palette** (all actions, MCP tools, unit switches, panels) |
| `Ctrl+Z` / `Ctrl+Shift+Z` | Global | Atomic Undo / Redo via `pkg/model.CommandLog` |
| `Ctrl+S` / `Ctrl+Shift+E` | Global | Save `.aperture` project / Export dialog (STEP, STL, VSP3, AVL, Report) |
| `Numpad 1 / 3 / 7` | Viewport | Snap Orthographic Front / Right / Top (`Ctrl+` for Rear / Left / Bottom) |
| `Numpad 5` / `Numpad 0` | Viewport | Toggle Orthographic/Perspective / Snap Isometric 3/4 View |
| `F` | Viewport | Zoom-to-Selection (or Zoom-Extents if nothing selected) |
| `W` / `X` / `G` | Viewport | Toggle Wireframe+HLR / Cross-Section Slice Plane / Reference Grid |
| `Q` | Viewport | Toggle Single 3D View <-> Quad-View (Top/Front/Side/Iso) |
| `Space` | 6-DOF Mode | Play / Pause 6-DOF simulation or telemetry replay |
| `[` / `]` | 6-DOF Mode | Step backward / forward 1 telemetry frame |

**Branching Undo/Redo History Tree (`HistoryTreePanel`):** Because `pkg/model` uses immutable copy-on-write `AircraftModel` snapshots addressed by `RevisionID` (`"rev:" + sha256`), undoing and making a new edit (or accepting an AI proposal) never destroys prior branches. Users can inspect the DAG of revisions, click any node to restore its snapshot in `<1 ms`, or diff any two `RevisionID`s in the 3D ghost viewport.

---

### 3.4 Deterministic Dirty-Flag Reactive Frame Invalidation

A critical defect in naive immediate-mode UIs is calling `op.InvalidateCmd{}.Add(gtx.Ops)` unconditionally every frame, pegging a CPU core and GPU at 240 FPS while the engineer is simply reading a table. Aperture enforces **strict dirty-flag invalidation**:

```go
package app

type DirtyFlags uint32

const (
    DirtyNone       DirtyFlags = 0
    DirtyLayout     DirtyFlags = 1 << iota // Dock tree, resize, DPI change
    DirtySceneGeom                         // AircraftModel RevisionID changed
    DirtySceneAero                         // AeroFieldMesh / streamlines / colormap changed
    DirtyCamera                            // Orbit, pan, zoom, slice plane moved
    DirtyCharts                            // Plot series, crosshair, zoom range changed
    DirtyTelemetry                         // New TelemetryFrame drained from ring buffer
    DirtyMCP                               // New MCP proposal or progress event
    DirtyTheme                             // Theme or UnitProfile toggled
)
```

- **Idle Path (`DirtyFlags == 0`):** After `FrameEvent` completes, if `dirty == DirtyNone` and no smooth camera damping or live 6-DOF simulation is active, Aperture emits **zero** `InvalidateCmd`. Gio blocks cleanly in the OS event loop (`wl_display_dispatch` / `epoll` on Linux) at **0.0% CPU and 0.0% GPU utilization**.
- **Async Wakeup:** Background worker goroutines (solver progress, 6-DOF telemetry producer, MCP IPC server) set the appropriate atomic dirty bit (`app.MarkDirty(DirtyTelemetry)`) and call `window.Invalidate()` — coalesced by Gio so 400 Hz physics updates never queue redundant frames beyond display VSync (e.g., 165–240 Hz).
- **CI Performance Hook (`FrameMetrics`):** Every frame records a zero-alloc `FrameMetrics` struct (`FrameID uint64`, `LayoutNs`, `ChartNs`, `ViewportBlitNs`, `TotalNs int64`, `DirtyFlags`, `HeapAllocs uint64`) readable by `pkg/vv` headless benchmarks to enforce the `< 4.0 ms` frame budget.

---

## 4. Hardware-Accelerated 3D CAD & Aero Viewport Architecture (`pkg/render`)

Aperture separates 3D rendering into a standalone, UI-agnostic package tree under `pkg/render/...` so that:
1. The interactive desktop IDE (`cmd/aperture`) renders at **165–240 Hz** with hardware Vulkan 1.3 MSAA & GPU compute interop.
2. The MCP server (`cmd/aperture-mcp`), batch CLI (`cmd/aperture-cli`), and NixOS CI visual-regression suite (`pkg/vv`) call the **exact same `pkg/render.RenderViewport` API** using either headless Vulkan or a **100% pure-Go deterministic software rasterizer (`pkg/render/swrast`)** with zero Wayland/X11/GPU dependency.

### 4.1 Dual-Backend Unified Scene Graph (`pkg/render/scene`)

```text
                       +-----------------------------------+
                       |     pkg/render/scene.Scene        |
                       | (Immutable Mesh, Aero, Wake, Cam) |
                       +-----------------+-----------------+
                                         |
                     +-------------------+-------------------+
                     |                                       |
                     v                                       v
     +-------------------------------+       +-------------------------------+
     |      pkg/render/gpu           |       |     pkg/render/swrast         |
     | Vulkan 1.3 Offscreen FBO      |       | Pure-Go Tile-Binned CPU       |
     | (4x MSAA, Reversed-Z D32F,    |       | Rasterizer (Zero CGO, Zero    |
     |  R32_UINT Picking Attachment) |       |  Display, Bit-Exact IEEE-754) |
     +---------------+---------------+       +---------------+---------------+
                     |                                       |
      +--------------+--------------+                        v
      |                             |           image.RGBA -> PNG bytes
      v                             v           (MCP render_viewport & CI)
  [Fast Path]                 [Universal Path]
  Zero-Copy VkImage           Double-Buffered
  Texture Interop             Staging Ring ->
  (Gio Vulkan Backend)        paint.ImageOp (1:1 px)
```

#### Canonical SoA Geometry & Aero Overlay Buffers (Aligned with `@lead-aero` #8/#15 & `@lead-arch` #16)

All 3D buffers are stored in **Structure-of-Arrays (SoA)** flat `[]float32` / `[]uint32` slices in canonical CAD coordinates (`+X` aft, `+Y` right, `+Z` up, SI meters) for zero-copy GPU upload and cache-friendly software rasterization:

```go
package scene

// MeshBuffer holds watertight CAD surface or VLM camber geometry.
type MeshBuffer struct {
    RevisionID  string    // From pkg/model.RevisionID
    Positions   []float32 // 3*N: [x0,y0,z0, x1,y1,z1, ...] (CAD frame, meters)
    Normals     []float32 // 3*N: outward unit normals
    Indices     []uint32  // 3*T: CCW triangle indices
    EdgeFlags   []uint8   // 3*T: bitmask marking hard crease / panel boundary edges
    ComponentID []uint32  // N or T: maps to AircraftModel component for picking
    PanelID     []uint32  // T: aerodynamic panel index (0 = non-aero structure)
    BBoxMin     [3]float32
    BBoxMax     [3]float32
}

// AeroOverlay holds per-vertex or per-panel aerodynamic scalar fields.
type AeroOverlay struct {
    ProvenanceHash string
    Channel        ScalarChannel // Cp, Cf, Gamma, MachLocal, Vorticity, StressVM
    Values         []float32     // Length N (vertex) or T (panel)
    PerPanel       bool
    MinVal, MaxVal float32       // Data bounds (or user-clamped colorbar range)
    // Optional Vulkan SSBO handle for zero-readback GPU solver interop
    VulkanSSBO     uintptr       // 0 if CPU-sourced
}

// StreamlineSet stores 3D streamlines or vortex wake filaments in CSR layout.
type StreamlineSet struct {
    Points  []float32 // 3*P: packed XYZ points
    Scalars []float32 // P: velocity magnitude or vorticity magnitude
    Offsets []uint32  // L+1: polyline i spans Points[Offsets[i]*3 : Offsets[i+1]*3]
}

// VortexSheet stores trailing wake quads and 3D spanwise lift distribution curtains.
type VortexSheet struct {
    Positions []float32 // 3*N
    Gamma     []float32 // N: circulation strength
    Quads     []uint32  // 4*Q: quad indices
}

// MachCone represents an analytical supersonic Mach cone (mu = asin(1/M)).
type MachCone struct {
    Apex      [3]float32 // CAD frame (nose, wing apex, inlet lip)
    Axis      [3]float32 // Downstream wind vector in CAD frame
    HalfAngle float32    // radians: asin(1/M)
    Length    float32    // meters
}
```

### 4.2 GPU Offscreen Renderer & Gio Integration (`pkg/render/gpu`)

#### Vulkan 1.3 Offscreen Pipeline (Primary Hardware Backend)
- **Device & Driver Target:** Vulkan 1.3 via thin Go Vulkan bindings (e.g., `vulkan-loader` dynamic `dlopen` via `purego` or minimal CGO shim isolated strictly inside `pkg/render/gpu/vk` so `pkg/render/swrast` remains 100% pure Go). Verified on **AMD RDNA4 `RADV` (Linux Wayland/Hyprland)**, Intel `ANV`, NVIDIA, Windows Vulkan ICD, and macOS MoltenVK.
- **Attachments (exact integer physical pixels `physW × physH`):**
  1. `ColorMSAA`: `VK_FORMAT_R8G8B8A8_UNORM` (or `R16G16B16A16_SFLOAT` with ACES/filmic-free linear-to-sRGB engineering tone map), `4x MSAA`, resolved into `ColorResolve`.
  2. `DepthMSAA`: `VK_FORMAT_D32_SFLOAT` using **Reversed-Z** (`near = 1.0`, `far = 0.0`, `VK_COMPARE_OP_GREATER_OR_EQUAL`) to eliminate Z-fighting between closely spaced wing skins, spars, VLM panels, and wireframe overlays across `0.01 m` to `50,000 m` flight scenes.
  3. `PickID`: `VK_FORMAT_R32_UINT` non-MSAA attachment encoding `(ComponentID << 20) | (PanelID & 0xFFFFF)` for O(1) pixel-exact CAD/panel picking.
- **Vulkan Compute SSBO Interop with `@lead-aero`:**
  - Scalar overlay buffers allocated with `VK_BUFFER_USAGE_STORAGE_BUFFER_BIT | VK_BUFFER_USAGE_VERTEX_BUFFER_BIT` and `std430` alignment allow GPU-accelerated VLM/3D Panel solvers (`pkg/aero/linalg`) to write `Cp`/`Cf`/`Gamma` directly on-device and bind the same `VkBuffer` to the vertex/fragment shader with **zero PCIe readback**.
- **Gio Blit Integration (Two Tiers):**
  1. **Tier 1 — Universal Double-Buffered Staging Ring (`paint.ImageOp`, default cross-platform):** Two persistently mapped host-cached `VkBuffer` staging slots (`PBO` ring). While frame `N` renders on the GPU, frame `N-1` (already DMA-copied via `vkCmdCopyImageToBuffer` + fence) is wrapped zero-copy into an `image.RGBA` backed by the mapped slice and uploaded to Gio via `paint.NewImageOp(img)`. At `1920×1080` physical pixels (~8.3 MB), DMA + Gio texture upload completes in `< 0.7 ms` on PCIe 4.0/5.0 RDNA4, comfortably inside the `4.0 ms` @ 240 Hz budget.
  2. **Tier 2 — Zero-Copy External Memory Interop (Linux DMA-BUF / Vulkan FD):** When Gio's GPU backend exposes its underlying `VkDevice`/EGL context, `ColorResolve` is exported via `VK_KHR_external_memory_fd` (`DMA-BUF`) and imported directly as a Gio GPU texture, eliminating the staging copy entirely (`< 0.1 ms`).
- **Fallback Chain:** `Vulkan 1.3` -> `OpenGL 4.5 Offscreen FBO` (if Vulkan ICD missing) -> `pkg/render/swrast` (headless CI, remote SSH without GPU, or explicit `--software-render`).

### 4.3 Deterministic Pure-Go Software Rasterizer (`pkg/render/swrast`)

Required for **NixOS CI golden-image visual regression (`@lead-qa`)** and **headless MCP `render_viewport` (`@lead-mcp`)** without needing Wayland, X11, or a GPU:

- **Algorithm:** Tile-binned (`32×32 px` tiles) parallel goroutine scanline/half-space edge-function triangle rasterizer using deterministic IEEE-754 `float32` barycentric interpolation and a per-pixel `float32` depth buffer.
- **Determinism Guarantee:** Triangles are processed in deterministic index order within each tile (no atomic data races on color/depth writes because each goroutine owns disjoint `32×32` tiles). Given identical `RenderRequest`, output RGBA bytes are **bit-for-bit identical** across Linux, macOS, and Windows CPUs.
- **Feature Parity:** Supports CAD MatCap/Lambertian-matte shading, barycentric wireframe + hidden-line removal, `Cp`/`Cf` Viridis/Turbo/Coolwarm colormaps with rendered colorbar legend, Mach cones (alpha-blended), 3D streamlines (Wu anti-aliased segments), cross-section clip plane, reference triads/CG/NP/MAC markers, and AI Ghost translucent wireframe overlay.
- **Performance Target:** `< 50 ms` for a `1280×720` render of a 25,000-triangle aircraft mesh on 8 CPU threads.

### 4.4 Engineering Shaders & Visualization Pipelines

| Visualization Layer | Rendering Technique | Engineering Purpose |
| :--- | :--- | :--- |
| **CAD Solid Matte / MatCap** | Dual-hemisphere studio MatCap + subtle Fresnel rim + crease-angle hard-edge detection (`dot(n0, n1) < cos(25°)`) | High-legibility surface curvature & fairing inspection (Siemens NX / CATIA style) |
| **Wireframe + Hidden-Line Removal (HLR)** | Depth-only pre-pass with `polygonOffset(1.0, 1.0)` followed by single-pass screen-space `fwidth` barycentric edge anti-aliasing (`1.0 px` crisp lines) | Clean technical orthographic drawings & panel mesh quality inspection |
| **Surface `Cp` / `Cf` / `Gamma` Colormap** | Fragment lookup into 256-entry 1D LUT (`pkg/render/colormap`: `Viridis`, `Turbo`, `Coolwarm` diverging centered at `Cp=0`, `Inferno`) + optional iso-contour lines (`fract(val * step)`) + calibrated HUD colorbar | Instant identification of suction peaks, shock waves, separation zones, and vortex cores |
| **Translucent Mach Cones** | Analytical cone mesh at `mu = asin(1/M)` with back-face/front-face depth-sorted alpha (`0.14`) and highlighted intersection rings on wing/fuselage | Supersonic leading-edge subsonic/supersonic classification & shock impingement check |
| **3D Streamlines & Ribbons** | GPU instanced camera-facing quads (or twist ribbons aligned to local vorticity) from CSR `StreamlineSet`, colored by `|V|/V_inf` or `|omega|`, optional animated flow-pulse dashes | Wingtip vortex rollup, LERX vortex trajectory, tail downwash impingement |
| **Trailing Vortex Sheet & Spanload Bars** | Semi-transparent wake quad ribbon colored by `Gamma` + 3D extruded `cl(y)` vertical curtain along wing quarter-chord / trailing edge | Trefftz-plane induced drag & stall progression visualization |
| **Reference Markers & Axes** | Always-on-top depth-tested vector overlays: CAD/Body triad, MAC box, CG (standard black/yellow aerospace quadrant disc), NP, AC, CP with 2D screen-projected leader labels | Static margin (`X_NP - X_CG`) & balance verification at a glance |
| **Cross-Section Slicing Plane** | Hardware `gl_ClipDistance[0]` / software half-space clip against arbitrary plane `(n, d)` or Mach-cut plane `(x_0, theta, M)` + stencil-buffer solid cap + highlighted perimeter contour | Sears-Haack area-rule inspection & internal wingbox spar/rib/fuel-tank layout |
| **Articulated Deflections & Ghost Diff** | Hierarchical per-component rigid transforms (`Mat4` uniform buffer) for control surfaces (`de, da, dr, df, dle, dsb`), landing gear, 6-DOF attitude; second pass renders AI-proposed revision in stippled `AIGhostAccent` (`#A855F7`, alpha `0.35`) | Verifying hinge clearances, flight-test playback, and reviewing MCP AI geometry proposals |

### 4.5 CAD Camera Controls & Exact Raycast Picking (`pkg/render/camera`, `pkg/render/pick`)

- **Camera Modes:**
  - **Turntable Orbit (Default):** Z-up constrained yaw + pitch (matches CAD `+Z` up convention; prevents horizon roll).
  - **Free Trackball:** Unconstrained quaternion arcball for belly/intake/nozzle inspection.
  - **Orthographic / Perspective Toggle (`Numpad 5`):** Exact orthographic frustum for distortion-free 3-view / Quad-View inspection.
  - **Canonical Snaps:** `Top (+Z)`, `Bottom (-Z)`, `Front (-X)`, `Rear (+X)`, `Right (+Y)`, `Left (-Y)`, `Iso 3/4`, plus `Zoom-to-Selection (F)` computing tight bounding-sphere framing.
  - **Input Bindings (configurable Siemens NX / Blender / CATIA presets):** Middle-drag = Orbit, `Shift+Middle-drag` = Pan, Scroll = Cursor-centered logarithmic zoom.
- **Hybrid Picking (`pkg/render/pick`):**
  1. **Hover / Click ID Lookup (`O(1)`):** Reads single pixel from GPU `R32_UINT` `PickID` attachment (or `swrast` ID buffer) to instantaneously identify `(ComponentID, PanelID)`.
  2. **Exact 3D Ray-Triangle BVH (`pkg/render/pick/bvh.go`):** When exact 3D hit coordinates `(x, y, z)`, surface normal, local chord station `x/c`, or panel `Cp` tooltip readout is required, casts a ray through a lightweight 2-level SAH BVH over the active `MeshBuffer` (`< 0.05 ms` per ray).

### 4.6 Public Headless Render API (`pkg/render`)

```go
package render

import "context"

type Backend uint8

const (
    BackendAuto     Backend = iota // Vulkan -> OpenGL -> Software
    BackendVulkan                  // Force hardware Vulkan offscreen
    BackendSoftware                // Force deterministic pure-Go swrast (CI & headless MCP)
)

type ViewPreset string

const (
    ViewIso34      ViewPreset = "iso"
    ViewTop        ViewPreset = "top"
    ViewFront      ViewPreset = "front"
    ViewSide       ViewPreset = "side"
    ViewQuad3View  ViewPreset = "quad" // 2x2 composite: Top, Front, Side, Iso
    ViewCustom     ViewPreset = "custom"
)

type RenderRequest struct {
    Backend      Backend
    Width, Height int          // Physical pixels (e.g. 1280x720)
    Scene        *scene.Scene  // Immutable geometry + aero + markers + ghost diff
    Preset       ViewPreset
    Camera       *camera.State // Used when Preset == ViewCustom
    Shading      ShadingMode   // Matte, WireframeHLR, ColormapCp, ColormapCf, XRay
    Colormap     string        // "viridis", "turbo", "coolwarm", "inferno"
    ShowColorbar bool
    ShowMarkers  bool          // CG, NP, AC, MAC, Triad
    SlicePlane   *[4]float32   // Optional (nx, ny, nz, d)
    Theme        string        // "dark" | "light"
}

type RenderResult struct {
    PNG         []byte         // Encoded PNG bytes (for MCP / CI golden diff)
    Width       int
    Height      int
    ColorMin    float32
    ColorMax    float32
    BackendUsed Backend
    ElapsedNs   int64
}

func RenderViewport(ctx context.Context, req RenderRequest) (*RenderResult, error)
```

---

## 5. High-Density 2D Scientific Plotting & Telemetry Engine (`pkg/plot` & `internal/ui/charts`)

To avoid duplicated math between interactive IDE charts and headless MCP/CLI/CI figure exports, Aperture splits 2D scientific visualization into two layers:

1. **Shared Pure-Go Layout & Plot Core (`pkg/plot`):** Computes exact axis bounds, Wilkinson's extended nice-number tick placement, linear/log/symlog transforms, marching-squares iso-contours, multi-series decimation, and headless **SVG** + **PNG** export (`pkg/plot.Export(ctx, PlotSpec) ([]byte, error)`). Zero dependency on Gio or any display server.
2. **Interactive Gio GPU Vector Renderer (`internal/ui/charts`):** Consumes `pkg/plot`'s computed layout geometry and renders directly via Gio's GPU-accelerated `clip.Path`, `clip.Stroke`, `paint.FillShape`, and `text.Shaper`, adding interactive crosshairs, box-zoom, pan, series toggles, and cross-brushing with the 3D viewport.

### 5.1 Specialized Aerospace Chart Types

| Chart Type | Engineering Data Source | Visual & Mathematical Features |
| :--- | :--- | :--- |
| **Multi-Series Polar / Line / Scatter** | `pkg/aero` (`Polar2D`, `Polar3D`, `SpanLoad`), `pkg/structures` (`SpanLoadDiag`) | `CL-alpha`, `CL-CD`, `Cm-alpha`, `L/D`, `Cp(x)` (inverted Y-axis `-Cp` upward per aerodynamic convention!), `V(y)/M(y)/T(y)`. Multi-revision dashed overlay comparison + shaded delta bands between Baseline and AI-Proposed revision. |
| **Contour & Carpet Plots** | `pkg/flight/em` (`PsGrid`), `pkg/prop` (`EngineDeck`) | Marching-squares iso-contours with oriented inline contour labels (`Ps = 0, +50, +100, +200 m/s`), color-filled heatmap backing, fighter **EM Doghouse** overlays (sustained `Ps=0` ridge, instantaneous `CL_max` stall boundary, structural `Nz_max` ceiling, dynamic-pressure `q_max` limit, corner velocity `V_corner` annotation), and **TSFC / Installed Thrust** carpet maps. |
| **V-n Flight Envelope** | `pkg/structures` (`VnEnvelope`) | FAR Part 23/25 & MIL-A-8861 diagram: positive/negative stall parabolas (`n = q * S * CL_max / W`), limit & ultimate (`1.5x`) load factor boundaries, Pratt/discrete tuned gust lines (`U_de`), shaded safe vs caution vs structural-failure zones, and labeled `VS`, `VA`, `VC`, `VD`, `V_gust` markers. |
| **Complex s-Plane Pole-Zero / Root-Locus** | `pkg/flight/linear` (`EigenmodeReport`) | Real `sigma` vs Imaginary `j*omega` axes, radial constant damping-ratio (`zeta = 0.1..0.9`) rays, concentric constant natural-frequency (`omega_n`) semicircles, shaded **MIL-STD-1797A Level 1 / Level 2 / Level 3** compliance regions, and clickable eigenmode markers (Short Period, Phugoid, Dutch Roll, Roll Subsidence, Spiral) showing `zeta`, `omega_n`, `T_1/2`/`T_2`, and `CAP`. |
| **Bode & Nichols Frequency Response** | `pkg/fcs` (`BodeSweep`) | Stacked Log-Frequency Magnitude (`dB`) + Phase (`deg`) Bode plots and Open-Loop Nichols chart with `0 dB` / `-180°` stability crosshairs, automatic Gain Margin (`GM dB`) & Phase Margin (`PM deg`) callout arrows, and MIL-DTL-9490E / SAE AS94900 margin requirement lines (`>= 6 dB`, `>= 45°`). |
| **High-Frequency Scrolling Strip Charts** | `pkg/sim` (`TelemetryRing` @ 100–400 Hz) | Multi-channel synchronized time-series (`alpha`, `beta`, `Nz`, `Mach`, `de/da/dr`, `p/q/r`, thrust, fuel). Uses **Min-Max-Per-Pixel-Column** decimation (`O(N)` single pass, zero heap allocs into pre-allocated scratch buffers) so 1,000,000+ recorded samples render smoothly in `< 0.4 ms` while preserving every transient spike and overshoot! |
| **Engineering PFD / HUD Vector Instrument** | `pkg/sim` (`TelemetryFrame`) | Pure Gio vector cockpit instrumentation (`internal/ui/panels/pfd.go`): crisp pitch ladder (`5°` ticks), conformal flight-path vector (FPV), AoA & sideslip brackets, scrolling IAS/Mach/Altitude/VSI/Nz tabular digital tapes, bank angle scale, and control-surface / actuator-rate-limit bar indicators. Zero arcade fluff. |

### 5.2 Interactive Chart Ergonomics & Export

- **Synchronized Crosshair Bus (`CrosshairGroup`):** All plots in the same dock group (e.g., `CL-alpha`, `CL-CD`, `Cm-alpha` or multi-channel 6-DOF strip charts) share an X-axis cursor value (`alpha`, `y/b`, or `time`). Hovering any chart draws a 1px vertical hairline and tabular floating readout box across all linked charts simultaneously.
- **Zero-Allocation Interaction:** Box-zoom (`Left-Drag`), Pan (`Middle-Drag` or `Right-Drag`), Auto-Fit (`Double-Click`), and series visibility toggling operate purely on view-window structs without copying underlying `[]float64` datasets.
- **One-Click Export (`CSV`, `SVG`, `PNG`):** Every chart header includes an export menu invoking `pkg/plot.Export` (for publication-grade vector SVG or 300-DPI PNG with embedded `RevisionID` / `ProvenanceHash` footer metadata) or raw SI/display-unit CSV dump.

### 5.3 Public Headless Plot Export API (`pkg/plot`)

```go
package plot

import "context"

type Format string

const (
    FormatPNG Format = "png"
    FormatSVG Format = "svg"
)

type PlotKind string

const (
    KindLine      PlotKind = "line"      // Polars, Cp(x), V(y)/M(y)/T(y), strip charts
    KindContour   PlotKind = "contour"   // EM Ps doghouse, TSFC carpet
    KindVn        PlotKind = "vn"        // FAR/MIL V-n flight envelope
    KindSPlane    PlotKind = "splane"    // Pole-zero & MIL-STD-1797A regions
    KindBode      PlotKind = "bode"      // Magnitude + Phase with GM/PM
    KindNichols   PlotKind = "nichols"   // Open-loop Nichols stability chart
    KindPareto    PlotKind = "pareto"    // MDAO multi-objective frontier
)

type PlotSpec struct {
    Kind           PlotKind
    Format         Format
    Width, Height  int          // Pixels (PNG) or viewport units (SVG)
    Theme          string       // "dark" | "light"
    Title          string
    XAxis, YAxis   AxisSpec     // Label, Unit, Min/Max (auto if nil), LogScale, Inverted
    Series         []SeriesData // Supports multiple revisions & baseline/proposed deltas
    Contours       *ContourData // Optional marching-squares grid
    Annotations    []Annotation // Shaded regions, limit lines, text callouts
    ProvenanceNote string       // Rendered subtly in bottom-right corner
}

func Export(ctx context.Context, spec PlotSpec) ([]byte, error)
```

---

## 6. State Management, Threading & Live MCP/IPC Synchronization

### 6.1 Unidirectional Non-Blocking Data Flow

Gio's `FrameEvent` runs on a single UI goroutine. To guarantee `< 4.0 ms` frame times and zero UI freezes even while running 3D panel solvers, MDAO sweeps, or 400 Hz 6-DOF integration, Aperture enforces strict thread isolation:

```text
+----------------------------------------------------------------------------------+
|                         Gio UI Goroutine (Non-Blocking)                          |
|  FrameEvent -> Read atomic.Pointer[ViewState] + Drain TelemetryRing -> Layout    |
|  User Input -> Dispatch ui.Action / pkg/model.Command (non-blocking channel)     |
+---------------------------------------+------------------------------------------+
                                        | (buffered chan, cap=64)
                                        v
+----------------------------------------------------------------------------------+
|                       AppController Goroutine (State Owner)                      |
|  - Applies pkg/model.Command -> produces new immutable *model.AircraftModel      |
|  - Appends to CommandLog (undo/redo DAG with RevisionID SHA-256)                 |
|  - Publishes immutable *ViewSnapshot via atomic.Pointer                          |
|  - Schedules async worker jobs & signals window.Invalidate()                     |
+----+-----------------------+------------------------+----------------------------+
     |                       |                        |
     v                       v                        v
+------------+       +---------------+       +------------------+
| Geometry & |       | Aero / Prop / |       | 6-DOF Sim Engine |
| Blueprint  |       | Struct / MDAO |       | (100-400 Hz or   |
| Worker Pool|       | Solver Pool   |       |  >1000x Batch)   |
+-----+------+       +-------+-------+       +--------+---------+
      |                      |                        |
      | immutable            | immutable              | lock-free SPSC
      | *scene.MeshBuffer    | *AeroOverlay /         | TelemetryRing
      | *vector.SheetDocument| *PlotDatasets          | (zero-alloc)
      v                      v                        v
   [atomic.Pointer]       [atomic.Pointer]      [TelemetryRing]
```

### 6.2 Lock-Free SPSC Telemetry Ring Buffer (Aligned with `@lead-flight` #21)

High-frequency 6-DOF simulation frames (`100–400 Hz`) stream into the UI's PFD, 3D attitude viewport, and scrolling strip charts without locks or garbage-collector pressure:

```go
package app

import "sync/atomic"

// TelemetryFrame is a fixed-size, pointer-free value struct (zero GC scan cost).
type TelemetryFrame struct {
    TimeSec  float64     // Simulation time (s)
    Quat     [4]float64  // Body-to-NED Hamilton quaternion (W, X, Y, Z)
    PosLLA   [3]float64  // Lat (rad), Lon (rad), Alt WGS-84 (m)
    VelNED   [3]float64  // North, East, Down (m/s)
    Vtas     float64     // True airspeed (m/s)
    Vcas     float64     // Calibrated airspeed (m/s)
    Mach     float64
    Alpha    float64     // rad (+nose up)
    Beta     float64     // rad (+wind from right)
    Nz, Ny   float64     // Load factors (g)
    P, Q, R  float64     // Body angular rates (rad/s)
    Controls [16]float64 // Canonical ControlSlot deflections (rad / [0..1])
    Thrust   float64     // Total installed net thrust (N)
    Mass     float64     // Instantaneous mass (kg)
    CG       [3]float64  // Instantaneous CG in CAD frame (m)
    Flags    uint32      // Stall, buffet, actuator-sat, envelope-limit bitmask
}

// TelemetryRing is a wait-free Single-Producer Single-Consumer ring buffer.
// Capacity MUST be a power of two (default: 65536 frames = ~163s @ 400Hz).
type TelemetryRing struct {
    buf   []TelemetryFrame
    mask  uint64
    _pad0 [56]byte // Prevent false sharing between producer & consumer cache lines
    head  atomic.Uint64 // Written by 6-DOF sim producer
    _pad1 [56]byte
    tail  atomic.Uint64 // Written by UI consumer
}
```

### 6.3 Bidirectional Live MCP / IDE IPC Protocol (`internal/ui/ipc`, Aligned with `@lead-mcp` #15/#20)

When an AI agent runs `aperture-mcp` in **Live IDE Attached Mode**, it connects to the running `cmd/aperture` desktop process over a local Unix domain socket (Linux/macOS) or Named Pipe (Windows):

- **Socket Path & Discovery:**
  - Linux/macOS: `$XDG_RUNTIME_DIR/aperture/ide-<pid>.sock` (mode `0600`, user-only).
  - Windows: `\\.\pipe\aperture-ide-<pid>`.
  - Active instances register in `$XDG_RUNTIME_DIR/aperture/instances.json` (`[{pid, socket_path, project_path, active_rev, started_at}]`) with automatic stale-PID pruning on startup.
- **Wire Framing:** Newline-delimited JSON-RPC 2.0 (**NDJSON**) for trivial inspection, zero external protobuf compiler requirement, and clean streaming notifications.

#### IPC Method Catalog

| Direction | Method | Purpose & Transactional Behavior |
| :--- | :--- | :--- |
| `MCP -> IDE` | `ide.ping` | Health check, IDE version, active project path, current `RevisionID`, active `EngineeringMode`. |
| `MCP -> IDE` | `ide.get_state` | Returns active `RevisionID`, selected `ComponentID`, active camera matrix, and current `UnitProfile`. |
| `MCP -> IDE` | `ide.propose_diff` | Submits `{proposal_id, base_rev, ops: []CommandJSON, rationale, expected_deltas}`. IDE builds a candidate `AircraftModel` in background, renders translucent **3D Ghost Overlay** + **Polar Delta curves**, switches/badges the AI/MCP panel, and awaits user decision. |
| `IDE -> MCP` | `ide.proposal_decision` | Streams `{proposal_id, status: "accepted" | "rejected" | "superseded", new_rev, comment}`. On `accepted`, IDE commits an atomic `pkg/model.BatchCommand` undo checkpoint. |
| `MCP -> IDE` | `ide.apply_checkpoint` | Direct atomic commit (permitted **only** if user enabled `Auto-Approve MCP Edits` in UI; otherwise returns `-32010 APPROVAL_REQUIRED` and falls back to `ide.propose_diff`). Always recorded as a single undoable checkpoint. |
| `MCP -> IDE` | `ide.render_viewport` | Captures the live GPU viewport (or runs `pkg/render.RenderViewport` with requested preset/shading/slice) and returns PNG bytes/file URI to multimodal AI clients. |
| `MCP -> IDE` | `ide.notify_progress` | Pushes async solver/MDAO/TDP export progress `{run_id, stage, completed, total, message}` directly into the IDE status bar and MCP Activity Feed. |
| `MCP -> IDE` | `ide.focus_entity` | Focuses the 3D camera or Blueprint Studio sheet on a specific `ComponentID`, `DFMViolationID`, or `EigenMode`. |

### 6.4 Maximum Engineering Data Inspector & Multi-Format Bulk Export

Per the maximum engineering data depth requirement, every engineering mode includes a unified **`DataExportDrawer`** (`Ctrl+Shift+E`) and tabular raw-data inspector (`DataTablePanel` with virtualized scrolling over 100k+ rows in `< 0.5 ms`):
- Inspects full 3D surface `Cp/Cf/Mach/Vorticity/HeatFlux` panel tables, spanwise `V(y)/M(y)/T(y)/deflection` stations, full `6×6` / `12×12` `(A, B, C, D)` matrices, complete stability/control/hinge derivative tensors, propulsion station `0..9` thermodynamics, per-rib/spar/skin/fastener MoS & `V-g-omega` flutter tables, and MIL-STD-1797A / FAR 25 / MIL-A-8861 dossiers.
- One-click bulk export to **Columnar Binary (`.aerodb` / `.telemetry` / Parquet-compatible)**, **CSV**, **JSON**, **MATLAB `.mat`**, **JSBSim XML**, **DATCOM**, **STEP AP242+PMI**, **DXF R2018**, and **MIL-DTL-31000B Signed TDP `.zip`**.

### 6.5 Exact Go Package Layout (`internal/ui/...`, `pkg/render/...`, `pkg/plot/...`)

```text
github.com/cinderflaer/aperture/
├── cmd/aperture/                  # Desktop IDE entrypoint (Gio window loop + CLI flags)
├── pkg/
│   ├── plot/                     # Pure-Go headless 2D scientific plotting core (SVG/PNG)
│   │   ├── axis.go               # Wilkinson ticks, linear/log/symlog scales
│   │   ├── contour.go            # Marching-squares iso-contours & inline label placement
│   │   ├── decimate.go           # Zero-alloc Min-Max-Per-Pixel-Column & LTTB decimators
│   │   ├── vn.go                 # V-n maneuver/gust envelope layout generator
│   │   ├── splane.go             # s-plane zeta/omega_n grids & MIL-STD-1797A regions
│   │   ├── bode.go               # Bode/Nichols magnitude/phase & GM/PM markers
│   │   ├── export_svg.go         # Pure-Go deterministic SVG writer
│   │   └── export_png.go         # Pure-Go deterministic PNG rasterizer
│   └── render/                   # UI-agnostic 3D CAD/Aero rendering engine
│       ├── api.go                # RenderViewport(ctx, RenderRequest) (*RenderResult, error)
│       ├── scene/                # Immutable Scene, MeshBuffer, AeroOverlay, StreamlineSet, GhostDiff
│       ├── colormap/             # 256-entry perceptual LUTs (Viridis, Turbo, Coolwarm, Inferno)
│       ├── camera/               # Turntable/Trackball, Ortho/Persp, Quad-View, canonical snaps
│       ├── pick/                 # GPU PickID decode + 2-level SAH BVH CPU ray-triangle picker
│       ├── gpu/                  # Offscreen Vulkan 1.3 (RADV/ANV/NV/MoltenVK) + GL4.5 fallback
│       │   ├── vk/               # Vulkan offscreen FBO, 4x MSAA, Reversed-Z, SSBO interop, PBO ring
│       │   └── shaders/          # Embedded SPIR-V shaders (MatCap, HLR wireframe, Cp LUT, Mach cone, slice)
│       └── swrast/               # 100% pure-Go deterministic tile-binned software rasterizer
└── internal/ui/                  # Native Gio v0.10+ Desktop IDE
    ├── app/                      # AppController, ViewSnapshot, DirtyFlags, FrameMetrics, TelemetryRing
    ├── theme/                    # Precision Dark & Technical Daylight tokens, embedded fonts, UnitProfile
    ├── widgets/                  # NumericField (unit math parser), TreeView, VirtualTable, CommandPalette
    ├── dock/                     # Binary-tree split-pane & tabbed workspace docking engine + JSON layouts
    ├── charts/                   # Interactive Gio vector/clip renderers consuming pkg/plot layouts
    ├── ipc/                      # Unix domain socket / Named Pipe NDJSON JSON-RPC 2.0 server for MCP
    └── panels/                   # Engineering mode panels:
        ├── viewport.go           # Single 3D & Quad-View Gio widget (1:1 physical pixel FBO blit)
        ├── component_tree.go     # Parametric aircraft component hierarchy
        ├── property_inspector.go # Live parametric & mass/CG/MAC inspector
        ├── airfoil_editor.go     # Interactive CST/NURBS 2D airfoil spline editor
        ├── aero_deck.go          # L0-L4 solver deck, sweep matrix & derivative summary
        ├── prop_schematic.go     # Station 0..9 vector engine schematic & wingbox cross-section
        ├── pfd.go                # Pure-vector engineering PFD / HUD instrumentation
        ├── fcs_graph_editor.go   # Interactive FBW control-law block-diagram DAG editor
        ├── blueprint_viewer.go   # Mode 5: Blueprint Studio (pkg/blueprint/vector.SheetDocument + DFM sync)
        ├── mcp_review.go         # Mode 6: MCP Activity Feed, Ghost Diff review & Pareto browser
        └── history_tree.go       # Branching RevisionID undo/redo DAG viewer
```

---

## 7. Performance Budgets, NixOS Build Matrix & V&V Integration

### 7.1 Quantitative Frame-Time & Resource Budgets

| Metric | Target Budget | Measurement Mechanism |
| :--- | :--- | :--- |
| **Idle CPU / GPU Utilization** | `0.0%` (0 wakeups/sec) | Zero `InvalidateCmd` when `DirtyFlags == 0` |
| **Active 240 Hz Frame Total (`TotalNs`)** | `< 4.0 ms` (`P99`) | `internal/ui/app.FrameMetrics` |
| **Dock & Widget Layout (`LayoutNs`)** | `< 0.6 ms` | Immediate-mode flat slice traversal |
| **2D Charts + Strip Decimation (`ChartNs`)** | `< 0.8 ms` | Pre-allocated Min-Max-Per-Pixel-Column scratch |
| **3D GPU Offscreen + Gio Blit (`ViewportBlitNs`)** | `< 1.8 ms` @ 1440p 4x MSAA | Vulkan RADV PBO ring / DMA-BUF interop |
| **Headless `swrast` Render (1280×720, 25k tris)** | `< 50 ms` | Parallel `32×32` tile goroutines |
| **Headless `pkg/plot.Export` (SVG / PNG)** | `< 15 ms` | Pure-Go vector / scanline path |
| **Baseline Desktop RSS Memory** | `< 256 MB` | Zero-copy SoA buffers + fixed-size ring buffers |

### 7.2 NixOS `flake.nix` & Cross-Platform Runtime Dependencies (Aligned with `@lead-arch` #16)

- **Linux Wayland / Hyprland (`flake.nix` devShell):** `go` (`1.26+`), `pkg-config`, `wayland`, `wayland-protocols`, `libxkbcommon`, `vulkan-loader`, `vulkan-headers`, `libGL`, `libX11`, `libXcursor`, `libXfixes`, `libXi`, `fontconfig`, `freetype`.
- **Headless CI / Server Builds (`cmd/aperture-mcp`, `cmd/aperture-cli`, `pkg/vv`):** Pure Go (`CGO_ENABLED=0` supported when building without Vulkan hardware backend via `-tags=swrast_only`), zero Wayland/X11/Vulkan runtime libraries needed.
- **macOS & Windows:** Native Gio backends (Cocoa/Metal on macOS, Win32 on Windows) with Vulkan (`MoltenVK` / Vulkan SDK) or OpenGL fallback for `pkg/render/gpu`.

### 7.3 Automated UI & Visual Regression V&V Hooks (`@lead-qa` #13/#19)

1. **Deterministic 3D Golden-Image Regression:** `pkg/vv` invokes `pkg/render.RenderViewport(ctx, RenderRequest{Backend: BackendSoftware, ...})` on canonical reference aircraft (`C172`, `B747-100`, `F-16 TP-1538`, `HALE UAV`) across `ViewQuad3View`, `ColormapCp`, `SlicePlane`, and `GhostDiff` presets, verifying bit-exact SHA-256 or `< 0.01%` perceptual diff against golden PNGs on headless NixOS CI.
2. **Deterministic 2D Scientific Plot Regression:** `pkg/vv` invokes `pkg/plot.Export` for `KindLine`, `KindContour` (F-16 `Ps` doghouse), `KindVn`, `KindSPlane`, and `KindBode` in both SVG (exact canonical XML diff) and PNG.
3. **Headless Gio Frame-Budget Benchmark:** Uses `gioui.org/app/headless` + `internal/ui/app.FrameMetrics` in `go test -bench` to verify:
   - Static layout emits `0` invalidations (`0%` idle burn).
   - Active telemetry + chart + inspector frame completes in `< 4.0 ms` with `< 50` heap allocations per frame.
4. **Live IPC Contract Test:** Spins up `internal/ui/ipc` on a temporary Unix domain socket (`t.TempDir()/ide.sock`), replays `ide.propose_diff` -> `ide.proposal_decision` -> undo/redo roundtrips, and verifies `RevisionID` determinism and zero race conditions under `go test -race`.
