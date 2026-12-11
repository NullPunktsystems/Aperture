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
- [`index.html`](index.html) — Self-contained offline Engineering Review & ISO 128 Blueprint Dashboard. Open in any browser to inspect the Feasibility Verdict KPI strip, System Fit checklist, and pan/zoom across all 33 lossless SVG sheets (click any part, press `Esc` to return).
- [`daphne_02_interactive_blueprints.zip`](daphne_02_interactive_blueprints.zip) — Portable ZIP archive of the HTML portal, BOM, and all 33 SVG drawings.
- [`blueprints/`](blueprints/) — All 33 lossless ASME Y14.5 / ISO 128 SVG engineering sheets (`00_general_arrangement.svg` through `32_systems_plumbing_bom.svg`), with 2D HLR wing-root clipping, Side-Elevation bulkhead cuts `1-1..6-6`, Top-Planform streamwise airfoil cuts `A-A..C-C`, Front + Aft Z-occluded views, Engineering Feasibility & Verification Matrix, CG + NP datum markers, and 45°-hatched per-part ISO sections.
- [`parts_index.json`](parts_index.json), [`parts_list.csv`](parts_list.csv), [`certify_report.json`](certify_report.json) — Machine-readable part manifest, BOM, and full MCP certification telemetry.
