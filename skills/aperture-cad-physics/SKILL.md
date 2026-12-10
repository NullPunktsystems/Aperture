---
name: aperture-cad-physics
description: Use when editing or debugging Aperture geometry, aerodynamics, propulsion, structures, flight dynamics, stealth radar, hardware packaging, materials, livery, or kinematics under pkg/.
---

# Aperture CAD and Physics Kernel

## Core Principle

Every solver under `pkg/` runs pure Go with zero UI dependencies (`CGO_ENABLED=0`) and operates strictly in SI units (`pkg/units`). UI display units convert at the presentation boundary only.

## Package Map (`pkg/`)

| Domain | Packages | Responsibility |
| :--- | :--- | :--- |
| Foundation (Layer 0) | `pkg/units`, `pkg/math3d`, `pkg/coord` | SI unit conversions, 3D vectors/matrices/quaternions, CAD vs Body vs Wind vs NED frames |
| Model and Reference | `pkg/model`, `pkg/refdata`, `pkg/mass`, `pkg/atmo` | Content-addressed `AircraftModel` (`RevisionID`), 6 reference presets (`blank` via 0-part `kinematics.NewBlankAircraft`, `c172`, `b747`, `f16`, `hale`, `5thgen`), freeform `FuselageSection.ContourYZ` (32-pt), `OpenAft`/`OpenNose` shrouds, mixed `OpenLoop`/`OpenArcStartDeg`/`OpenArcEndDeg`/`ShellThicknessM` recessed cockpit bays, `Role: "canopy"` hollow cockpits, `WingSection.OffsetCAD`, `FuselageSpec.SortSections`, mass/CG/inertia tensor, ISA atmosphere |
| Parametric Geometry | `pkg/geom`, `pkg/geom/airfoil`, `pkg/geom/component`, `pkg/geom/io`, `pkg/geom/mesh`, `pkg/geom/nurbs` | NACA/SC(2)/biconvex airfoils, wing/fuselage/tail/intake/store components, NURBS surfaces, watertight triangle meshes, STL/OBJ/IGES I/O |
| Aerodynamics | `pkg/aero`, `pkg/aero/l0`, `pkg/aero/l1`, `pkg/aero/l2`, `pkg/aero/l3`, `pkg/aero/highspeed`, `pkg/aero/cfd`, `pkg/aero/surrogate`, `pkg/aero/geombridge`, `pkg/aero/db`, `pkg/aero/linalg` | L0 empirical drag buildup, L1 lifting-line, L2 Vortex Lattice Method (`vlm.go`), L3 3D panel solver, supersonic wave drag, CFD bridge, surrogates, dense linear algebra |
| Propulsion | `pkg/prop` | Variable-gamma real-gas cycle thermodynamics (`thermo.go`), SAE ARP755A stations `0..9` / `13`/`16`/`19`, afterburning turbofans, propellers |
| Structures | `pkg/structures`, `pkg/structures/bridge`, `pkg/allowables` | FAR 23/25 and MIL-A-8861 V-n maneuver/gust envelopes (`loads.go`), wingbox skin/spar bending/shear/buckling Margins of Safety, material allowables |
| Flight Dynamics | `pkg/flight`, `pkg/flight/bridge`, `pkg/fcs`, `pkg/sim`, `pkg/mission`, `pkg/systems` | 6-DOF EOM (`eom.go`), trim and linearization (`trim_linear_hq.go`), MIL-STD-1797A flying qualities, fly-by-wire control loops, mission fuel/range segments, aircraft subsystems |
| Stealth and Radar | `pkg/radar`, `pkg/radar/rcs`, `pkg/radar/ir`, `pkg/radar/aesa`, `pkg/radar/engagement`, `pkg/radar/iwb`, `pkg/radar/ram`, `pkg/radar/bridge` | 360-deg monostatic RCS (`solver.go`), planform edge-alignment audit, IR plume signature, AESA radar equation, BVR first-look/first-shot duels, internal weapons bay, RAM zones |
| Hardware Packaging | `pkg/hardware`, `pkg/hardware/defaults` | 97-item public OEM/ATA hardware catalog (`hardware_catalog.json`, adding air intake tunnels, exhaust shrouds, and fuel pipe manifolds): 22 OEM engines across 8 `NozzleStyle` variants + `EstimateCycleFromTurbineParams`, 34+ missiles/pods/seats/AESA radars/tanks/racks/ducts, and 20 ATA-tagged subsystems across chapters `21/23/24/27/28/29/32/34/35/49`; `pkg/hardware/plumbing.go` (`ComputePropulsionPlumbing`, MIL-E-5008B x bend x capture-area breathing efficiency); 3D bay placement (`layout.go`), OML/AABB clash, power/thermal audit, coupled physics deltas (`coupling.go`) |
| Appearance and Motion | `pkg/materials`, `pkg/livery`, `pkg/kinematics` | Structural/RAM material specs, livery presets and decals, articulated control surfaces (with flap/elevator deduplication), landing gear, and clash checks |
| Coupled Multidisciplinary | `pkg/aerocomp/{airfoillab,fsi,isar,sizing,thermal}`, `pkg/mdao`, `pkg/plot` | Aeroelastic FSI, thermal soak, sizing constraints, ISAR imaging, airfoil lab, MDAO optimization, chart `PlotSpec` definitions |

