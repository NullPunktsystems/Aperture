---
name: aperture-vulkan-ui
description: Use when editing Aperture's Vulkan 4x MSAA 3D viewport, GLSL shaders, Gio 4-zone IDE, JSON UI schemas, interactive charts, or viewport pointer/gizmo/IPC interactions.
---

# Aperture Vulkan Renderer and Native Gio IDE

## Hardware Vulkan 4x MSAA Viewport (`pkg/render/gpuvk`)

Aperture renders its 3D CAD viewport with a pure C/CGO Hardware Vulkan offscreen engine (`vk_engine.c`, `vk_engine.h`, `gpuvk_linux.go`) backed by Vulkan 1.2+ APIs (running on Vulkan 1.4 drivers) with 4x MSAA (`VK_SAMPLE_COUNT_4_BIT`) and zero external Go graphics wrappers.

| Component | Path | Details |
| :--- | :--- | :--- |
| Go wrapper and vertex layout | `pkg/render/gpuvk/gpuvk.go` | `gpuVertex` (76 bytes) and `lineVertex` (32 bytes) match `VkMeshVertex` / `VkLineVertex` byte-for-byte |
| Linux CGO backend | `pkg/render/gpuvk/gpuvk_linux.go` | Embeds 9 `.spv` shaders (`bg`, `mesh`, `line`, `pick` vert/frag + `pathtrace.comp`) via `//go:embed`, prefers `VK_PHYSICAL_DEVICE_TYPE_DISCRETE_GPU`, exposes `Render`, `PickAt`, single-pass `PickRect`, `PathTraceSampleCount`, and `ResetPathTraceAccum` |
| Headless/non-Linux stub | `pkg/render/gpuvk/gpuvk_stub.go` | Build tag `//go:build !linux || !cgo`; returns `ErrUnavailable` so `CGO_ENABLED=0` binaries compile cleanly |
| Software fallback | `pkg/render/swrast/` | Parallel band rasterizer with 2x2 SSAA, FXAA, Wu AA lines, and X-Ray cutaway when Vulkan ICD is absent |
| Blender Cycles Studio PBR | `pkg/render/cycles/` | Headless Blender 5.1+ Cycles renderer (`cycles.go`, `script.go`): GPU backend auto-probe (HIP/ROCm, CUDA, OptiX, OneAPI, Metal with CPU fallback), AgX tone mapping, OpenImageDenoise, 13 aerospace Principled BSDF materials, 4 lighting presets (`studio_dark`, `hangar_daylight`, `tarmac_sunset`, `xray_cutaway`), `SPAN^2` area-light energy scaling, `0.54` floor roughness, dedicated-canopy dorsal override guard, and exact Aperture camera matching |
| Camera, Scene, Pick, Colormap | `pkg/render/{camera,scene,pick,colormap}` | Orbit/pan/zoom camera, scene graph (Fritsch-Carlson monotone cubic axial splines, 64-seg fuselage rings, 40-pt cosine airfoils, `42°` auto-smooth `SmoothNormals`, open nose/aft shrouds, mixed open-arc recessed cockpit bays), ID picking, viridis/turbo/coolwarm/inferno colormaps (`pkg/geom/mesh` owns meshes) |

### Vulkan 1.4 4× MSAA PBR Visuals (`pkg/render/gpuvk/shaders/{mesh.frag,bg.vert,bg.frag,line.frag}`)

Hardware rendering runs at `~0.43 ms/frame` on an RX 9060 XT and includes:

