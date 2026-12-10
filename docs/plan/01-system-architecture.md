# 01 — Aperture System Architecture & Phased Implementation Roadmap

**Schema & Module Baseline**: `github.com/cinderflaer/aperture` (Go 1.26+)  
**Status**: Master Engineering Plan (Phase 0 Specification)  
**Scope**: Monorepo architecture, package dependency DAG, core invariants, canonical coordinate frames & sign conventions, project persistence & command-sourcing, compute/concurrency architecture, NixOS `flake.nix` devShell, and Phases 0–8 implementation roadmap.

---

## 1. Executive Architectural Vision

Aperture is an **industrial-grade aerospace engineering IDE, parametric aircraft CAD modeler, multi-fidelity aerodynamics & 6-DOF flight-dynamics simulator, and AI-native MCP server**, written from scratch in **Go 1.26+** with a **Native GPU-accelerated UI (`gioui.org` v0.10+)**—with **zero Electron, zero Chromium, zero webviews, and zero game-engine bloat**.

Every architectural choice in Aperture is governed by five non-negotiable engineering pillars:

1. **Deterministic, Reproducible Physics**: Identical inputs (aircraft revision, solver config, atmosphere, PRNG seed) MUST produce bit-identical or strictly bounded deterministic outputs across runs and machines, tagged with content-addressed SHA-256 provenance hashes.
2. **Single Source of Truth (`AircraftModel`)**: Parametric CAD geometry, mass/inertia properties, propulsion decks, flight control laws, and aerodynamic databases all derive from a single immutable, versioned, copy-on-write `AircraftModel` snapshot.
3. **Headless-First Core, Native-First UI**: Every solver, mesher, flight simulator, 3D offscreen renderer, and 2D plot exporter lives in public `pkg/...` packages with zero dependency on `internal/ui`. The desktop IDE (`cmd/aperture`), MCP server (`cmd/aperture-mcp`), and batch/CI CLI (`cmd/aperture-cli`) are thin shells over the exact same verified computational core.
4. **Real-Time Engineering Ergonomics**: Sub-50 ms 2D airfoil polars, sub-100 ms 400-panel VLM solves, sub-50 µs 6-DOF integration steps, and sub-4 ms Gio UI frames (240 Hz capable) via lock-free telemetry pipelines, Structure-of-Arrays (SoA) memory layouts, and bounded-concurrency worker pools.
5. **AI-Native Engineering Workflow**: First-class Model Context Protocol (MCP) support (both `stdio` and Streamable HTTP) plus Live IDE Attached Mode (IPC ghost-preview + approve/reject transactions), enabling AI agents to perform closed-loop Multidisciplinary Design Analysis and Optimization (MDAO) with full provenance and human-in-the-loop governance.

---

## 2. Monorepo Layout, Go Module & Package Dependency DAG

### 2.1 Canonical Directory Layout

