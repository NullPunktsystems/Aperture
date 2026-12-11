---
name: aperture-mcp-qa
description: Use when working on Aperture's 97-tool MCP server, live IDE Unix socket IPC, --human-mode usability testing, or the pkg/vv aerospace verification suite.
---

# Aperture MCP Server, Human-Mode QA, and V&V

## 97-Tool MCP Server (`cmd/aperture-mcp`, `pkg/mcp`)

Aperture ships a pure-Go Model Context Protocol (`2025-03-26`) server with **97 registered tools** in `pkg/mcp/registry.go` across 21 categories (`flight` 10, `geometry` 8, `blueprint` 8, `aero` 8, `debug` 7, `workspace` 6, `radar` 6, `hardware` 6, `aerocomp` 5, `structures` 4, `mdao` 4, `livery` 4, `kinematics` 4, `evo` 4, `visual` 2, `propulsion` 2, `plm` 2, `jobs` 2, `modeling` 2, `render` 2, `allowables` 1). The `hardware` category includes `mechatronics_assembly_edit` (internal structural frames, ISO/AN fasteners, kinematic joints, mounted `.np-board` PCBs) and `hardware_control_api` (authentic real-world bus protocols, wire addresses/labels/PGNs/DTIDs, rates, and failsafe specs for all 154 catalog parts and active aircraft layouts), `flight` includes `controller_bench_test` and `controller_export_c99` (transpiling scripts + real-life C99 HAL drivers `np_hw_hal.h` bound to every installed part via `gongjang-core/pkg/hwproto`), `modeling` includes `aircraft_new_blank` and `aircraft_certify_build`, and `render` provides `render_cycles_studio` and `render_showcase_video`.

| Mode / Transport | Command / Flag | Notes |
| :--- | :--- | :--- |
| Headless stdio (default) | `go run ./cmd/aperture-mcp --stdio [--project dir]` | Logs strictly to `os.Stderr` so NDJSON stdout stays clean |
| Streamable HTTP/SSE | `go run ./cmd/aperture-mcp --http 127.0.0.1:8765 --auth-token "$APERTURE_MCP_TOKEN"` | Serves `/mcp`; reads `APERTURE_MCP_TOKEN` env var by default; enforces strict exact-host `Origin` validation |
| Live IDE Attached Mode | `go run ./cmd/aperture-mcp --stdio --attach-ide [--socket path]` | Auto-discovers `$XDG_RUNTIME_DIR/aperture/ide-*.sock` via `mcp.DiscoverIDESocket()`; wraps `livebackend.New()` inside `IDEAttachedBackend` via `NewIDEAttachedBackendWithBase` |
| Human-Interaction QA | `--human-mode` on `aperture-mcp` (or per-call `"human_mode": true`) AND `-allow-human-mcp` on `aperture` | Missing MCP opt-in fails locally with `ErrInvalidParameter` (`pkg/mcp/human_mode.go`); missing IDE `-allow-human-mcp` returns IPC `-32010` (`rpcErrHumanDisabled`) |

Headless execution runs through `pkg/mcp/livebackend`. In Live IDE Attached Mode (`cmd/aperture-mcp/main.go`), `IDEAttachedBackend` wraps `livebackend.New()` via `NewIDEAttachedBackendWithBase` and syncs bidirectionally with `internal/ui/ipc/server.go` over NDJSON JSON-RPC 2.0 (`ide.get_model` / `ide.sync_model` in `pkg/mcp/ipc_client.go`), updating `app.Controller.SetModel` and `SetHardwareLayout` on every mutation (fallback socket path when `XDG_RUNTIME_DIR` is unset: `<TempDir>/aperture-<uid>/ide-<pid>.sock`).

## Spatial Feedback & Closed-Loop Plane-Building Contract

### Automatic Spatial Feedback (`pkg/mcp/livebackend/spatial_feedback.go`, `rich_telemetry.go`)

Five geometry and packaging mutation tools attach a rich `SpatialFeedback` payload (`LiveBackend.AttachSpatialFeedback`, forwarded by `IDEAttachedBackend.AttachSpatialFeedback`): `wing_upsert`, `fuselage_upsert`, `hardware_place_or_move`, `engine_configure_cycle`, and `control_surface_upsert` (and `aircraft_inspect` exposes the same deep geometric/balance/clearance tables in `summary`/`full` modes). Every response includes:

- `part_bbox_m`: exact CAD-frame axis-aligned bounding box (`min`, `max` in meters) of the mutated part.
- `component_envelopes`: per-component exact 3D spatial envelope (`bbox_min`, `bbox_max`, `centroid`, `span_m`, `length_m`, `max_width_m`, `max_height_m`, `shell_thickness_mm`, `rotation_deg`) for every wing, fuselage, nacelle, and hardware item.
- `fuselage_envelope_at_x` & `fuselage_station_profile`: primary fuselage cross-section samples (`station`, `x_m`, `half_width_y_m`, `top_z_m`, `bottom_z_m`, `inside_x_range`) plus 10% axial envelope station profile.
- `wing_station_coords`: exact 3D `(X_LE, Y, Z)` and `(X_TE, Y, Z)` spanwise coordinates, sweep, dihedral, and airfoil thickness per wing station.
- `balance_and_performance` & `aero_stability_breakdown`: CG X, AC X, Neutral Point X, MAC, static margin %, wing loading `W/S`, `T/W` (dry & afterburner), wetted area, fineness ratio, aspect ratio, inlet recovery / thrust scale / TSFC factor, power & thermal margins, fuel-burn CG shift, per-surface lift/drag/NP contributions (`main_wing`, `canard`, `hstab`, `vtail`), control-surface authority/trim deflection margins, plus an actionable `flyable_verdict` with numeric cm `fix_hint`.
- `hardware_clearances`, `plumbing_summary` & `propulsion_airflow_report`: signed OML skin clearance (`min_skin_clearance_mm`, `oml_clearance_m`, `fits_inside_oml`) and nearest-neighbor gap (`nearest_part_id`, `gap_mm`, `nearest_gap_m`) for every placed hardware item (evaluated against both fuselages and nacelles), plus end-to-end intake face → duct path → compressor → nozzle exit vector & thermal plume cone centerline coordinates with closest structure distance, predicted skin temperature (`K`) vs material melt limit (`K`), and `exhaust_plume_hazards`.
- `buildability` & `feasibility_summary`: DFM physical buildability summary (`status`, `buildable`, `blocker_count`, `failing_component_ids`, and `blockers` with numeric `fix_hint`) plus one-shot feasibility verdict (`will_it_fly`, `will_it_build`, `thermal_safe`, `airflow_connected`, `verdict`, `top_risks`, `recommended_next_edits`), also attached to `hardware_layout`, `hardware_audit_packaging`, `blueprint_validate_dfm`, `aero_vlm_run`, `aero_drag_buildup`, `aero_panel_run`, `flight_trim`, `ide_debug_state`, and `aircraft_certify_build`.
- `physics_pulse`: instant mass, CG X, static margin %, T/W ratio, and `hardware_clashes` count.

### Certification Gate (`aircraft_certify_build`, `pkg/mcp/livebackend/certify.go`)

`aircraft_certify_build` evaluates three gates (`buildability`, `aero_stability`, and 6-DOF cruise `flight_trim`), runs linearized 6-DOF stability & MIL-STD-1797 flying-qualities evaluation (`flying_qualities`: `short_period_zeta`, `phugoid_zeta`, `static_margin_pct`, `mil1797_overall_level`, `modes`), renders a `1280x720` 2×2 4-view visual contact sheet PNG (`contact_sheet.png`, plus optional inline base64 via `return_inline_base64`), and returns `certifiable`, `checks`, `buildability`, `physics_pulse`, `flying_qualities`, `contact_sheet_png`, `png_sha256`, and actionable `fix_hints`.

### Complex Multi-Body Fighter Geometry Over MCP

- `fuselage_upsert`: supports `symmetry: "xz_mirror"` (atomically creates/updates `<id>` and `<id>_mirror` for twin dorsal/cheek engine nacelles), freeform `contour_yz` cross-section vertex arrays, `open_loop` / `open_arc_start_deg` / `open_arc_end_deg`, and `open_nose` / `open_aft` shrouds.
- `wing_upsert`: supports negative forward sweep down to `-45°`, close-coupled canards (`role: "canard"`), and outward-canted twin vertical tails (`role: "vtail"` with `dihedral_deg` and `symmetry: "xz_mirror"`).
- `ide_debug_control`: supports `shading` enum `["matte", "wire", "cp", "rcs", "xray", "pathtrace"]` to switch the live IDE viewport directly into X-Ray or Live Vulkan Compute GPU Path Tracing.

### Mandatory Closed-Loop MCP Plane-Building Contract

Follow this loop whenever building or modifying an aircraft over MCP:

1. **Mutate:** Upsert fuselage, wings, control surfaces, engines, or hardware (`fuselage_upsert`, `wing_upsert`, `control_surface_upsert`, `engine_configure_cycle`, `hardware_place_or_move`).
2. **Read spatial feedback:** Inspect `fuselage_envelope_at_x` and `buildability` returned on the mutation response before placing the next part; apply any `fix_hint` coordinate adjustment before continuing.
3. **Certify:** Call `aircraft_certify_build` once airframe, propulsion, and hardware are in place.
4. **Inspect visually:** Open the `1280x720` 2×2 4-view `contact_sheet_png` and check for detached surfaces, clipping, or inverted geometry.
5. **Loop until green:** Apply `fix_hints` and repeat steps 1–4 until `aircraft_certify_build` reports `certifiable: true` with zero blockers.

## Blank Starter and Hardware Tool Guarantees

- `aircraft_new_blank` initializes a 0-part blank model (`kinematics.NewBlankAircraft`) with empty hardware (`hardware_count: 0`).
- `hardware_catalog` searches all 98 OEM/ATA entries (including `wing_pylon_launcher` underwing pylons + LAU-128 slider rails, air intake tunnels, exhaust shrouds, and fuel pipe manifolds) with `category`, `manufacturer`, `ata_chapter`, `store_type`, and free-text `query` filters.
- `hardware_place_or_move` supports `action="clear_all"` alongside `add`, `move`, `remove`, `set_fuel`, and `set_symmetric`, and returns a coupled engine cycle summary when placing or editing an OEM engine.
- `engine_configure_cycle` accepts an optional OEM `catalog_id` (for example `f135_pw_100`) to seed thermodynamic cycle parameters, manufacturer metadata, and `nozzle_style` defaults via `hardware.EstimateCycleFromTurbineParams`.
- `render_cycles_studio` (`Category: "render"`, `Risk: RiskCompute`) renders the active live aircraft, hardware, air tunnels, fuel pipes, and 4,332-tri industrial CAD engines via headless Blender 5.1+ Cycles (`preset`: `studio_dark|hangar_daylight|tarmac_sunset|xray_cutaway`, `width`, `height`, `samples`, temp-contained `output_path`, `yaw_deg`, `pitch_deg`, `return_inline_base64`) and returns `png_path`, `device_used`, `blender_version`, `duration_ms`, and `triangle_count`.
- `render_showcase_video` (`Category: "render"`, `Risk: RiskCompute`) exports or renders a 360° orbital articulated studio MP4 video (`backend`: `colab|cycles|bundle`, `colab_gpu`: `T4|L4|G4|A100|H100`, `choreography`: `showcase_360|control_sweep|turntable_360`, `preset`, `width`, `height`, `fps`, `duration_sec`, `samples`, `include_gear`, temp-contained `output_path`) articulating all physically separated flaps, slats, differential ailerons, elevators, and twin V-tail ruddervators about their exact swept 3D hinge axes.
- `aircraft_inspect` reports `hardware_count` alongside component and reference geometry summaries.
- **Parameter & IPC Hardening:** `comp_isar_image` and `evo_*` enforce strict numeric/iteration bounds; `airfoil_id` inputs are validated against traversal/invalid characters; `ipc.Server.Close()` actively closes tracked client connections so shutdown never hangs.

## Human-Interaction Usability Mode (`--human-mode` / `-allow-human-mcp`)

Implemented across `pkg/mcp/human_mode.go`, `internal/ui/ipc/human.go`, and `internal/ui/panels/human_driver.go`. Exposes two MCP tools:

### 1. `ide_human_interact`
Injects real pointer, scroll, keyboard, and tab actions (single action or batch up to 64 steps, max 200 drag interpolation steps) and returns `HumanTelemetryReport`.