- **Aerospace surface detail (`mesh.frag`, `vk_engine.c`, `gpuvk.go`, `normals.go`):** Tri-planar `fwidth()`-filtered panel seams and recessed rivet rows, longitudinal brushed bare-metal grain with deterministic per-panel tonal hash, matte RAM micro-roughness (metallic-gated so dielectrics show zero chrome stripes), neutral matte blank livery, Gold-ITO Schlick Fresnel canopy glass, two-pass translucent culling in `vk_engine.c` (back-faces then front-faces with `depthWriteEnable = VK_FALSE` to eliminate canopy zebra stripes), Class-A `42°` auto-smooth normals (`MeshBuffer.SmoothNormals` fast-path with `normals.go` fallback), contact ambient occlusion with an elliptical ground shadow quad, and Narkowicz ACES filmic tone mapping.
- **Native Vulkan 1.4 Compute Live RT Path Tracer (`pkg/render/gpuvk/{bvh.go,gpuvk_linux.go,hud.go,vk_engine.c,shaders/pathtrace.comp}`):** Real-time SAH-BVH progressive Monte Carlo path tracer (`swrast.ShadingPathTrace`) with Studio HDRI PBR lighting, edge-preserving bilateral denoise, and AgX filmic tone mapping — **enabled by default** (`NewController` and `-shading=pathtrace`). In `ViewportPanel.Layout` (`internal/ui/panels/panels.go`), `Live RT` uses seamless hybrid interactive speed: while orbiting, panning, dragging the gizmo, marquee-selecting, animating, or holding a transient `HasPreviewModel()` preview, it renders in `ShadingMatte` (120 FPS Studio HDRI PBR) and calls `ResetPathTraceAccum()`; the instant interaction stops, it converges in-place from `1 -> 64 spp` (`LiveRTMaxSamples = 64`) via `op.InvalidateCmd{}` and stops invalidating once converged (zero idle GPU burn). `gpuvk_linux.go` keeps hardware R32_UINT pick buffers synced on sample 0, and `hud.go` draws interactive 3D gizmos, `StationLoops`, `ActiveLoop`, control points, and CG/AC markers cleanly on top of Live RT. Top-right translucent status pill displays `Live GPU RT • N/64 spp` / `Converged • 64 spp` at `12sp`. IPC (`internal/ui/ipc/{server,human}.go`) accepts `"pathtrace"`, `"raytrace"`, `"rt"` in `ide.debug_control` / `set_shading` and reports `"pathtrace"` in state snapshots.
- **Empty canvas, station loops, and gizmos (`pkg/render/scene/scene.go`, `gpuvk.go`, `swrast.go`):** Empty 0-part aircraft render the 3D floor grid and any placed internal hardware parts directly; selected fuselages draw `StationLoops` as faint `#A855F7` rings alongside the `#E879F9` active loop; `GizmoScale` renders cube axis caps (`G` translate, `S` scale, `R` rotate).
- **Procedural 3D Engine, Plumbing & Hardware Mesh Libraries (`pkg/render/scene/{engine_mesh,hardware_mesh,mesh_import,scene}.go`, `pkg/render/gpuvk/{gpuvk,bvh}.go`):** `engine_mesh.go` builds ~5,100–5,350-tri 6-material industrial CAD engine assemblies across 8 `NozzleStyle` variants (`turkey_feather`, `stealth_2d`, `stealth_sawtooth`, `tvc_3d`, `high_bpr_cowl`, `vtol_4nozzle`, `turboprop`, `piston_prop`) with a hollow afterburner duct and real 3D afterburner interior (`appendAfterburnerInterior`: deep recessed dark corrugated cooling liner, central LPT turbine exhaust bullet cone, 2 concentric V-gutter flameholder rings, and 8 radial fuel spraybar struts); `hardware_mesh.go` builds procedural 3D assemblies for stores, missiles, swept underwing pylons + machined LAU-128 T-slot slider rails (`wing_pylon_launcher`, `lau128_rail`), targeting pods, ejection seats, AESA radars, landing gear, inlets/nozzles, racks, chamfered ATA modules, plus auto-routed 3D fuel pipes and air intake/exhaust tunnels; `gpuvk.go` and `bvh.go` (`isAlwaysVisibleHardwareRole`) keep external hardware, propulsion (`hw_engine*`, `hw_exhaust*`, `hw_intake*`, `hw_inlet_duct`), and cockpit/seat assemblies visible in Matte, Live GPU RT, and Wireframe modes so open-aft nacelles and recessed glass cockpits reveal real internal CAD geometry via depth/BVH occlusion; `scene.go` lofts open nose/aft shrouds (`OpenAft`/`OpenNose`), closes non-open nose/aft rings cleanly with outward-CCW triangle fans (`appendClosedCap`) in both fully closed and mixed open-cockpit fuselages, and builds mixed open-arc recessed cockpit bays; `mesh_import.go` (`LoadCustomHardwareMesh`) loads binary/ASCII `.stl` and `.obj` files from the right Inspector in pure Go with strict path-traversal checks and hard caps (`100,000` triangles, `300,000` vertices, `64 MiB`).
- **Selection & buildability highlights (`mesh.frag`, `pkg/render/scene/scene.go`):** Selected components render a post-tonemap warm amber-gold (`#FACC15` / `#F59E0B`) Fresnel silhouette rim and `fwidth(N)` crease lines, while detached or failing parts retain the `#DC2626` crimson warning tint and rim.
- **Studio & daylight backdrops (`bg.vert`, `bg.frag`, `line.frag`):** Precision Dark renders a deep charcoal studio backdrop with horizon glow and radial key vignette; Technical Daylight renders a Rayleigh/Mie atmospheric sky-to-tarmac horizon; `line.frag` applies radial and `fwidth()` grazing-angle fade to the ground grid.