```text
aperture/
├── flake.nix                       # Reproducible NixOS/Linux/macOS devShell & package builds
├── flake.lock
├── go.mod                          # module github.com/cinderflaer/aperture (go 1.26)
├── go.sum
├── cmd/
│   ├── aperture/                    # Native Gio desktop IDE (Wayland/X11/macOS/Windows)
│   ├── aperture-mcp/                # Headless MCP server (stdio + Streamable HTTP)
│   └── aperture-cli/                # Batch/CI engineering CLI (sweep, trim, sim, validate, export)
├── pkg/                            # Public, headless, zero-UI-dependency engineering core
│   ├── units/                      # SI internal units, typed quantities, display-edge conversions
│   ├── math3d/                     # Vec3, Mat3, Quat (Hamilton), Transform, BBox3, dense/sparse linalg
│   ├── coord/                      # CAD, Body FRD, Stability, Wind, NED, ECEF WGS-84, LLA transforms
│   ├── model/                      # Immutable AircraftModel CoW snapshots, RevisionID, Command/Undo log
│   ├── geom/                       # Parametric CAD kernel: NURBS, CST, airfoils, components, meshers, CAD I/O
│   │   ├── airfoil/                # NACA 4/5/6, supercritical, biconvex/diamond, CST, Selig .dat
│   │   ├── nurbs/                  # B-spline/NURBS curves, surfaces, lofting, intersections
│   │   ├── component/              # Wing, Fuselage, Canopy, Inlet, Nozzle, Nacelle, Tail, Pylon, Store
│   │   ├── control/                # Control surfaces, hinge lines, kinematic articulation
│   │   ├── layout/                 # Wingbox spars/ribs, fuel tank volumes, wetted-volume CG, bays
│   │   ├── mesh/                   # VLM camber panelizer, watertight 3D SurfaceMesh/PanelMesh, Mach-cut slicer
│   │   └── io/                     # STEP AP214/AP242, STL, OBJ, glTF, OpenVSP .vsp3, AVL, JSBSim XML
│   ├── atmo/                       # ISA 1976, MIL-HDBK-310, wind shear, microburst, Dryden/von Karman
│   ├── aero/                       # Multi-fidelity aerodynamics engine
│   │   ├── l0/                     # Level 0: Raymer / USAF DATCOM / Hoerner component drag buildup
│   │   ├── l1/                     # Level 1: 2D viscous airfoil solver (XFoil-class panel + IBL)
│   │   ├── l2/                     # Level 2: 3D VLM + lifting-line + viscous strip coupling + derivatives
│   │   ├── l3/                     # Level 3: 3D thick-body source-doublet panel method (Morino/Katz-Plotkin)
│   │   ├── highspeed/              # Transonic Korn Mdd, supersonic linear/shock-expansion, Eminton-Lord area rule, Polhamus
│   │   ├── cfd/                    # Level 4: External CFD adapter interface, residual & surface Cp/Cf types
│   │   ├── db/                     # AeroDB multidimensional lookup tensor & zero-alloc hot-path evaluator
│   │   ├── surrogate/              # Kriging / RBF surrogate models for rapid design sweeps
│   │   └── linalg/                 # Cache-tiled LU/GMRES/FMM, SIMD & optional Vulkan compute kernels
│   ├── mass/                       # Component mass/inertia buildup, CG envelope, fuel burn CG travel
│   ├── structures/                 # V-n diagrams, spanwise V(y)/M(y)/T(y), wingbox sizing & aeroelastic screening
│   ├── prop/                       # Piston/prop, turboprop, turbojet, turbofan+AB, electric, TVC, inlet/nozzle
│   ├── systems/                    # Actuators (rate/pos limits, blowdown), fuel system, landing gear, sensors
│   ├── flight/                     # 6-DOF nonlinear EOM (RK4/DOPRI5), trim, linearization (A,B,C,D), eigenmodes, HQ
│   ├── fcs/                        # Flight control system DAG, FBW control laws, gain scheduling, autopilot, mixer
│   ├── mission/                    # Mission profile segments, Breguet range, Ps energy-maneuverability (E-M) envelopes
│   ├── sim/                        # Deterministic simulation runner, provenance hashing, job scheduler, telemetry store
│   ├── mdao/                       # DOE (LHS/Sobol), multi-objective optimization (NSGA-II, Nelder-Mead, SQP), Pareto
│   ├── blueprint/                  # Production Blueprint & MIL-DTL-31000B TDP Export Engine (ASME Y14.5-2018 / ISO 10303-242)
│   │   ├── standards/              # ASME Y14.5/Y14.100, ISO 1101/128, sheet zones, title blocks, GD&T frames
│   │   ├── hlr/                    # Exact NURBS/B-Rep orthographic projection & hidden-line removal
│   │   ├── layout/                 # Collision-free view placement, dimensioning, callouts & section views
│   │   ├── vector/                 # Pure-Go 2D vector engine -> PDF/A-1b, DXF AC1032/R2018, SVG, UI display list
│   │   ├── sheets/                 # Automated Sheet Sets 1-7 (GA, OML/IML Loft, Primary Structure, 1:1 CNC, Ply-Book, ICDs, Systems)
│   │   ├── flatpattern/            # Sheet-metal K-factor bend allowance, unfolding, relief notches, nesting
│   │   ├── composite/              # Composite ply-book outlines, rosette datums, 1:20 drop-offs, autoclave cure specs
│   │   ├── cad/                    # STEP AP242 Ed.3 trimmed NURBS B-Rep + semantic PMI, IGES, STL/3MF+sting cavity
│   │   ├── bom/                    # Indented multi-level BOM, AMS/MIL raw stock, AN/MS/NAS/Hi-Lok fastener schedule
│   │   ├── dfm/                    # Design-for-Manufacturability release gate (bend radius, 2D/4D edge, clash, MoS >= 0)
│   │   ├── cmm/                    # CMM & laser-tracker QA inspection point clouds (QIF 3.0 / DMIS / CSV)
│   │   └── tdp/                    # Deterministic SHA-256 signed MIL-DTL-31000B TDP bundler
│   ├── storage/                    # .aperture YAML/JSON workspace + columnar binary (.aerodb/.astel/Parquet) + CSV/JSON/MATLAB .mat/DATCOM exports
│   ├── render/                     # Hardware GPU + deterministic pure-Go software 3D renderer
│   │   ├── scene/                  # Scene graph, mesh/overlay buffers (flat []float32 SoA)
│   │   ├── gpu/                    # Vulkan / OpenGL / Metal backend + SSBO compute interop
│   │   ├── swrast/                 # Pure-Go deterministic software rasterizer (CI & headless MCP)
│   │   ├── colormap/               # Perceptually uniform scientific colormaps (Viridis, Plasma, RdBu, Turbo)
│   │   ├── camera/                 # Orthographic/perspective CAD cameras, 3-view/iso presets
│   │   ├── pick/                   # Ray-cast & ID-buffer component/panel picking
│   │   └── plot/                   # Headless 2D engineering chart renderer (PNG/SVG export for MCP & CI)
│   ├── mcp/                        # MCP JSON-RPC 2.0 server (stdio + Streamable HTTP), tools, resources, prompts
│   ├── refdata/                    # Embedded validated reference aircraft (C172, B747-100/CRM, F-16, HALE) & WT data
│   └── vv/                         # V&V truth test suite, benchmark runner, golden regression harness
├── internal/                       # Private application implementations
│   ├── ui/                         # Native gioui.org v0.10+ desktop IDE
│   │   ├── app/                    # Window lifecycle, input routing, frame metrics (<4ms budget)
│   │   ├── theme/                  # Engineering dark/light palette, typography, HiDPI scaling
│   │   ├── dock/                   # Multi-pane docking layout & workspace presets
│   │   ├── panels/                 # Geometry tree, inspector, aero sweep, trim/eigen, FBW DAG, PFD/HUD
│   │   ├── charts/                 # Interactive Gio 2D engineering plots (polars, Cp, root-locus, V-n, Ps)
│   │   └── ipc/                    # Live IDE Attached Mode Unix socket / named pipe JSON-RPC 2.0 server
│   └── cfd/                        # External solver process/container bridges
│       ├── su2/                    # SU2 config generator, mesh exporter, runner, history/VTu parser
│       └── openfoam/               # OpenFOAM case generator, runner, forceCoeffs/surface parser
├── docs/
│   └── plan/                       # Master engineering plan (01 through 08)
└── testdata/                       # Large golden binary fixtures, reference meshes, WT CSV tables
```

### 2.2 Strict Acyclic Package Dependency DAG

Aperture enforces a strict layered dependency hierarchy. Lower layers MUST NEVER import higher layers, and `pkg/...` MUST NEVER import `internal/...`.

```mermaid
flowchart TD
    L0["Layer 0: Foundations<br/>pkg/units, pkg/math3d, pkg/coord"]
    L1["Layer 1: Canonical Model & Geometry<br/>pkg/model, pkg/geom/..., pkg/atmo"]
    L2["Layer 2: Physics Engines<br/>pkg/aero/..., pkg/mass, pkg/structures,<br/>pkg/prop, pkg/systems"]
    L3["Layer 3: Flight Dynamics & Control<br/>pkg/flight, pkg/fcs, pkg/mission"]
    L4["Layer 4: Orchestration, Persistence, Blueprints & Visualization<br/>pkg/sim, pkg/storage, pkg/mdao,<br/>pkg/blueprint/..., pkg/render/..."]
    L5["Layer 5: Protocols, Reference Data & V&V<br/>pkg/mcp, pkg/refdata, pkg/vv"]
    L6["Layer 6: Private App & Bridges<br/>internal/ui/..., internal/cfd/..."]
    L7["Layer 7: Executables<br/>cmd/aperture, cmd/aperture-mcp, cmd/aperture-cli"]

    L0 --> L1
    L1 --> L2
    L2 --> L3
    L1 --> L4
    L2 --> L4
    L3 --> L4
    L4 --> L5
    L4 --> L6
    L5 --> L6
    L5 --> L7
    L6 --> L7
```

