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
| Linux CGO backend | `pkg/render/gpuvk/gpuvk_linux.go` | Embeds 8 `.spv` shaders via `//go:embed`, prefers `VK_PHYSICAL_DEVICE_TYPE_DISCRETE_GPU`, exposes `Render`, `PickAt`, and single-pass `PickRect` |
| Headless/non-Linux stub | `pkg/render/gpuvk/gpuvk_stub.go` | Build tag `//go:build !linux || !cgo`; returns `ErrUnavailable` so `CGO_ENABLED=0` binaries compile cleanly |
| Software fallback | `pkg/render/swrast/` | Parallel band rasterizer with 2x2 SSAA, FXAA, Wu AA lines, and X-Ray cutaway when Vulkan ICD is absent |
| Camera, Scene, Pick, Colormap | `pkg/render/{camera,scene,pick,colormap}` | Orbit/pan/zoom camera, scene graph, ID picking, viridis/turbo/coolwarm/inferno colormaps (`pkg/geom/mesh` owns meshes) |

### Vulkan 1.4 4× MSAA PBR Visuals (`pkg/render/gpuvk/shaders/{mesh.frag,bg.vert,bg.frag,line.frag}`)

Hardware rendering runs at `~0.43 ms/frame` on an RX 9060 XT and includes:

- **Aerospace surface detail (`mesh.frag`):** Tri-planar `fwidth()`-filtered panel seams and close-range recessed rivet rows, longitudinal brushed bare-metal grain with deterministic per-panel tonal hash, matte RAM micro-roughness (metallic-gated so dielectrics show zero chrome stripes), Gold-ITO Schlick Fresnel canopy glass, contact ambient occlusion with an elliptical ground shadow quad, and Narkowicz ACES filmic tone mapping.
- **Selection & buildability highlights (`mesh.frag`, `pkg/render/scene/scene.go`):** Selected components render a post-tonemap warm amber-gold (`#FACC15` / `#F59E0B`) Fresnel silhouette rim and `fwidth(N)` crease lines, while detached or failing parts retain the `#DC2626` crimson warning tint and rim.
- **Studio & daylight backdrops (`bg.vert`, `bg.frag`, `line.frag`):** Precision Dark renders a deep charcoal studio backdrop with horizon glow and radial key vignette; Technical Daylight renders a Rayleigh/Mie atmospheric sky-to-tarmac horizon; `line.frag` applies radial and `fwidth()` grazing-angle fade to the ground grid.

### Recompiling GLSL 450 Shaders

Shaders live in `pkg/render/gpuvk/shaders/` (`bg`, `mesh`, `line`, `pick`, each `.vert` and `.frag`). After editing any `.vert` or `.frag` file, recompile `.spv` binaries inside the Nix devShell:

```bash
nix develop --command bash -c 'for f in pkg/render/gpuvk/shaders/*.{vert,frag}; do glslangValidator -V "$f" -o "$f.spv"; done'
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
- **Floating HUD plates (`internal/ui/panels/panels.go`, `internal/ui/components/ide.go`):** Bottom-center action plate (`Select | + Add Part | + Hardware | Loop 2D | Undo | Redo`) and bottom-right mode/snapping strip (`Mirror | Snap | Wire | X-Ray | Fit | Cp | RCS`) float over the canvas via `components.FloatingHUDPlate` and `34dp` `components.HUDActionButton`. `+ Add Part` opens a minimal airframe geometry popover (`Fuselage / Body`, `Wing / Surface`, `Canopy / Cockpit`), and `+ Hardware` opens a dedicated 5-category Hardware & Systems Picker (`Engines`, `Avionics`, `Fuel`, `Cockpit`, `Weapons`).
- **Right slider inspector (`internal/ui/panels/ide_docks.go`, `internal/ui/components/ide.go`):** Full-height `356dp` scrollable inspector built from `32dp` `components.FlyoutCategoryHeader` (`13.5sp` SemiBold), `50dp` `components.FlyoutSliderRow` (`13sp`), and `32dp` `PropRow*` rows (`13sp`) with strict `layout.W` + `layout.Middle` vertical centering.
- **Interactive 2D Cross-Section Loop Editor (`internal/ui/panels/loop_editor.go`, `pkg/render/scene/scene.go`):** Left-docked `330dp` fuselage cross-section editor (`ID: "loop_editor"`) featuring 16 draggable numbered vertices (`12sp` radially cleared labels), station stepper (`Prev`/`Next`), `X Mirror` and `Y Mirror` toggles, topology actions (`Delete`, `Split`, `Extrude`, `Add Loop`), `Copy`/`Paste`/`Apply`/`Auto`, and live synchronization with a glowing `#E879F9` magenta 3D station ring in the viewport.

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