### Recompiling GLSL 450 Shaders

Shaders live in `pkg/render/gpuvk/shaders/` (`bg`, `mesh`, `line`, `pick`, each `.vert` and `.frag`, plus `pathtrace.comp`). After editing any `.vert`, `.frag`, or `.comp` file, recompile `.spv` binaries inside the Nix devShell:

```bash
nix develop --command bash -c 'for f in pkg/render/gpuvk/shaders/*.{vert,frag,comp}; do glslangValidator -V "$f" -o "$f.spv"; done'
```

## Native Gio 4-Zone Desktop IDE (`cmd/aperture`, `internal/ui/`)

| Package | Responsibility |
| :--- | :--- |
| `cmd/aperture/` | Window bootstrap, CLI flags (`-mode`, `-ref`, `-open`, `-start`, `-shading`, `-theme`, `-ui-schema`, `-ipc-socket`, `-server`, `-token`, `-user`, `-allow-human-mcp`), `HardenProcessMemory()`, Lock modal shortcut guard |
| `internal/ui/app/` | `Controller` state, reactive background solver refresh (`live.go`), Start Screen and vault project lifecycle (`project.go`), async evolution (`evo_compete.go`), undo/redo store |
| `internal/ui/dock/` | 4-zone collapsible docking layout (left outline, center viewport/tabs, right inspector, bottom console/telemetry) |
| `internal/ui/panels/` | Start Screen & Lock modal (`start_screen.go`), Viewport & floating HUD (`panels.go`), 2D Cross-Section Loop Editor (`loop_editor.go`), CAD (`cad.go`), docks & slider inspector (`ide_docks.go`), Aero/Prop/Struct (`aero_struct.go`), Flight/FBW (`flight_fbw.go`), 3-step guided Evo (`evo_studio.go`), Blueprint/MCP/Radar (`blueprint_mcp_radar.go`), PLM (`plm.go`), Human-mode driver (`human_driver.go`) |
| `internal/ui/theme/`, `components/`, `assets/` | Precision Dark and Technical Daylight CAD themes, dense flat widgets, embedded icon/font assets |

## Flyout-Inspired Viewport-First 3D Editor UI

Implemented across `cmd/aperture/main.go`, `internal/ui/components/ide.go`, and `internal/ui/panels/{panels,ide_docks,loop_editor}.go`:

- **Viewport-first CAD canvas:** CAD mode dedicates `76%+` of the window to the 3D viewport by starting the Left Explorer and Bottom Utility docks closed while keeping the right inspector open (`356dp`).
- **Unified `32dp` top bar (`cmd/aperture/main.go`):** Houses all 9 workspace tabs (`3D`, `Aero`, `Prop`, `Struct`, `Stealth`, `Flight`, `Optimize`, `Blueprints`, `PLM`), the aircraft switcher, and right-aligned dock/theme toggles (`Explorer | Loop 2D | DFM/Console | Inspector | Light/Dark`) at `12.5sp` with a `20dp` Aperture icon.
- **Floating HUD plates, Narrow-Window Stacking & Always-On Live RT (`internal/ui/panels/panels.go`, `internal/ui/app/async.go`, `internal/ui/components/ide.go`):** Bottom-center action plate (`Move (G) | Scale (S) | Rotate (R) | Extrude (E) | + Add Part | + Hardware | Loop 2D | Undo | Redo`) and bottom-right mode/snapping strip (`Mirror | Snap | Wire | X-Ray | Fit | Cp | RCS | Live RT`) float over the canvas via `components.FloatingHUDPlate` and `34dp` `components.HUDActionButton`. Below `1150dp` (including `960px` half-screen tiles) or whenever horizontal bars collide, the mode strip stacks above the action plate with zero overlap. Keyboard shortcuts drive `G` (Translate), `S` (Scale with `GizmoScale` cube caps), `R` (Rotate), and `E` (Extrude) with active `SnapMode` quantization (`0.05m` linear / `5°` angular). `Live RT` is ON by default (`swrast.ShadingPathTrace`) for seamless hybrid interactive Fast PBR + in-place `1 -> 64 spp` Vulkan Compute path tracing; clicking `Live RT` off switches to low-power `Fast PBR` (`ShadingMatte`), while offline Blender Cycles export remains available via File/Export and `render_cycles_studio` MCP. Right-clicking in the viewport opens `components.FloatingContextMenu`. `+ Add Part` opens an airframe geometry popover (`Fuselage / Body`, `Wing / Surface`, `Cockpit Canopy`, `ACES II Ejection Seat`), and `+ Hardware` opens a searchable 6-tab Hardware & Systems Picker covering all 98 OEM/ATA catalog entries.
- **Right slider inspector (`internal/ui/panels/ide_docks.go`, `internal/ui/components/ide.go`):** Full-height `356dp` scrollable inspector built from `32dp` `components.FlyoutCategoryHeader` (`13.5sp` SemiBold), `50dp` `components.FlyoutSliderRow` (`13sp`), and `32dp` `PropRow*` rows (`13sp`) with strict `layout.W` + `layout.Middle` vertical centering. Includes the Multi-Section Wing Stations inspector (`WingSection.OffsetCAD`, chord/sweep/twist per station), the Flyout Turbine Customizer (`ApplyTurbineCycleToHardware`, live coupled dry/AB thrust and TSFC preview), and the Inspector `.STL`/`.OBJ` custom mesh loader.
- **Interactive 2D Cross-Section Loop Editor (`internal/ui/panels/loop_editor.go`, `pkg/render/scene/scene.go`):** Left-docked `330dp` fuselage cross-section editor (`ID: "loop_editor"`) editing freeform `ContourYZ` (up to 32 points) and `OpenLoop` half-shell arcs (`OpenArcStartDeg`/`OpenArcEndDeg`/`ShellThicknessM`), with numbered draggable vertices (`12sp` radially cleared labels), station stepper (`Prev`/`Next`), `X Mirror` and `Y Mirror` toggles, topology actions (`Delete`, `Split`, `Extrude`, `Add Loop`), `Copy`/`Paste`/`Apply`/`Auto`, and live sync with faint `#A855F7` `StationLoops` and a `#E879F9` active ring in 3D.
- **Lossless Zoomable SVG Blueprints & Per-Part Plans (`internal/ui/panels/blueprint_mcp_radar.go`, `internal/ui/app/live.go`):** `BlueprintSheetPanel` loads `bridge.BuildCompleteDrawingSet(m, hw)` (master sheets plus per-part fuselage/canopy/wing/tail millimeter plans and the Systems/Air-Tunnels/Fuel-Plumbing plan) and renders GPU vector primitives directly at arbitrary zoom (`0.25x` to `16x` via wheel, `100%`, `-`, `+`, and `SetZoom`) with pan and layer toggles (`OML`, `Dims`, `Title`, `Struct`). `Export All SVGs` prunes stale `*.svg` files and writes layered sheets via `bridge.ExportPartPlanSVGs`.
- **Strict `>= 12sp` Typography Floor & 1:1 Visual QA Rule:** Every text element across `internal/ui/` and `cmd/aperture/` enforces a minimum `12sp` font size. Visual QA reviews must inspect 1:1 native-resolution pixel crops (`1:1` crop audit, never downscaled full-window thumbnails alone) to verify legible labels, seam quality, and zero overlapping text.