**Automated Architecture Enforcement (CI Gate)**:
A custom `go/packages` architectural linter (`cmd/aperture-cli dev archcheck`) runs on every commit to verify:
1. Zero cycles across all packages.
2. Zero imports of `internal/...` from any `pkg/...` package.
3. Zero imports of `gioui.org/...` outside `internal/ui/...` and `cmd/aperture`.
4. Zero `init()` functions registering mutable global physics state.
5. `CGO_ENABLED=0 go build ./cmd/aperture-cli ./cmd/aperture-mcp` succeeds cleanly on Linux/macOS/Windows.

---

## 3. Core Architectural Invariants

### 3.1 SI Internal Units Everywhere (`pkg/units`)

Every internal struct field, solver equation, geometry coordinate, aerodynamic database entry, and telemetry sample uses **strict SI base and derived units**:

| Quantity | Internal SI Unit | Symbol | Display Edge Conversions Supported |
| :--- | :--- | :--- | :--- |
| Length / Altitude | meter | `m` | `ft`, `in`, `mm`, `cm`, `nm`, `km`, `FL` |
| Area | square meter | `m^2` | `ft^2`, `in^2` |
| Volume | cubic meter | `m^3` | `L`, `US gal`, `ft^3` |
| Mass | kilogram | `kg` | `lbm`, `slug`, `tonne` |
| Time | second | `s` | `min`, `hr`, `ms` |
| Angle | radian | `rad` | `deg`, `mrad` |
| Angular Rate | radian / second | `rad/s` | `deg/s`, `rpm` |
| Velocity | meter / second | `m/s` | `kt` (KTAS/KCAS/KIAS), `ft/s`, `fpm`, `km/h`, `Mach` |
| Force | newton | `N` | `lbf`, `kN`, `kgf` |
| Moment / Torque | newton-meter | `N·m` | `lbf·ft`, `lbf·in` |
| Pressure / Stress | pascal | `Pa` | `hPa`/`mbar`, `inHg`, `psi`, `psf`, `MPa`, `atm` |
| Temperature | kelvin | `K` | `°C`, `°F`, `°R` |
| Density | kg / m³ | `kg/m^3` | `slug/ft^3` |
| Power | watt | `W` | `kW`, `MW`, `hp`, `shp` |
| Specific Fuel Consumption | kg / (N·s) or kg / (W·s) | `kg/(N·s)` | `lbm/(lbf·hr)`, `lbm/(hp·hr)` |

Display conversions occur **strictly at system boundaries** (UI widgets, CLI flag/table formatters, MCP tool presentation layers, and legacy format importers/exporters such as JSBSim XML or OpenVSP `.vsp3`).

```go
package units

// UnitSystem controls presentation formatting at UI/CLI/MCP boundaries.
type UnitSystem uint8

const (
    SystemSI       UnitSystem = iota // m, m/s, kg, N, Pa, K
    SystemAviation                   // ft, kt, fpm, lbm, lbf, inHg, °C, deg
    SystemImperial                   // ft, ft/s, slug, lbf, psf, °R, deg
)

// Typed SI scalar aliases prevent accidental argument transposition in public APIs.
type (
    Meter      float64
    Second     float64
    Kilogram   float64
    Radian     float64
    Newton     float64
    Pascal     float64
    Kelvin     float64
    Watt       float64
    MeterPerS  float64
    RadPerS    float64
)
```

### 3.2 Deterministic Simulation & Content-Addressed Provenance

Every computational artifact in Aperture is content-addressed and cryptographically linked to its exact inputs:

```go
package model

// RevisionID uniquely identifies an immutable AircraftModel snapshot.
// Format: "rev:" + lowercase hex SHA-256 of canonical RFC 8949 deterministic CBOR encoding.
type RevisionID string

// ProvenanceHash uniquely identifies a deterministic solver execution.
// Format: "prov:" + lowercase hex SHA-256 of canonical JSON over ProvenanceInput.
type ProvenanceHash string

type ProvenanceInput struct {
    SchemaVersion string         `json:"schema_version"` // e.g. "aperture.provenance.v1"
    AircraftRev   RevisionID     `json:"aircraft_rev"`
    SolverID      string         `json:"solver_id"`      // e.g. "aero.l2.vlm"
    SolverVersion string         `json:"solver_version"` // semantic version + git commit
    SolverConfig  map[string]any `json:"solver_config"`  // canonicalized sorted keys
    AtmoConfig    map[string]any `json:"atmo_config"`
    Seed          uint64         `json:"seed"`           // explicit PRNG seed for stochastic runs
}

type Provenance struct {
    RunID          string         `json:"run_id"`          // UUIDv7 (time-ordered)
    CacheKey       ProvenanceHash `json:"cache_key"`
    AircraftRev    RevisionID     `json:"aircraft_rev"`
    SolverID       string         `json:"solver_id"`
    SolverVersion  string         `json:"solver_version"`
    Seed           uint64         `json:"seed"`
    ComputedAtUTC  string         `json:"computed_at_utc"` // RFC3339Nano (excluded from CacheKey)
    DurationNs     int64          `json:"duration_ns"`     // excluded from CacheKey
}
```

**Determinism Rules**:
1. **No map-iteration order dependence**: Any accumulation or serialization over Go maps MUST sort keys first.
2. **Fixed-order parallel reduction**: Goroutine worker pools write per-task outputs to pre-allocated indexed slices `results[i]`, and reductions sum in deterministic index order `i = 0..N-1` so floating-point rounding is independent of `GOMAXPROCS` and scheduling order.
3. **Explicit PRNG seeding**: Turbulence (`Dryden`/`von Karman`), DOE sampling (`LHS`/`Sobol`), and Monte Carlo runs MUST accept an explicit `uint64` seed (PCG64 / SplitMix64), never `math/rand` global state or `time.Now()`.
4. **IEEE-754 Canonicalization**: `-0.0` is normalized to `+0.0` before hashing; `NaN`/`Inf` are rejected at solver boundaries with structured error diagnostics.