- **Supported actions:** `click`, `orbit_drag`, `pan_drag`, `scroll_zoom`, `marquee_select` (multi-select box), `gizmo_drag` (emits a warning when called with an empty selection), `key` (case-insensitive: `delete`/`backspace`, `ctrl+z`, `ctrl+y`, `esc`, `f`, `x`, `w`), `switch_tab` (`tab` enum: `cad`, `aero`, `prop`, `struct`, `radar`, `fly`, `evo`, `blueprint`, `plm`), `set_shading`, `set_ref`.
- **Telemetry returned (`HumanTelemetryReport`):**
  - Camera pose `before` and `after` (`distance`, `yaw_deg`, `pitch_deg`, `target`), `viewport_width`, `viewport_height` (persisted across calls, with a mismatch warning from `resolveHumanViewportDims` when requested dimensions differ), `selected_ids`, `component_count`, `active_tab`, `shading`, `xray`, `renderer_backend`, `frame_time_ms`, `action_latency_ms`, `screen_bboxes`, `warnings`, `buildability_status` (`BUILDABLE`/`WARNINGS`/`UNBUILDABLE`), and `buildability_blockers`.
  - `energies` (`HumanEnergiesTelemetry`): `kinetic_energy_mj`, `potential_energy_mj`, `total_mechanical_energy_mj`, `specific_energy_m`, `specific_excess_power_mps`, `battery_energy_kwh`, `fuel_energy_mj`.
  - `physics` (`HumanPhysicsTelemetry`): `mass_kg`, `cg_x_m`, `static_margin_pct`, `lift_to_drag`, `cl`, `cd`, `frontal_rcs_dbsm`, `thrust_kn`, `tw_ratio`, `power_margin_kw`, `thermal_margin_kw`, `packaging_clashes`, `dfm_blockers`.
  - Optional `screenshot` (`HumanScreenshotInfo`) with `non_blank`, `pixel_stddev`, and `distinct_colors`.

### 2. `ide_human_usability_audit`
Runs 11 automated PASS/FAIL usability and CAD kernel checks (7 live IDE interaction checks plus 4 automated kernel/CAD QA gates in `pkg/mcp/human_audit.go`) and captures verification screenshots:

1. `zoom_scroll`
2. `orbit_and_pan_feel`
3. `pick_and_gizmo_drag`
4. `marquee_box_select`
5. `delete_undo_roundtrip`
6. `shortcuts_and_xray`
7. `visual_and_energy_sanity`
8. `blank_empty_check`: verifies `aircraft_new_blank` starts with 0 airframe components and 0 hardware items
9. `delete_all_zero_ghost_check`: verifies deleting all parts leaves zero ghost meshes, zero hardware items, and clean state
10. `catalog_spawn_all_categories_check`: verifies all 98 OEM/ATA catalog entries across all 7 categories spawn and couple cleanly
11. `blueprint_lossless_svg_check`: verifies exported SVG blueprints emit crisp layered vector groups (`outline`, `stations`, `dimensions`, `titleblock`) with no embedded raster fallback

### Security Guardrails for Human Mode
- **Dual opt-in:** Disabled by default on both IDE (`-allow-human-mcp`) and MCP (`--human-mode` CLI flag or per-call `"human_mode": true`). Missing MCP opt-in returns `ErrInvalidParameter` locally before touching IPC; missing IDE `-allow-human-mcp` returns IPC `-32010` (`rpcErrHumanDisabled`).
- **Temp-dir symlink containment:** `verifyTempContainedPath` in `internal/ui/ipc/human.go` resolves existing path ancestors with `filepath.EvalSymlinks` and rejects any screenshot path or `output_dir` escaping `/tmp` or `os.TempDir()` (default directory: `<TempDir>/aperture-human-audit`).
- **Lock hygiene:** GPU picks and renders execute outside `ipcMu`. Screenshot dimensions cap at `2560x1440` (`maxHumanScreenshotDim = 2560`, `maxHumanScreenshotPx = 2560*1440`).

## Verification and Validation Suite (`pkg/vv`)

| Path | Scope |
| :--- | :--- |
| `pkg/vv/{gci,golden,tolerance,vv}.go` | Grid Convergence Index (GCI), golden baselines, tolerance checks |
| `pkg/vv/verify/phase0_truth_test.go` | Deterministic `RevisionID` and provenance hashing under `GOMAXPROCS=1` vs `N` |
| `pkg/vv/verify/aero_vv_test.go` | Reference aircraft aerodynamic polars and VLM checks |
| `pkg/vv/verify/flight_prop_vv_test.go` | 6-DOF trim, stability modes, and propulsion cycle benchmarks |
| `pkg/vv/verify/radar_stealth_vv_test.go` | RCS polar, edge alignment, and BVR detection benchmarks |
| `pkg/vv/verify/blueprint_mcp_render_vv_test.go` | Blueprint export, MCP tools, and headless rendering checks |
| `pkg/vv/verify/dossier_e2e_test.go` | End-to-end aircraft engineering dossier verification |

## Verification Commands

```bash
nix develop --command go test -race -count=1 ./pkg/mcp/... ./internal/ui/ipc/...
nix develop --command go test -race -count=1 ./pkg/vv/...
```