## Start GUI, Vault Modals, and Async Optimize UI

- **Start Screen (`internal/ui/panels/start_screen.go`, `internal/ui/app/project.go`):** `cmd/aperture/main.go` inspects explicit flags via `flag.Visit`. Running bare `aperture` (no explicit `-ref`, `-open`, or `-ipc-socket`) or passing `-start` opens the full-bleed 3-zone industrial Project Manager Start Screen (`38dp` title bar, `44dp` action tool strip with `32dp` inputs/buttons, `240dp` left navigation rail with `Local Projects`, `Remote Server`, `DIAGNOSTICS / QUICK TEST`, and `ENVIRONMENT` footer, center tabular explorer with centered empty-state CTA block + docked bottom Vault Unlock strip, `440dp` right `PropertyGrid`-style `New Project` inspector with `110dp` label column and `34dp` inputs/equal-half segmented toggles + `38dp` primary CTA, and `28dp` bottom status bar with `7dp` circular vertically centered status dots; stacks vertically below `900dp`). Passing `-ref`, `-open`, or `-ipc-socket` enters the 4-zone IDE directly for backward compatibility.
- **Live 3D Buildability Highlight & Status Badge (`internal/ui/app/buildability.go`, `internal/ui/panels/buildability.go`, `ide_docks.go`, `cmd/aperture/main.go`, `pkg/render/scene/scene.go`):** `Controller.LiveBuildability` caches `dfm.BuildabilityReport` on every `RefreshLivePhysics()`, `SetModel()`, and `SetHardwareLayout()` call (read safely via `BuildabilitySnapshot()`, never recomputed per Gio frame). `ShowBuildabilityHighlight` (`atomic.Bool`, default `true`) passes `FailingComponentIDs` and `FailingComps` into `scene.Scene` so detached or structurally failing components render with a `#DC2626` crimson warning tint and Fresnel rim in both Vulkan (`gpuvk`) and `swrast`. The bottom status bar renders a hairline `BUILDABLE` / `WARNINGS (N)` / `UNBUILDABLE (N)` cell, and the DFM dock renders `panels.LayoutBuildabilityBanner` with a `Highlight Failing Parts in 3D` checkbox.
- **Lock / Change Password Modal Guard (`cmd/aperture/main.go`):** While `ctrl.IsLockModalOpen()` is true, `cmd/aperture/main.go` suppresses all global workbench shortcuts except `Escape` so typing passphrases never triggers viewport hotkeys (`Delete`, `F`, `X`, `W`, `Ctrl+Z`, `Ctrl+S`). `Controller` exposes thread-safe `atomic.Bool` state via `IsStartScreenOpen`, `IsLockModalOpen`, and `IsProjectEncrypted`.
- **Non-Blocking Async Optimize (`Evo`) UI (`internal/ui/app/evo_compete.go`, `internal/ui/panels/evo_studio.go`):** `Controller.StartEvo`, `CancelEvo`, and `EvoSnapshot` run optimization off the UI thread with `evo.ObjectivePreset` (`pkg/evo/types.go`) and `SIMPConfig.OnProgress` (`pkg/evo/topology/simp.go`) for live iteration feedback. `EvoStudioPanel` organizes controls into 3 guided steps: (1) What to Optimize, (2) Goal & Compute, (3) Results & Apply.
- **Explicit `-ipc-socket` Fail-Fast (`cmd/aperture/main.go`):** When `-ipc-socket` is passed explicitly (`opts.sockExplicit`), startup fails fast with an error if the parent directory is not user-owned (`0700`) or socket binding fails, instead of silently disabling IPC.