### 3.3 Zero Global Mutable State & Immutable Copy-on-Write `AircraftModel`

All physics, meshing, and UI subsystems operate on immutable snapshots of `AircraftModel`. Mutations produce a new snapshot via structural sharing (copy-on-write on modified component slices/maps), recomputing only the affected sub-tree hashes and the root `RevisionID`.

```go
package model

import "sync/atomic"

// AircraftModel is an immutable, thread-safe snapshot of the entire aircraft definition.
// Readers (3D renderer, VLM solver, 6-DOF sim, MCP tools) hold a *AircraftModel pointer
// without any mutex contention.
type AircraftModel struct {
    Schema      string           // "aperture.aircraft.v1"
    Revision    RevisionID       // Content-addressed SHA-256
    ParentRev   RevisionID       // Previous revision in history (empty for root)
    Meta        AircraftMetadata // Name, classification, author, units preference
    Ref         ReferenceGeom    // S_ref, b_ref, c_ref (MAC), X_mrc, Y_mrc, Z_mrc (CAD frame)
    Geometry    *GeometryTree    // Immutable parametric component hierarchy
    Mass        *MassModel       // Component masses, fuel tanks, payload stations
    Propulsion  *PropulsionModel // Engine decks, nacelles, thrust vectors
    Controls    *ControlModel    // Control surfaces, actuator models, ControlMixer
    FCS         *FCSModel        // Flight control DAG & gain schedules
    Structures  *StructureModel  // V-n limits, wingbox parameters, material allowables
}

// Store holds the active AircraftModel snapshot and command-sourced history.
type Store struct {
    current atomic.Pointer[AircraftModel]
    history *HistoryStack // Protected by internal mutex for commits/undo/redo only
}

func (s *Store) Snapshot() *AircraftModel { return s.current.Load() }
```

---

## 4. Canonical Coordinate Systems & Sign Conventions (`pkg/coord`)

All Aperture packages share exact mathematical definitions for six reference frames and all aerodynamic/control sign conventions.

### 4.1 Reference Frames

| Frame ID | Name | Origin | `+X` Axis | `+Y` Axis | `+Z` Axis | Handedness | Primary Consumers |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `CAD` | Aircraft Structural / CAD (`STA/BL/WL`) | Nose / arbitrary datum | Aft (`+FS` / `STA`) | Right / Starboard (`+BL`) | Up (`+WL`) | Right-handed | `pkg/geom`, `pkg/render`, `pkg/mass`, `pkg/aero` mesh input |
| `Body` | Aircraft Body (`FRD`, AIAA/NASA) | Instantaneous CG (or MRC for aero) | Forward along FRL | Right / Starboard | Down | Right-handed | `pkg/flight`, `pkg/fcs`, `pkg/prop`, `pkg/aero` body coeffs |
| `Stab` | Stability Frame | CG / MRC | Projection of $\vec{V}_a$ onto $X_b$-$Z_b$ plane | Right ($+Y_s = +Y_b$) | Down ($\perp X_s, Y_s$) | Right-handed | Longitudinal stability derivatives |
| `Wind` | Wind / Aerodynamic Frame | CG / MRC | Along air-relative velocity $\vec{V}_a$ | Right ($\perp X_w, Z_w$) | Down | Right-handed | `CL`, `CD`, `CY` force resolution |
| `NED` | Earth-Fixed Local Tangent | Reference geodetic point | True North | True East | Down (along local gravity) | Right-handed | 6-DOF kinematics, wind/turbulence, HUD/PFD |
| `ECEF` | Earth-Centered Earth-Fixed (WGS-84) | Earth center of mass | Prime meridian / Equator | $90^\circ$E / Equator | North Pole (spin axis) | Right-handed | Long-range navigation, Coriolis, oblate gravity |

### 4.2 Exact Transformations

1. **CAD $\leftrightarrow$ Body (FRD)** about a reference point $\vec{r}_{\text{ref}} = (X_{\text{ref}}, Y_{\text{ref}}, Z_{\text{ref}})^T$ in `CAD` coordinates (typically CG for 6-DOF or Moment Reference Center `MRC` for `AeroDB`):
   $$
   \begin{bmatrix} x_b \\ y_b \\ z_b \end{bmatrix}
   =
   \begin{bmatrix} -1 & 0 & 0 \\ 0 & +1 & 0 \\ 0 & 0 & -1 \end{bmatrix}
   \begin{bmatrix} x_{\text{cad}} - X_{\text{ref}} \\ y_{\text{cad}} - Y_{\text{ref}} \\ z_{\text{cad}} - Z_{\text{ref}} \end{bmatrix}
   $$
   Equivalently: $X_{\text{cad}} = X_{\text{ref}} - x_b$, $Y_{\text{cad}} = Y_{\text{ref}} + y_b$, $Z_{\text{cad}} = Z_{\text{ref}} - z_b$. This is a proper $180^\circ$ rotation about $+Y$ ($\det R = +1$).

2. **Body $\leftrightarrow$ Stability $\leftrightarrow$ Wind**:
   Let body-frame air-relative velocity be $\vec{V}_{a,b} = (u, v, w)^T$, airspeed $V_a = \sqrt{u^2 + v^2 + w^2}$.
   - Angle of attack: $\alpha = \operatorname{atan2}(w, u) \in [-\pi, \pi]$ (`+` nose up).
   - Sideslip angle: $\beta = \arcsin(\operatorname{clamp}(v / V_a, -1, 1)) \in [-\pi/2, \pi/2]$ (`+` wind from right).
   - Direction Cosine Matrix (DCM) from **Body to Stability** (rotation by $-\alpha$ about $+Y_b$):
     $$
     R_{s \leftarrow b}(\alpha) = \begin{bmatrix} \cos\alpha & 0 & \sin\alpha \\ 0 & 1 & 0 \\ -\sin\alpha & 0 & \cos\alpha \end{bmatrix}
     $$
   - DCM from **Stability to Wind** (rotation by $+\beta$ about $+Z_s$):
     $$
     R_{w \leftarrow s}(\beta) = \begin{bmatrix} \cos\beta & \sin\beta & 0 \\ -\sin\beta & \cos\beta & 0 \\ 0 & 0 & 1 \end{bmatrix}
     $$
   - Combined **Wind to Body** force transform (where aerodynamic forces in Wind frame are $\vec{F}_w = (-D,\; Y_w,\; -L)^T$):
     $$
     \vec{F}_b = R_{b \leftarrow w}(\alpha, \beta)\,\vec{F}_w = R_{s \leftarrow b}^T(\alpha)\,R_{w \leftarrow s}^T(\beta)\begin{bmatrix} -D \\ Y_w \\ -L \end{bmatrix}
     $$
     Note: Sideforce $Y$ is explicitly tagged in `AeroCoeffs` (`CY` in Body/Wind frame; `AeroDB` outputs both wind-axis `CL, CD, CY_w` and body-axis `CX, CY, CZ, Cl, Cm, Cn`).

