# The Arrow (`Arrow-X1`) — Supersonic Cranked-Arrow Stealth Interceptor

`The Arrow` (`arrow-x1`) is a built-in supersonic cranked-arrow delta stealth demonstrator in Aperture (`pkg/refdata.ArrowX1`), featuring a `17.40 m` needle-nosed chined stealth forebody, flush gold-ITO bubble canopy, forward maneuver canards (`42°` sweep), a sharp cranked-arrow delta main wing (`62°` inboard strake blending to `43°` outer arrow wing, `+2.5°` dihedral, `12.0 m` span, `44.78 m²` area), twin side-chined S-duct intakes, dual GE F414-GE-400 class TVC afterburning turbofans, and twin `24°`-canted vertical fins carrying the transparent-background golden laurel emblem (`arrow_fin_logo.png`) on both outer faces.

## Verified Engineering Metrics

| Metric | Verified Value |
| :--- | :--- |
| **DFM Buildability** | `BUILDABLE` — `0` blockers, `0` warnings (`BG-1..BG-8`, `BUILD-PROP`, `BUILD-FUEL`, `BUILD-SYS`, `BUILD-GEOM-005`, `BUILD-GEOM-006` all PASS) |
| **Static Stability** | Static Margin `+7.13% MAC` (`CG FS 10.98 m`), `CL_alpha = 4.007 /rad`, `Cn_beta = +0.0766 /rad` |
| **Aerodynamic Polar** | Subsonic cruise `L/D = 12.80` (`M 0.85`, `10 km`); Supersonic cruise `L/D = 3.52` (`M 1.60`, `12 km`) |
| **6-DOF + VehicleSim** | Cold & Dark -> Master Batt -> Avionics -> Fuel Pumps -> 207 bar Hyd Pump -> Twin Engine Start -> Flaps `15°` -> Full Throttle (`>= 150 kN`); level cruise drift `0.05 m`, pitch/roll climb `+128.0 m` (`maxP = 6.9°/s`, `maxQ = 13.5°/s`), real fuel burn `7.92 kg`, CG shift `0.0002 m` |
| **Materials & Packaging** | `IM7/8552 Carbon/Epoxy (Quasi-Iso)`, `Ti-6Al-4V (STA)`, `Al 7050-T7451`; 16 OEM/ATA internal assemblies (`AN/APG-77` AESA, `EOTS`, `ACES II`, `FC-H7`, conformal L/C/R fuel tanks + manifold, 5,000 PSI hydraulic pump/manifold/servos, tricycle retractable gear, twin DSI S-ducts, twin `F414-GE-400` + TVC nozzles) |

## Files

- [`arrow_x1.aperture`](arrow_x1.aperture) — Portable Aperture project bundle (`aperture -open examples/arrow-x1/arrow_x1.aperture`).
- [`arrow_fin_logo.jpg`](arrow_fin_logo.jpg) / [`arrow_fin_logo.png`](arrow_fin_logo.png) — Source emblem and transparent-background `512×512` gold fin decal.
- [`arrow_x1_hero.png`](arrow_x1_hero.png) — `1600×1000` Hardware Vulkan 4× MSAA PBR 3/4 hero render.
- [`arrow_x1_fin_closeup.png`](arrow_x1_fin_closeup.png) — `1600×1000` Hardware Vulkan 4× MSAA close-up of the twin canted vertical fins and golden emblem.
