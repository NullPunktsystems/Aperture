# Daphne-02 — Forward-Swept Canard Stealth Interceptor (Block 2)

`Daphne-02` is a certified reference aircraft built in Aperture, combining a `-26°` forward-swept aeroelastic composite wing, `+36°` close-coupled canards, twin `34°`-canted V-tails, aft tailerons, a 13-station sculpted chined twin-hump fuselage with pointed tail sting, an open-loop recessed cockpit with frameless gold-ITO bubble canopy, and flush-mated twin Eurojet EJ200 afterburning turbofans.

## Certified Engineering Summary

| Metric | Verified Value |
| :--- | :--- |
| **DFM Buildability** | `BUILDABLE` — `0` blockers, `0` warnings (`0` AABB clashes, `0` OML protrusions) |
| **MCP Certification Gate** | `CERTIFIABLE` — `3/3` (`buildability`, `aero_stability`, `flight_trim`) |
| **Built-Up Mass & CG** | `16,074.0 kg` (85% internal fuel + full OEM hardware), CG `FS 10,981 mm` |
| **Aerodynamics & Stability** | `L/D = 9.24` (trim @ M 0.90 / 10 km), Static Margin `+14.49% MAC` (`NP FS 11,651 mm`) |
| **Handling Qualities** | `MIL-STD-1797 Level 1` (Short-Period `ζ = 0.384`, Dutch Roll `ζ = 0.130`) |
| **Propulsion & Airflow** | `2× Eurojet EJ200` (`120 kN` dry / `180 kN` AB, `T/W = 0.84 / 1.27`), continuous Caret/DSI intake → engine → flush 18-petal C-D nozzle |
| **Internal & External OEM Suite** | `AN/APG-77` AESA radar, `EOTS/IRST`, `ACES II` + HUD cockpit, `M61A2` 20mm 6-barrel Vulcan cannon + 511-rd drum, retractable refueling probe, conformal fuel cells + Ti manifold, `5,000 PSI` hydraulic reservoir, bleed-air ducts, `3.85 m` ventral AMRAAM bay, `AN/ALE-47` countermeasures, nose & main retractable gear, dorsal speedbrake, arresting tailhook, Moog EHA servos, and wingtip `LAU-128` missile rails |

## Files in This Folder

- [`daphne_02.aperture`](daphne_02.aperture) — Complete portable Aperture project bundle (airframe geometry, shell/skin thickness gauges, 22 OEM hardware subsystems, and custom Have Glass V + 512 px GPU emblem livery). Open directly with `aperture -open examples/daphne-02/daphne_02.aperture`.
- [`index.html`](index.html) — Self-contained offline Engineering Review & ISO 128 Blueprint Dashboard. Open in any browser to inspect the Feasibility Verdict KPI strip, System Fit checklist, and native-vector pan/zoom across all 34 lossless SVG sheets (click any part, press `Esc` to return).
- [`daphne_02_interactive_blueprints.zip`](daphne_02_interactive_blueprints.zip) — Portable ZIP archive of the HTML portal, BOM, and all 34 SVG drawings.
- [`blueprints/`](blueprints/) — All 34 lossless ASME Y14.5-2018 / ISO 128-20 SVG engineering sheets (`00_general_arrangement.svg` through `33_systems_plumbing_bom.svg`), including:
  - Clean external General Arrangement with Datums `A`/`B`/`C`, vector GD&T Feature Control Frames, thick `0.60 mm` phantom cutting-plane lines (`1-1..6-6`, `A-A..C-C`), true multi-body fuselage + canopy + twin-nacelle cross-sections at uniform scale, engineering airfoil profiles (chord, mean camber, incidence, spars), top-level BOM above the Title Block, and top-right Revision History Block.
  - True 3D-to-2D HLR + planar `SECTION A-A` per-part hardware blueprints projected directly from the 35 embedded Blender 5.1.1 3D CAD meshes (4-view Side/Top/Front/Isometric + hatched section + mechanism arcs).
  - [`32_aero_loads_area_rule_vn.svg`](blueprints/32_aero_loads_area_rule_vn.svg) — Physics-driven Supersonic Area Rule (`A(x)` vs Sears-Haack / Eminton-Lord), Mach 2.0 Shock-Expansion `Cp(x/c)`, `V-n` Flight Envelope + Transonic Buffet boundary, and aero-load-driven wing bending-moment / rib schedule.
  - [`33_systems_plumbing_bom.svg`](blueprints/33_systems_plumbing_bom.svg) — Full-scale `1:75` internal packaging, air tunnels, thermal plume clearance, and fuel plumbing routing plan with exterior numbered callout balloons and 3 bordered ISO schedules.
- [`parts_index.json`](parts_index.json), [`parts_list.csv`](parts_list.csv), [`certify_report.json`](certify_report.json) — Machine-readable part manifest, BOM, and full MCP certification telemetry.