## Key Engineering Invariants and Traps

| Area | Invariant | Trap to Avoid |
| :--- | :--- | :--- |
| VLM Induced Drag (`pkg/aero/l2/vlm.go`) | Enforce Munk's minimum induced-drag bound: Oswald efficiency `e <= 1.0` for planar wings in free air | Accepting Trefftz-plane or wake numerical drift that produces `e > 1.0` or negative induced drag |
| VLM Tail Strip Indexing & Control Derivatives (`pkg/aero/geombridge/bridge.go`, `pkg/geom/mesh/vlm.go`) | Key spanwise strips by `SpanStripIdx` (or `(SurfaceID, yBin, zBin)`) so vertical and canted tails never collide at constant Y (`CnBeta`, `Cnr`); wire control-surface derivatives (`CLDelta`, `CmDelta`, `ClDelta`, `CnDelta`) with rudder and anti-symmetric aileron sign gains | Indexing VLM strips by `(SurfaceID, yBin)` alone, which collapses vertical fins into one strip and zeroes directional stability |
| L0 Wetted-Area Drag (`pkg/aero/geombridge/bridge.go`) | `BuildL0Config` accumulates wetted area across all fuselages and canopies while preserving the maximum `FuseDiamToSpan` ratio | Overwriting `FuseDiamToSpan` with a smaller secondary canopy body or dropping canopy wetted area |
| Canopy Origin and Stealth Chine (`pkg/geom/component/body.go`, `pkg/render/scene/scene.go`) | Apply `spec.OriginCAD` offsets during fuselage/canopy lofting, loft Class-A monotone cubic (Fritsch-Carlson) axial splines with 64-segment circumferential rings, 40-point cosine-clustered airfoils, and `42°` auto-smooth `SmoothNormals`, and support stealth `Shape == "chine"` cross-sections in both lofting and 3D scene rendering | Ignoring `OriginCAD` on canopy specs, using faceted linear lofting/low-segment rings, or falling back to circular cross-sections when `Shape == "chine"` |
| Unsealed Hull & Canopy Integrity (`pkg/blueprint/dfm/buildability.go`) | `BUILD-GEOM-005` rejects unsealed nose/aft fuselage openings without explicit `OpenNose`/`OpenAft`, floating/detached cockpit canopies, and interior cross-section pinch collapses | Shipping aircraft models with accidental open endcaps, floating canopies, or collapsed interior fuselage stations |
| Dihedral Panel Geometry, `SweepFrac`, & Twin-Tail Mirror (`pkg/geom/component/wing.go`, `pkg/hardware/layout.go`) | Compute spanwise panel coordinates and `pointInsideWing` containment with exact `cos(dihedral)` / `sin(dihedral)` (no `tan(dihedral)` blowup near 89 deg), treat `SweepFrac == 0.0` strictly as true leading-edge (LE) sweep (`0%` chord, never silently defaulting to `0.25`), and mirror `OriginCAD.Y` (`+Y` to `-Y`) on symmetric twin tails | Using `tan(dihedral)` for vertical fins, silently coercing `SweepFrac == 0.0` to `0.25`, or mirroring wing geometry without flipping `OriginCAD.Y` |
| Reference Inertia, 6-DOF Rate Derivatives, & High-Speed Shocks (`pkg/refdata`, `pkg/flight/eom.go`, `pkg/aero/highspeed`) | Initialize non-zero inertia tensors (`Ixx`, `Iyy`, `Izz`) on `ref5` (`5thgen`) and `blank` presets, propagate `AlphaDotHat` and `BetaDotHat` in 6-DOF EOM, and use exact `ObliqueShock` relations for supersonic compression/wave drag | Leaving `Ixx`/`Iyy`/`Izz` zero on starter/5thgen presets, dropping unsteady `AlphaDotHat`/`BetaDotHat` damping, or substituting crude approximations for `ObliqueShock` |
| Automatic Reference Geometry (`pkg/mcp/server.go`, `pkg/mcp/livebackend/geom_cfd.go`) | Call `mcp.RecomputeReferenceGeom(m)` automatically on wing and fuselage upserts to keep `SRef`, `BRef`, `CRef` (MAC), and `MRCCAD` (25% MAC) synchronized | Leaving `m.Ref` stale after adding or resizing wings on a blank aircraft |
| Hardware Thrust/Mass Trim Coupling (`pkg/mcp/livebackend/flight_struct.go`, `pkg/hardware/layout.go`) | Couple placed hardware engine thrust (`TotalThrustN`) and hardware mass into `flight_trim` alongside propulsion specs | Trimming an aircraft with hardware-placed engines at zero thrust because `m.Propulsion` is empty |
| Moment Reference (`MRCCAD`) | Align VLM `Ref.MRCCAD` to the coupled aircraft CG (`m.Ref.MRCCAD + cgShiftX`) relative to wing origin (`internal/ui/app/live.go`) | Computing `Cm_alpha` and static margin about `(0,0,0)` instead of CG, which corrupts F-16 relaxed static stability |
| V-n Structural Envelope (`pkg/structures/loads.go`) | MIL-A-8861 and FAR 23/25 maneuver curves MUST form a closed polygon (`+n_max` to `-n_min` through `V_D`) | Leaving the right boundary open at `V_D`, which breaks chart rendering and corner load-case extraction |
| Propulsion Stations (`pkg/prop/thermo.go`) | Label cycle stations with SAE ARP755A indices (`0..9`, bypass `13`/`16`/`19`); turbine inlet is Station `4` (`T4`) | Using arbitrary 0-based array indices as display labels instead of `st.StationID` |
| Hardware Coupling & Plumbing (`pkg/hardware/coupling.go`, `pkg/hardware/plumbing.go`) | Every placement or move across the 97-item OEM/ATA catalog recomputes OML containment, AABB clashes, electrical/thermal margins (kW), `ComputePropulsionPlumbing` (MIL-E-5008B pressure recovery x bend loss x capture-area breathing efficiency), realism DFM checks (`BUILD-PROP-001..004`, `BUILD-FUEL-001`, `BUILD-SYS-002`), plus coupled mass, CG shift, inertia tensor, frontal RCS delta, and drag delta | Mutating `HardwareParts` without re-running coupling or placing engines without matching air intake tunnels, exhaust shrouds, and fuel lines |
| L3 3D Panel Wake & Velocity (`pkg/aero/l3/panel3d.go`) | Shed Morino Kutta trailing-edge wake sheets (`mu_W = mu_upper - mu_lower`) from sharp `TEEdges` and compute tangential surface velocity with conditioned `gradS` | Solving lifting wings with closed-body doublet panels without wake shedding or unconditioned surface gradients |
| L1 Viscous Floor & Transonic `ClMax` (`pkg/aero/l1/airfoil.go`) | Maintain positive viscous drag floors (`Cd = Cdp + Cdf`) and vacuum-pressure / isentropic-stagnation bounds so transonic `ClMax` stays physically bounded (`<= 2.5`) | Allowing Karman-Tsien blowups or negative/zero drag at low Reynolds or transonic Mach |
| Transonic Wave Drag (`pkg/aero/highspeed/highspeed.go`, `pkg/aero/geombridge/bridge.go`) | Keep transonic `CDWave` C1-smooth across the drag-divergence Mach transition without step discontinuities | Switching wave-drag formulas abruptly at a hard Mach threshold |
| Symmetric RCS BVH (`pkg/radar/rcs/solver.go`, `pkg/radar/rcs/bvh.go`) | Split quad panels via symmetric 4-triangle centroid fans so left/right mirror azimuths yield `0.000000 dB` symmetry error across symmetric aircraft | Triangulating quads along a single diagonal, which biases mirror-azimuth PO phase integrals |
| Closed-Loop 6-DOF & Envelope Protections (`pkg/flight/bridge/bridge.go`, `pkg/fcs/fcs.go`) | Bias `StepClosedLoop` with `CoupledAircraft.TrimControls`, clamp commanded `Nz` and roll rate via `fcs.ApplyEnvelopeProtections`, and keep `PitchSAS` damping active | Driving closed-loop controls from zero bias or bypassing alpha/load-factor envelope limits |
| Wingbox Flutter Stiffness (`pkg/structures/wingbox.go`, `pkg/structures/bridge/bridge.go`) | Derive torsional stiffness (`GJ`) and spar web shear flow from closed-cell Bredt-Batho theory on sized `WingboxStationSpec` sections | Using open-section or constant empirical torsion approximations for flutter margins |
| Engine Deck Scaling & Mission Feasibility (`pkg/flight/bridge/bridge.go`, `pkg/mission/mission.go`) | Honor `EngineDeck.TotalAircraft` so multi-engine decks do not double-multiply by `NumEngines`; flag `MissionResult.Infeasible` (`InfeasibleSegs`, `InfeasibleReason`) with zero fuel burned when available thrust falls below segment drag | Scaling a whole-aircraft deck by engine count again or burning fuel through a thrust-deficient mission segment |
| Finite-Value Guards | Validate `!math.IsNaN(v) && !math.IsInf(v, 0)` and positive geometry (`span > 0`, `SRef > 0`, `CRef > 0`) at solver entrypoints | Letting NaN/Inf propagate into linear solves (`pkg/aero/linalg`), 6-DOF integration (`pkg/flight/eom.go`), or RCS integrals |

## Verification Commands

```bash
# Run core physics, hardware, and stealth unit tests
nix develop --command go test -race -count=1 ./pkg/aero/... ./pkg/prop/... ./pkg/structures/... ./pkg/flight/... ./pkg/radar/... ./pkg/hardware/...

# Run V&V aerospace truth benchmarks
nix develop --command go test -race -count=1 ./pkg/vv/verify/...
```