3. **NED $\leftrightarrow$ Body Attitude (Hamilton Quaternion & ZYX Euler)**:
   - Quaternion $q = (w, x, y, z)$ represents the rotation from `NED` to `Body` such that $\vec{v}_b = q^* \otimes (0, \vec{v}_{\text{ned}}) \otimes q$, or equivalently DCM $R_{b \leftarrow n}(q)$.
   - Euler sequence: Intrinsic Z-Y-X ($\psi$ yaw right about $+Z_n$, $\theta$ pitch up about $+Y'$, $\phi$ roll right wing down about $+X_b$).
   - Unit norm invariant enforced every integration step: $\|q\|_2 = 1 \pm 10^{-12}$.

4. **WGS-84 Geodetic (`LLA`) $\leftrightarrow$ `ECEF` $\leftrightarrow$ `NED`**:
   - Semi-major axis $a = 6\,378\,137.0\;\text{m}$, flattening $f = 1 / 298.257223563$, first eccentricity squared $e^2 = f(2-f)$, Earth rotation rate $\omega_E = 7.292115 \times 10^{-5}\;\text{rad/s}$, geocentric gravitational constant $GM = 3.986004418 \times 10^{14}\;\text{m}^3/\text{s}^2$.

### 4.3 Canonical Sign Conventions (NASA / Roskam / Stevens & Lewis)

- **Body Angular Rates**: $+p$ roll right wing down, $+q$ pitch nose up, $+r$ yaw nose right.
- **Body Aerodynamic Moments** (about MRC or CG): $+l$ (`Cl`) rolling moment right wing down, $+m$ (`Cm`) pitching moment nose up, $+n$ (`Cn`) yawing moment nose right.
- **Nondimensionalization**:
  - $C_L = L / (\bar{q} S_{\text{ref}})$, $C_D = D / (\bar{q} S_{\text{ref}})$, $C_Y = Y / (\bar{q} S_{\text{ref}})$.
  - $C_l = l / (\bar{q} S_{\text{ref}} b_{\text{ref}})$, $C_m = m / (\bar{q} S_{\text{ref}} \bar{c}_{\text{ref}})$, $C_n = n / (\bar{q} S_{\text{ref}} b_{\text{ref}})$.
  - Nondimensional rates: $\hat{p} = \frac{p\,b_{\text{ref}}}{2 V_a}$, $\hat{q} = \frac{q\,\bar{c}_{\text{ref}}}{2 V_a}$, $\hat{r} = \frac{r\,b_{\text{ref}}}{2 V_a}$, $\hat{\dot{\alpha}} = \frac{\dot{\alpha}\,\bar{c}_{\text{ref}}}{2 V_a}$.
- **Control Surface Deflections**:
  - **Individual surface angle** $\delta_{\text{surf}}$: `+` = trailing-edge DOWN (horizontal/inclined surfaces) or trailing-edge LEFT (vertical surfaces / rudders); leading-edge devices `+` = leading-edge DOWN.
  - **Canonical lumped aerodynamic control slots** (`Controls [16]float64` in `AeroQuery`):
    - `SlotElevator` ($\delta_e$): `+` TE down $\implies C_{m_{\delta_e}} < 0$ (nose-down pitch).
    - `SlotAileron` ($\delta_a$): `+` right TE down / left TE up $\implies C_{l_{\delta_a}} < 0$ (left roll, matching Stevens & Lewis / NASA TP-1538).
    - `SlotRudder` ($\delta_r$): `+` TE left $\implies C_{n_{\delta_r}} < 0$ (nose-left yaw).
    - `SlotFlap` ($\delta_f$): `+` TE down.
    - `SlotSlat` ($\delta_{le}$): `+` LE down.
    - `SlotSpeedbrake` ($\delta_{sb} \in [0, 1]$): `0` stowed, `1` deployed.
    - `SlotCanard`, `SlotLeftElevon`, `SlotRightElevon`, `SlotLeftSpoiler`, `SlotRightSpoiler`, `SlotTVCPitch`, `SlotTVCYaw`, `SlotGear`, `SlotAux0`, `SlotAux1`.
  - **Pilot / Autopilot Axis Commands**: `cmd_roll`, `cmd_pitch`, `cmd_yaw` $\in [-1, +1]$ are positive for **roll right**, **pitch nose up**, and **yaw nose right**, mapped to individual surface deflections via the aircraft's `ControlMixer`.

---

## 5. Project Persistence, Command-Sourcing & External Solver Adapters

### 5.1 Human-Readable, Git-Diffable `.aperture` Project Workspace

An Aperture project is a directory (`<name>.aperture/` or repo root) engineered so that parametric aircraft definitions are cleanly human-readable and git-diffable, while heavy numerical datasets live in content-addressed binary columnar caches (`.gitignore`-friendly):

```text
my-fighter.aperture/
├── project.yaml                # Schema: aperture.project.v1 (metadata, active rev, solver presets)
├── aircraft.yaml               # Schema: aperture.aircraft.v1 (parametric CAD, ref geom, links)
├── mass.yaml                   # Component weights, inertia overrides, fuel tanks, payloads
├── propulsion.yaml             # Engine decks, thrust-vectoring, inlet/nozzle curves
├── fcs.yaml                    # ControlMixer + FBW block graph + gain schedules
├── airfoils/                   # Custom Selig .dat / CST airfoil files referenced by ID
├── history/                    # Optional compact JSONL command log for cross-session undo
├── cache/                      # Content-addressed (gitignored) binary caches keyed by ProvenanceHash
│   └── aerodb/
│       └── <prov_hash>.aerodb  # Schema: aperture.aerodb.v1 (binary columnar tensor)
└── runs/                       # Archived simulation & MDAO runs keyed by RunID (UUIDv7)
    └── <run_id>/
        ├── manifest.json       # Provenance, inputs, summary KPIs
        └── telemetry.astel     # Schema: aperture.telemetry.v1 (binary columnar time-series)
```

### 5.2 Binary Columnar Formats & Maximum-Data Bulk Export (`.aerodb`, `.astel`, Parquet, MATLAB)

Both `.aerodb` (`aperture.aerodb.v1`) and `.astel` (`aperture.telemetry.v1`) use a shared, zero-CGO, mmap-friendly binary columnar container (`pkg/storage/colstore`):
- **Header (64 bytes)**: Magic (`"ASDB0001"` or `"ASTL0001"`), little-endian version, flags (Zstd block compression bit), metadata JSON offset/length, footer offset, CRC32C header checksum.
- **Column Chunks**: Contiguous `float64` or `float32` aligned arrays (64-byte cache-line aligned) per channel (`CL`, `CD`, `Cm`, or telemetry `t`, `alpha`, `Nz`, etc.) enabling O(1) random-access slicing, zero-copy `mmap` loading for multi-million-point flight recordings, and instant plotting without parsing text.
- **Footer**: Schema descriptor, column min/max statistics (for fast plot auto-scaling), `ProvenanceHash`, and full-file SHA-256 integrity digest.
- **Maximum Engineering Data Depth & Multi-Format Bulk Exporters (`pkg/storage/export`)**: Every discipline persists and exports its complete raw engineering tables—never just summary scalars—including 3D surface `Cp/Cf/Mach/vorticity/heat-flux` fields, spanwise shear/bending/torsion/deflection stations, full $6\times 6$ $(A,B,C,D)$ state-space matrices and all stability/control/hinge derivatives across the $(M, h, \alpha, \beta)$ envelope, station-by-station propulsion thermodynamics (`0..9`), per-rib/spar/skin/fastener structural MoS and $V$-$g$-$\omega$ flutter tables, and MIL-STD-1797A/FAR-25 compliance dossiers. Supported bulk export formats: **Parquet-compatible columnar binary, CSV, canonical JSON, MATLAB `.mat` (v5/v7), `.aerodb`, JSBSim XML, and USAF DATCOM**.

### 5.3 Command-Sourcing Undo/Redo & MCP Transaction Architecture

Every mutation to `AircraftModel`—whether from a Gio inspector slider, a 3D gizmo drag, a CLI command, or an MCP AI agent—flows through `pkg/model.Command`:

```go
package model

type DiffSummary struct {
    ChangedPaths []string // e.g. ["geometry.wing_main.sweep_le", "mass.fuel_wing_left"]
    HumanSummary string   // e.g. "Set main wing LE sweep from 32.0 deg to 35.0 deg"
}

type Command interface {
    ID() string
    Description() string
    Apply(prev *AircraftModel) (next *AircraftModel, diff DiffSummary, err error)
    Inverse() Command
}

// BatchCommand groups multiple edits into a single atomic undo step and RevisionID.
type BatchCommand struct {
    BatchID string
    Label   string
    Ops     []Command
}
```

- **GUI Undo/Redo**: `HistoryStack` maintains bounded undo/redo stacks of `Command` + `RevisionID` pairs. Continuous slider drags coalesce into a single `Command` on pointer release while streaming live CoW previews at 60–240 Hz.
- **MCP Live IDE Attached Mode**: An AI agent submits a `BatchCommand` via `ide.propose_diff(base_rev, ops, rationale)`. The IDE applies `Apply(base)` into a **sandboxed ghost snapshot** (without mutating `Store.current`), renders a translucent 3D ghost overlay + polar delta in the viewport, and awaits user `Accept` (atomic commit to `Store` with full undo support) or `Reject` (discard ghost).

### 5.4 External Solver Adapter Interface (Level 4 CFD)

High-fidelity RANS/Euler external solvers (`SU2`, `OpenFOAM`) integrate via a clean asynchronous interface in `pkg/aero/cfd`:

```go
package cfd

type SolverAdapter interface {
    Name() string // "su2" | "openfoam"
    Capabilities() Capabilities
    PrepareCase(ctx context.Context, req CaseRequest) (CaseDir string, err error)
    Run(ctx context.Context, caseDir string, progress func(ResidualEvent)) (*CaseResult, error)
    ParseSurfaceField(ctx context.Context, caseDir string) (*SurfaceField, error)
}
```

Implementations in `internal/cfd/su2` and `internal/cfd/openfoam` handle watertight surface/volume mesh export, config generation, local/SSH/container execution, live residual streaming to the UI/MCP progress channel, and ingestion of converged `CL/CD/Cm` and surface `Cp`/`Cf` distributions directly into `AeroDB`.

---

## 6. Compute Strategy, Concurrency & Job Scheduler

### 6.1 Pure-Go vs SIMD / CGO / Vulkan Compute Boundary

| Layer / Workload | Default Backend | Optional Acceleration | Rationale |
| :--- | :--- | :--- | :--- |
| Geometry / NURBS / Meshers | Pure Go (`CGO_ENABLED=0`) | — | Deterministic, fast enough (<20 ms rebuild), trivial cross-compile |
| Level 0 / Level 1 (2D Airfoil) | Pure Go | — | 2D panel + IBL converges in <5–20 ms per polar point in pure Go |
| Level 2 VLM (400–2,000 panels) | Pure Go cache-tiled SoA | Go 1.26 SIMD / asm microkernels for Biot-Savart & LU | <100 ms for 400 panels in pure Go; 3–6x speedup with AVX2/NEON |
| Level 3 3D Panel (>2,000 panels) | Pure Go GMRES + FMM | Vulkan Compute Shader (`std430` SSBOs) | Offloads $O(N^2)$ influence matrix-vector products & shares SSBOs directly with `pkg/render/gpu` |
| 6-DOF Flight Simulation | Pure Go zero-alloc | — | <50 µs/step (20,000+ Hz single-core), zero GC pauses |
| 3D Viewport Rendering | Vulkan / OpenGL / Metal (`pkg/render/gpu`) | Pure-Go `pkg/render/swrast` fallback | Hardware GPU in IDE; deterministic headless software rasterizer in CI & MCP |

### 6.2 Concurrency & Priority Job Scheduler (`pkg/sim/scheduler`)

Aperture separates workloads into four isolated scheduling lanes so heavy aerodynamic sweeps or CFD runs never stutter the 240 Hz UI or real-time 6-DOF loop:

1. **Realtime Lane** (dedicated OS thread / `runtime.LockOSThread` optional for real-time 6-DOF + Gio UI render loop): zero heap allocations on hot path, reads telemetry via lock-free SPSC ring buffer.
2. **Interactive Lane** (high priority, cancellable): live geometry regeneration, single-point VLM solve, trim calculation, 3D picking. Superseded jobs are immediately cancelled via `context.CancelFunc` when a user drags a parameter slider.
3. **Batch Compute Lane** (bounded worker pool, `GOMAXPROCS - 2` workers): AeroDB sweeps, MDAO evaluations, batch mission profiles. Uses fixed-index slice writes + deterministic reduction.
4. **External I/O Lane** (unbounded async): SU2/OpenFOAM subprocesses, disk `.aerodb` persistence, MCP Streamable HTTP requests.

---

## 7. NixOS `flake.nix` DevShell & Cross-Platform Build Matrix

### 7.1 Complete `flake.nix` DevShell Design

Aperture manages all toolchains and native graphics libraries declaratively via `flake.nix` (supporting Linux Wayland/Hyprland, X11, and Darwin):

```nix
{
  description = "Aperture — Industrial Aerospace Engineering IDE, CAD, Aero & 6-DOF Simulator";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
        isLinux = pkgs.stdenv.isLinux;

        linuxGuiLibs = with pkgs; [
          wayland
          wayland-protocols
          libxkbcommon
          vulkan-loader
          vulkan-headers
          libGL
          libX11
          libXcursor
          libXfixes
          libXi
          fontconfig
          freetype
        ];
      in {
        devShells.default = pkgs.mkShell {
          name = "aperture-dev";

          nativeBuildInputs = with pkgs; [
            go_1_26              # Go 1.26+ toolchain (fallback to pkgs.go if versioned attr differs)
            pkg-config
            golangci-lint
            gopls
            delve
            glslang              # SPIR-V shader compilation (glslangValidator)
            shaderc              # glslc for Vulkan compute & viewport shaders
            git
          ];

          buildInputs = pkgs.lib.optionals isLinux linuxGuiLibs;

          # Ensure Vulkan ICDs, Wayland, and XKB are discoverable by Gio on NixOS/Hyprland
          LD_LIBRARY_PATH = pkgs.lib.optionalString isLinux (pkgs.lib.makeLibraryPath linuxGuiLibs);
          CGO_ENABLED = "1";

          shellHook = ''
            export APERTURE_DEV=1
            echo "Aperture devShell ready | Go: $(go version)"
          '';
        };

        packages = {
          aperture-cli = pkgs.buildGoModule {
            pname = "aperture-cli";
            version = "0.1.0";
            src = ./.;
            subPackages = [ "cmd/aperture-cli" ];
            env.CGO_ENABLED = 0;
            vendorHash = null; # Updated once go.sum is populated
          };

          aperture-mcp = pkgs.buildGoModule {
            pname = "aperture-mcp";
            version = "0.1.0";
            src = ./.;
            subPackages = [ "cmd/aperture-mcp" ];
            env.CGO_ENABLED = 0;
            vendorHash = null;
          };
        };
      });
}
```

### 7.2 Cross-Platform Build Matrix

| Target OS / Arch | `cmd/aperture` (Native Gio IDE) | `cmd/aperture-cli` & `cmd/aperture-mcp` | GPU Backend |
| :--- | :--- | :--- | :--- |
| **Linux x86_64 / arm64 (Wayland/Hyprland & X11)** | CGO (`wayland`, `libxkbcommon`, `vulkan`/`libGL`) | Pure Go (`CGO_ENABLED=0`), static binary | Vulkan / OpenGL ES 3.2 |
| **macOS arm64 / x86_64** | CGO (Cocoa, Metal, CoreText via Gio) | Pure Go (`CGO_ENABLED=0`) | Metal |
| **Windows x86_64** | Pure Go / Win32 syscalls (Direct3D 11 via Gio) | Pure Go (`CGO_ENABLED=0`) | Direct3D 11 / Vulkan |
| **Headless Linux CI (NixOS)** | Offscreen `pkg/render/swrast` + `pkg/render/plot` | Pure Go (`CGO_ENABLED=0`) | Deterministic Pure-Go Software Rasterizer |

---

## 8. Massive Phased Implementation Roadmap (Phases 0 through 8)

### 8.1 Critical-Path Dependency Graph

```mermaid
flowchart LR
    P0["Phase 0<br/>Repo, Nix Flake,<br/>Foundations"]
    P1["Phase 1<br/>Parametric CAD<br/>& Meshers"]
    P2["Phase 2<br/>Atmo + L0/L1/L2<br/>Aero & AeroDB"]
    P3["Phase 3<br/>Mass, Prop, 6-DOF,<br/>Trim & Eigenmodes"]
    P4["Phase 4<br/>Native Gio IDE &<br/>3D Viewport"]
    P5["Phase 5<br/>Transonic/Supersonic,<br/>L3 Panel & Polhamus"]
    P6["Phase 6<br/>FCS/FBW, Structures,<br/>Mission & E-M"]
    P7["Phase 7<br/>MCP Server, Live IPC<br/>& MDAO Engine"]
    P8["Phase 8<br/>L4 CFD Bridge, Full<br/>V&V & Release"]

    P0 --> P1
    P0 --> P2
    P1 --> P2
    P1 --> P3
    P2 --> P3
    P1 --> P4
    P2 --> P4
    P3 --> P4
    P2 --> P5
    P3 --> P6
    P5 --> P6
    P4 --> P7
    P6 --> P7
    P5 --> P8
    P7 --> P8
```

### 8.2 Phase-by-Phase Execution Plan

| Phase | Core Focus | Go Packages Delivered | Parallel Swarm Workstreams | Quantitative Acceptance Gates |
| :--- | :--- | :--- | :--- | :--- |
| **Phase 0** | **Foundations, Nix Flake & Architecture Gates** | `flake.nix`, `go.mod`, `pkg/units`, `pkg/math3d`, `pkg/coord`, `pkg/model`, `pkg/storage`, `cmd/aperture-cli` | WS-A: Nix flake + CI; WS-B: `units`/`math3d`/`coord`; WS-C: `model` CoW + Command log + `storage` colstore | `nix develop` succeeds on NixOS Wayland; `coord` round-trip error $<10^{-14}$; `RevisionID` deterministic across 100 runs; arch-lint passes |
| **Phase 1** | **Parametric CAD Kernel & Automated Meshers** | `pkg/geom/{airfoil,nurbs,component,control,layout,mesh,io}` | WS-A: Airfoils & NURBS/CST; WS-B: Wing/Fuselage/Nacelle/Controls; WS-C: VLM + 3D watertight + Area-rule meshers; WS-D: STEP/STL/glTF/VSP3/AVL I/O | Watertight `EulerChar == 2` on all closed shells; analytical area/volume/MAC error $<10^{-4}$; Sears-Haack $A(x)$ error $<10^{-3}$; full aircraft rebuild $<20\;\text{ms}$ |
| **Phase 2** | **Atmosphere & Subsonic Multi-Fidelity Aero (L0–L2) + AeroDB** | `pkg/atmo`, `pkg/aero/{l0,l1,l2,db,linalg}`, `pkg/sim` | WS-A: ISA 1976 + Dryden/von Karman; WS-B: L0 DATCOM + L1 2D XFoil-class solver; WS-C: L2 VLM + Trefftz + viscous strip coupling; WS-D: `AeroDB` binary tensor + zero-alloc lookup | ISA checkpoints $<10^{-5}$; NACA 0012 $C_{l_\alpha}$ within $2\%$; elliptic wing Oswald $e = 1.000 \pm 0.005$; 2D polar $<50\;\text{ms}$; 400-panel VLM $<100\;\text{ms}$ |
| **Phase 3** | **Mass/Inertia, Propulsion & 6-DOF Flight Dynamics** | `pkg/mass`, `pkg/prop`, `pkg/flight`, `pkg/refdata` (C172/Navion, B747-100) | WS-A: Mass/CG/fuel travel; WS-B: Piston/Turboprop/Turbojet/Turbofan decks; WS-C: 6-DOF RK4/DOPRI5 + trim + $(A,B,C,D)$ + eigenmodes | Zero-drag energy/angular-momentum drift $<10^{-10}$; quaternion norm drift $<10^{-12}$; 6-DOF step $<50\;\mu\text{s}$; C172 & B747-100 eigenmodes match Roskam/NASA CR-2144 |
| **Phase 4** | **Native Gio Desktop IDE & Hardware/Software 3D Viewport** | `pkg/render/...`, `internal/ui/...`, `cmd/aperture` | WS-A: `pkg/render` (GPU + `swrast` + picking); WS-B: `pkg/render/plot` & `internal/ui/charts`; WS-C: Gio dock, CAD tree, inspector, PFD/HUD | Gio UI frame $<4\;\text{ms}$ (@240 Hz target); deterministic `swrast` golden PNG diff $= 0$ pixels; interactive slider -> CoW rebuild -> 3D redraw at $\ge 60\;\text{FPS}$ |
| **Phase 5** | **Transonic/Supersonic, High-AoA & L3 3D Panel Method** | `pkg/aero/{l3,highspeed,surrogate}`, `pkg/refdata` (ONERA M6, CRM, F-16) | WS-A: L3 Morino/Katz-Plotkin 3D panel + Vulkan compute offload; WS-B: Korn $M_{dd}$, Eminton-Lord area rule, oblique shock/Prandtl-Meyer; WS-C: Polhamus vortex lift + post-stall blending | Exact Sears-Haack $D_w/q$ error $<1\%$; ONERA M6 $C_p(x)$ shock location within $\pm 3\% c$; Polhamus delta $C_L(\alpha)$ matches wind tunnel within $5\%$ |
| **Phase 6** | **FCS/FBW, Structures/Aeroelasticity & Mission / E-M** | `pkg/fcs`, `pkg/structures`, `pkg/systems`, `pkg/mission` | WS-A: FBW DAG + gain scheduler + MIL-STD-1797 HQ; WS-B: V-n + wingbox $V(y)/M(y)/T(y)$ + flutter/divergence screening; WS-C: Mission segments + $P_s$ E-M envelopes | F-16 NASA TP-1538 relaxed static stability stabilized to Level-1 HQ; $P_s$ contours & corner speed validated against published F-16 flight-test charts |
| **Phase 7** | **AI-First MCP Server, Live IDE IPC, MDAO & Production Blueprints** | `pkg/mcp`, `pkg/mdao`, `pkg/blueprint/...`, `internal/ui/ipc`, `cmd/aperture-mcp` | WS-A: MCP stdio + Streamable HTTP server & JSON schemas; WS-B: Live IDE Unix socket ghost-preview + approve/reject; WS-C: DOE + Kriging + NSGA-II MDAO; WS-D: `pkg/blueprint` (HLR, PDF/A-1b, DXF R2018, STEP AP242+PMI, 1:1 flat-patterns, ply-book, DFM gate, MIL-DTL-31000B TDP) | 100% MCP protocol & JSON Schema compliance; closed-loop AI agent reduces cruise drag $\ge 5\%$ maintaining trim & static margin; STEP AP242 B-Rep & 1:1 DXF closure verified; DFM defect-injection suite 100% catch rate; deterministic TDP SHA-256 |
| **Phase 8** | **External L4 CFD Bridge, Full V&V Certification Suite & 1.0 Release** | `internal/cfd/{su2,openfoam}`, `pkg/vv`, full benchmark suite (Ref-1..Ref-4) | WS-A: SU2 & OpenFOAM adapters; WS-B: Complete AIAA G-077 / NASA-STD-7009 V&V + TDP certification report generator; WS-C: Cross-platform packaging & release hardening | All 4 reference aircraft (C172, B747/CRM, F-16, HALE UAV) pass automated V&V & TDP/DFM gates in CI; end-to-end SU2 case export/ingest verified; zero critical race/fuzz defects |
