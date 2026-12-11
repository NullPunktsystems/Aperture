# Nara-X1 — Rhomboid Diamond Joined-Wing Supersonic Stealth Demonstrator

`Nara-X1` is a certified reference aircraft built in Aperture, featuring a closed **3D Rhomboid Diamond Joined-Wing (Prandtl Minimum-Induced-Drag Box-Wing Truss)**: a `+33°` aft-swept lower main wing (`+6.0°` dihedral) physically locked in 3D space to a `-25°` forward-swept upper aft wing (`-14.9°` anhedral) suspended from twin `28°`-canted dorsal pylon fins, blended with a `17.8 m` chined waverider lifting-body fuselage, frameless gold-ITO bubble canopy, twin DSI side intakes with buried S-ducts, and dual **GE F414-GE-400** afterburning turbofans with exposed 18-petal C-D nozzles.

## Certified Engineering Summary

| Metric | Verified Value |
| :--- | :--- |
| **DFM Buildability** | `BUILDABLE` — `0` blockers, `0` warnings (`0` AABB clashes, `0` OML protrusions, `0` thermal plume hazards) |
| **MCP Certification Gate** | `CERTIFIABLE` — `3/3` (`buildability`, `aero_stability`, `flight_trim`), verdict `FLIGHT_READY` |
| **Built-Up Mass & CG** | `13,345.0 kg` (68% internal fuel + 21 OEM/ATA hardware assemblies), CG `FS 10,664 mm` |
| **Aerodynamics & Stability** | `L/D = 11.47` (trim @ M 0.90 / 10 km), Static Margin `+10.83% MAC` (`NP FS 11,044 mm`), `AR = 5.42` |
| **Propulsion & Airflow** | `2× GE F414-GE-400` (`124.6 kN` dry / `195.8 kN` AB, `T/W = 0.95 / 1.50`), continuous DSI S-duct → engine → flush 18-petal C-D nozzle |
| **Stealth, FSI & Aerothermal** | Frontal RCS `-30.05 dBsm`, 2D ISAR `32×32` (`0.100 × 0.108 m` res, `6` 3D hotspots), M 1.6 FSI converged in 5 iters (`0.346 m` tip deflection, `q/qD = 0.460`), M 2.0 aerothermal `PASS` across all 4 zones (`94–112 °C`, `> +364 K` Ti-6Al-4V margin) |
| **6-DOF Flight & Control** | Verified 6.0 s RK4 6-DOF maneuver (`p_max = 54.8°/s`, `q_max = 16.4°/s`, `r_max = 7.3°/s`) across articulated inboard flaps, outboard ailerons, joined-wing elevators, and twin ruddervators |
| **Internal & External OEM Suite** | `AN/APG-77` AESA radar, `EOTS/IRST`, `ACES II` + HUD cockpit, `M61A2` 20mm Vulcan cannon, retractable refueling probe, conformal fuel cells + Ti manifold, `5,000 PSI` hydraulic reservoir, bleed-air ducts, ventral AMRAAM bay, `AN/ALE-47` countermeasures, retractable nose & main gear, dorsal speedbrake, arresting tailhook, and Moog EHA servos |

## Files in This Folder

- [`nara_x1.aperture`](nara_x1.aperture) — Complete portable Aperture project bundle (joined-wing airframe geometry, shell/skin thickness gauges, 21 OEM hardware subsystems, and Have Glass V + 512 px transparent-alpha gold emblem livery). Open directly with `aperture -open examples/nara-x1/nara_x1.aperture`.
- [`index.html`](index.html) — Self-contained offline Engineering Review & ISO 128 Blueprint Dashboard. Open in any browser for native-vector pan/zoom across all 33 lossless SVG sheets (click any part, press `Esc` to return).
- [`nara_x1_interactive_blueprints.zip`](nara_x1_interactive_blueprints.zip) — Portable ZIP archive of the HTML portal, BOM, and all 33 SVG drawings.
- [`blueprints/`](blueprints/) — All 33 lossless ASME Y14.5-2018 / ISO 128-20 SVG engineering sheets (`00_general_arrangement.svg` through `32_systems_plumbing_bom.svg`), including multi-body cross-sections, airfoil cuts, 3D-to-2D HLR per-part hardware plans, Aero Loads / Area Rule / `V-n` sheet, and Systems & Plumbing plan.
- [`cad/`](cad/) — Verified production CAD exports: **STEP AP242** (`nara_x1.step`), **IGES 5.3** (`nara_x1.igs`), **Wind-Tunnel 3MF** (`nara_x1_windtunnel.3mf`), and **glTF 2.0** (`nara_x1.gltf`).
- [`certify_report.json`](certify_report.json), [`advanced_analysis_report.json`](advanced_analysis_report.json), [`parts_index.json`](parts_index.json), [`parts_list.csv`](parts_list.csv) — Machine-readable MCP certification report, 7-suite multidisciplinary verification telemetry (MAP-Elites + 7-Model Neural Suite, 2D ISAR, Aeroelastic FSI, Mach 2.0 Aerothermal, Airfoil Lab, Sizing, Composite Ply-Book, CMM, 6-DOF Flight), part manifest, and BOM.