## Data-Driven JSON UI Schemas (`internal/ui/schema/`)

Menus, toolbars, primitives, property grids, and workspace docks load from embedded JSON defaults in `internal/ui/schema/defaults/` (`menus.json`, `primitives.json`, `property_grid.json`, `toolbar.json`, `workspaces.json`).

Override resolution order (`schema.LoadWithOverride` in `internal/ui/schema/schema.go`):
1. Explicit `-ui-schema <path>` CLI flag
2. `$APERTURE_UI_SCHEMA` environment variable
3. `~/.config/aperture/ui_schema.json`
4. Embedded defaults (automatic fallback if override fails validation)

## Interactive Hoverable and Clickable Charts (`internal/ui/charts/`)

All 12 analysis charts use `charts.LayoutInteractive(gtx, th, &panel.chartState, spec)` with a retained `charts.State` stored directly on the owning panel struct (`internal/ui/charts/interact.go`, `chart.go`).

- **Snapping:** `isMonotonicChart(spec)` selects shared-X vertical crosshair snapping (`snapMonotonic`) for sorted X curves; non-monotonic loops (such as closed V-n envelopes or drag polars) use 2D Euclidean screen-space snapping (`snapEuclidean`).
- **Click-to-pin delta:** Clicking pins a reference sample (`PinAt`) and computes `DeltaMeasurement` (`ΔX`, `ΔY`, and slope `ΔY/ΔX`) against the live hover point. Clicking within `14 px` unpins. Tooltips clamp inside chart bounds.

## Critical Gio and Vulkan Pitfalls

1. **Wayland/X11 scroll wheel zoom:** `ViewportPointerFilter` in `internal/ui/panels/panels.go` MUST specify non-zero `ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000}` (and `ScrollX`). Omitting `ScrollY` causes Gio to drop scroll events silently.
2. **Stuck drags on focus loss:** Always include `pointer.Cancel` in pointer event filters and reset orbit, pan, marquee, and gizmo drag state on `case pointer.Cancel:`.
3. **1:1 projected gizmo drag & coalesced single-Undo:** Project cursor delta onto the active world axis in screen space so gizmo movement tracks the pointer 1:1 regardless of camera distance or angle, and coalesce the entire gizmo drag into a single Undo command on pointer release rather than pushing per-frame history entries.
4. **Outward CCW fuselage winding, metallic-gated `mesh.frag`, and X-Ray `pick.frag`:** Fuselage lofts must emit outward-facing CCW triangles; `mesh.frag` gates environment reflections strictly by `metallic` so matte/dielectric skins never show fake-metal stripes; `pick.frag` discards translucent outer OML writes in X-Ray mode so internal hardware assemblies remain directly pickable.
5. **Never hold `ipcMu` across GPU renders or picks:** `internal/ui/ipc/server.go` and `human.go` snapshot state under `ipcMu`, release `ipcMu`, and run Vulkan renders, `PickAt`, `PickRect`, PNG encoding, and disk I/O lock-free to prevent UI deadlocks.
6. **Single-pass marquee picking:** Use `vk.PickRect(x0, y0, x1, y1)` for box selection instead of calling `PickAt` in a pixel loop.

## Local Hyprland Launch (BenQ `HDMI-A-1` Fullscreen)

When launching Aperture for visual QA on Cinder's dual-monitor workstation, target the BenQ display (`HDMI-A-1`) fullscreen:

```bash
hyprctl dispatch exec "[monitor HDMI-A-1; fullscreen] nix develop --command go run ./cmd/aperture -ref=5thgen -allow-human-mcp"
```
