# Aperture Master Plan — 03: Aerodynamics, Atmosphere & Multi-Fidelity Solvers

**Document ID:** `APERTURE-PLAN-03`  
**Owner:** Aerodynamics & Multi-Fidelity Solver Lead (`lead-aero`)  
**Module:** `github.com/cinderflaer/aperture` (Go 1.26+)  
**Schema Versions:** `aperture.aerodb.v1`, `aperture.aircraft.v1`  
**Status:** Master Engineering Specification (Pre-Implementation)

---

## 1. Executive Architecture, Coordinate Frames & Shared Contracts

Aperture's aerodynamics engine is an industrial-grade, deterministic, multi-fidelity physics kernel written in pure Go (with optional SIMD microkernels and Vulkan compute offload for large 3D panel systems). It spans the entire aerospace design-and-simulation envelope—from conceptual subsonic drag buildup (< 1 ms) through XFoil-class 2D viscous-inviscid airfoil analysis, multi-surface 3D Vortex Lattice Method (VLM) with nonlinear viscous stall coupling, 3D thick-body Morino/Katz-Plotkin panel analysis, transonic/supersonic wave drag & high-AoA fighter vortex lift, up to external SU2/OpenFOAM RANS CFD orchestration—all unified into a zero-allocation, real-time `AeroDB` lookup tensor consumed by the 6-DOF flight dynamics engine (`pkg/flight`) and native 3D viewport (`pkg/render`).

### 1.1 Multi-Fidelity Solver Hierarchy

| Level | Package | Physics Model | Typical Runtime | Primary Use Cases |
| :--- | :--- | :--- | :--- | :--- |
| **Level 0** | `pkg/aero/l0` | Raymer / USAF DATCOM / Hoerner component drag buildup + finite-wing slopes | `< 1 ms` | Interactive parametric sliders, conceptual sizing, baseline $C_{D,0}$ |
| **Level 1** | `pkg/aero/l1` | 2D linear-vorticity streamfunction panel + Karman-Tsien + Drela-Giles IBL ($e^N$ transition, LSB, TE separation) | `< 50 ms` (20-pt polar) | Airfoil design, section polars $(c_l, c_d, c_m, C_p)$, L2 viscous strip input |
| **Level 2** | `pkg/aero/l2` | 3D multi-surface Horseshoe/Ring VLM + Trefftz-plane $C_{D,i}$ + ground effect + rotary/control derivatives + L1 viscous decambering | `< 100 ms` (400 panels) | Full-aircraft lift/stability/control derivatives, spanload $c_l(y)$, nonlinear stall |
| **Level 3** | `pkg/aero/l3` | 3D watertight Morino/Katz-Plotkin source-doublet panel method + pressure-Kutta wake + surface $C_p$/$C_f$ | `0.3 – 3 s` (2k–8k panels) | Wing-body-nacelle interference, fuselage upwash, thick-body 3D $C_p$ |
| **High-Speed** | `pkg/aero/highspeed` | Korn $M_{dd}$, Lock wave drag, transonic buffet/AC shift, oblique-shock/Prandtl-Meyer, Eminton-Lord Area Rule, Polhamus vortex lift, Viterna post-stall | `< 20 ms` | Transonic airliners, supersonic fighters, high-AoA/post-stall envelopes |
| **Level 4** | `pkg/aero/cfd` & `internal/cfd` | Async external SU2 / OpenFOAM Euler/RANS bridge + Co-Kriging fusion | Minutes–Hours (async) | High-fidelity validation, shock/separation capture, `AeroDB` delta calibration |

### 1.2 Canonical Go Package Layout

Aligned with `docs/plan/01-architecture.md` (`@lead-arch` #11, #16):

```text
github.com/cinderflaer/aperture/
├── pkg/atmo/                   # ISA 1976, MIL-HDBK-310, humidity, wind shear, microburst, Dryden/von Karman
├── pkg/aero/
│   ├── types.go                # Shared AeroQuery, AeroCoeffs, ControlSlot, SolverDiagnostics, Provenance
│   ├── options.go              # SolveOption, ProgressEvent, cancellation hooks
│   ├── viz.go                  # AeroFieldMesh, SpanLoad, StreamlineSet, VortexSheet, MachCone producers
│   ├── l0/                     # Level 0: Raymer/DATCOM/Hoerner drag buildup & rapid slopes
│   ├── l1/                     # Level 1: 2D viscous-inviscid coupled airfoil solver (XFoil-class)
│   ├── l2/                     # Level 2: 3D VLM (horseshoe & ring), Trefftz, derivatives, viscous decambering
│   ├── l3/                     # Level 3: 3D watertight source-doublet panel method (Morino/Katz-Plotkin)
│   ├── highspeed/              # Transonic M_dd/buffet, supersonic shock-expansion, Eminton-Lord Area Rule, Polhamus, post-stall
│   ├── cfd/                    # Level 4: CFDRunner interface, mesh/case exporters, field ingestors
│   ├── db/                     # AeroDB multi-dim tensor, zero-alloc Lookup, Spanload, binary .aerodb I/O
│   ├── surrogate/              # Kriging, Co-Kriging, Polyharmonic RBF surrogates for MDAO & multi-fidelity fusion
│   └── linalg/                 # Blocked LU, GMRES(m), Barnes-Hut/FMM, SoA SIMD kernels, optional Vulkan compute
└── internal/cfd/
    ├── su2/                    # SU2 local/remote runner, .su2/.cfg generator, residual/VTU parser
    └── openfoam/               # OpenFOAM case generator, simpleFoam/rhoSimpleFoam runner, log/VTK parser
```

### 1.3 Coordinate Frames, Sign Conventions & Reference Quantities

All internal quantities use strict **SI units** (`m, kg, s, rad, K, Pa, N, N·m, W, J`).

1. **CAD / Geometry Frame (`CAD`)**: Right-handed. `+X` aft (Fuselage Station, STA/FS), `+Y` right (Buttock Line, BL), `+Z` up (Waterline, WL). All `pkg/geom` inputs (`AirfoilSection`, `VLMMesh`, `PanelMesh`, `AreaDistribution`) arrive in `CAD`.
2. **Body Frame (`Body`, FRD)**: Right-handed. `+X` forward, `+Y` right, `+Z` down.
   Given moment reference point $\mathbf{r}_{\text{ref,CAD}} = (X_{\text{ref}}, Y_{\text{ref}}, Z_{\text{ref}})$:
   $$X_b = X_{\text{ref}} - X_{\text{CAD}}, \qquad Y_b = Y_{\text{CAD}} - Y_{\text{ref}}, \qquad Z_b = Z_{\text{ref}} - Z_{\text{CAD}}$$
   Notice the rotation matrix from `CAD` to `Body` is $\mathbf{R}_{b \leftarrow \text{CAD}} = \text{diag}(-1, +1, -1)$ (proper rotation of $180^\circ$ about $+Y$, $\det = +1$).
3. **Stability Frame (`Stab`)**: Body frame rotated by $-\alpha$ about $+Y_b$.
4. **Wind Frame (`Wind`)**: Stability frame rotated by $+\beta$ about $+Z_s$.
   For air-relative body velocity $\mathbf{V}_b = (u, v, w)$ with $V = \|\mathbf{V}_b\|$:
   $$\alpha = \operatorname{atan2}(w, u), \qquad \beta = \arcsin\!\left(\operatorname{clamp}\!\left(\frac{v}{V}, -1, 1\right)\right)$$
   Body-to-Wind force transformation:
   $$\begin{bmatrix} -C_D \\ C_Y \\ -C_L \end{bmatrix}_{\text{wind}} = \mathbf{R}_{w \leftarrow b}(\alpha, \beta) \begin{bmatrix} C_X \\ C_Y \\ C_Z \end{bmatrix}_{\text{body}}$$
   where
   $$\mathbf{R}_{w \leftarrow b}(\alpha, \beta) = \begin{bmatrix} \cos\alpha\cos\beta & \sin\beta & \sin\alpha\cos\beta \\ -\cos\alpha\sin\beta & \cos\beta & -\sin\alpha\sin\beta \\ -\sin\alpha & 0 & \cos\alpha \end{bmatrix}$$
   and inversely $\mathbf{R}_{b \leftarrow w} = \mathbf{R}_{w \leftarrow b}^T$.
5. **Angular Rates & Moments (Body FRD)**:
   - Rates $(p, q, r)$: $+p$ roll right, $+q$ pitch nose up, $+r$ yaw nose right.
   - Moments $(l, m, n)$ and coefficients $(C_l, C_m, C_n)$ about `MomentRef`: $+C_l$ roll right, $+C_m$ pitch nose up, $+C_n$ yaw nose right.
   - Nondimensional rates:
     $$\hat{p} = \frac{p \, b_{\text{ref}}}{2 V}, \quad \hat{q} = \frac{q \, \bar{c}}{2 V}, \quad \hat{r} = \frac{r \, b_{\text{ref}}}{2 V}, \quad \hat{\dot{\alpha}} = \frac{\dot{\alpha} \, \bar{c}}{2 V}, \quad \hat{\dot{\beta}} = \frac{\dot{\beta} \, b_{\text{ref}}}{2 V}$$
6. **Control Surface Sign Conventions (NASA / Roskam / Stevens-Lewis)**:
   Fixed-size 16-slot array `Controls [16]float64` (zero-allocation hot path for `@lead-flight`):
   - `ControlElevator` (`de > 0` TE down $\Rightarrow C_{m_{\delta_e}} < 0$)
   - `ControlAileron` (`da > 0` right TE down, left TE up $\Rightarrow C_{l_{\delta_a}} < 0$)
   - `ControlRudder` (`dr > 0` TE left $\Rightarrow C_{n_{\delta_r}} < 0$)
   - `ControlFlap` (`df > 0` TE down), `ControlSlat` (`dle > 0` LE down), `ControlSpeedbrake` (`dsb` $\in [0,1]$), `ControlGear` (`dgear` $\in [0,1]$), plus slots for canard, flaperon, spoiler-L/R, elevon-L/R, ruddervator-L/R, and custom surfaces.

### 1.4 Shared Solver Types, Diagnostics & Provenance (`pkg/aero`)

```go
package aero

import (
	"context"
	"time"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

type ControlSlot uint8

const (
	ControlElevator ControlSlot = iota
	ControlAileron
	ControlRudder
	ControlFlap
	ControlSlat
	ControlSpeedbrake
	ControlGear
	ControlCanard
	ControlSpoilerLeft
	ControlSpoilerRight
	ControlFlaperonLeft
	ControlFlaperonRight
	ControlElevonLeft
	ControlElevonRight
	ControlCustom0
	ControlCustom1
	NumControlSlots = 16
)

const (
	AeroFlagExtrapolated uint32 = 1 << iota
	AeroFlagStall
	AeroFlagBuffet
	AeroFlagVortexBreakdown
	AeroFlagTransonic
	AeroFlagSupersonic
	AeroFlagGroundEffect
)

// RefGeometry defines nondimensionalization reference quantities in SI units.
type RefGeometry struct {
	SRef      float64     // Reference wing area [m^2]
	BRef      float64     // Reference wingspan [m]
	CMAC      float64     // Mean aerodynamic chord [m]
	MomentRef math3d.Vec3 // Moment reference point in CAD frame [m]
}

// Provenance uniquely identifies a deterministic solver execution (aligned with pkg/model & pkg/mcp).
type Provenance struct {
	RunID          string    // UUIDv7 run identifier
	CacheKey       string    // SHA-256(canonical_json(RevisionID, SolverID, SolverVersion, SolverConfig, AtmoConfig, Seed))
	RevisionID     string    // "rev:<sha256>" of immutable AircraftModel
	SolverID       string    // e.g. "aero.l1.xfoil", "aero.l2.vlm", "aero.l3.panel3d"
	SolverVersion  string    // Semver + math kernel revision
	DeterministicSeed uint64 // Explicit RNG seed (0 if purely deterministic)
	Timestamp      time.Time
}

// SolverDiagnostics is embedded in every aero solver output for V&V (@lead-qa #13) and UI inspection.
type SolverDiagnostics struct {
	Converged      bool
	Iterations     int
	FinalResidual  float64
	CondEst        float64 // Estimated condition number of linear system (or 0 if N/A)
	ElapsedNs      int64
	ProvenanceHash string
	Warnings       []string
}

type ProgressEvent struct {
	RunID        string
	SolverLevel  int
	Stage        string
	Completed    int
	Total        int
	ResidualNorm float64
	Elapsed      time.Duration
	Message      string
}

type SolveOptions struct {
	Progress   func(ProgressEvent)
	MaxWorkers int
	UseGPU     bool
	Seed       uint64
}

type SolveOption func(*SolveOptions)

func WithProgress(fn func(ProgressEvent)) SolveOption { return func(o *SolveOptions) { o.Progress = fn } }
func WithWorkers(n int) SolveOption                   { return func(o *SolveOptions) { o.MaxWorkers = n } }
func WithGPU(enable bool) SolveOption                 { return func(o *SolveOptions) { o.UseGPU = enable } }
func WithSeed(seed uint64) SolveOption                { return func(o *SolveOptions) { o.Seed = seed } }
```

---

## 2. Atmosphere & Environment Engine (`pkg/atmo`)

The environment engine supplies exact thermodynamic, transport, wind, and stochastic turbulence fields to every aerodynamic solver and to the 6-DOF flight simulator.

### 2.1 US Standard Atmosphere 1976 / ISA (0 to 86 km)

#### Geometric to Geopotential Altitude
Using the standard Earth radius $R_E = 6,356,766.0\text{ m}$ and standard gravity $g_0 = 9.80665\text{ m/s}^2$:
$$h = \frac{R_E \, Z}{R_E + Z}, \qquad Z = \frac{R_E \, h}{R_E - h}$$
For $Z > 86,000\text{ m}$ ($h > 84,852.0458\text{ m}$), the atmosphere clamps gracefully with a diagnostic warning (or transitions to upper-atmosphere exponential scale-height extrapolation for high-altitude screening).

#### Exact 7-Layer Base Table (ISA / US Standard Atmosphere 1976)
Universal gas constant $R^* = 8314.32\text{ J/(kmol}\cdot\text{K)}$, sea-level mean molecular weight $M_0 = 28.9644\text{ kg/kmol}$, specific gas constant for dry air $R_d = R^*/M_0 = 287.052874\text{ J/(kg}\cdot\text{K)}$, specific heat ratio $\gamma = 1.4$:

| Layer $b$ | Base Geopotential $h_b$ [m] | Base Temp $T_b$ [K] | Lapse Rate $L_b$ [K/m] | Base Pressure $P_b$ [Pa] |
| :---: | :---: | :---: | :---: | :---: |
| 0 (Troposphere) | `0.0` | `288.15` | `-0.0065` | `101325.0` |
| 1 (Tropopause) | `11000.0` | `216.65` | `0.0` | `22632.06397` |
| 2 (Stratosphere 1) | `20000.0` | `216.65` | `+0.0010` | `5474.88867` |
| 3 (Stratosphere 2) | `32000.0` | `228.65` | `+0.0028` | `868.01868` |
| 4 (Stratopause) | `47000.0` | `270.65` | `0.0` | `110.90631` |
| 5 (Mesosphere 1) | `51000.0` | `270.65` | `-0.0028` | `66.93887` |
| 6 (Mesosphere 2) | `71000.0` | `214.65` | `-0.0020` | `3.95642` |
| Top (Mesopause) | `84852.0` | `186.946` | — | `0.37338` |

*Implementation Note:* Base pressures $P_b$ are computed programmatically at package `init()` from $P_0 = 101325.0\text{ Pa}$ using the exact layer formulas below so that layer boundaries are $C^0$ continuous to machine epsilon ($< 10^{-15}$).

#### Layer Integration Equations
For geopotential altitude $h \in [h_b, h_{b+1}]$:
$$T(h) = T_b + L_b (h - h_b)$$
- **Gradient layer ($L_b \neq 0$)**:
  $$P(h) = P_b \left( \frac{T_b}{T(h)} \right)^{\frac{g_0}{R_d L_b}}$$
- **Isothermal layer ($L_b = 0$)**:
  $$P(h) = P_b \exp\!\left( -\frac{g_0 (h - h_b)}{R_d T_b} \right)$$
- **Density (dry air)**:
  $$\rho(h) = \frac{P(h)}{R_d T(h)}$$

### 2.2 Non-Standard Atmospheres (MIL-HDBK-310 & $\Delta T_{\text{ISA}}$)

Aperture supports:
1. **ISA + $\Delta T_{\text{ISA}}$**: Constant temperature offset $\Delta T$ applied to $T(h)$ while keeping hydrostatic pressure $P(h)$ computed from either standard pressure altitude (aerospace performance standard: $P = P_{\text{ISA}}(h)$, $\rho = P / (R_d (T_{\text{ISA}} + \Delta T))$) or re-integrated hydrostatic balance.
2. **MIL-HDBK-310 Envelope Profiles**: Built-in tabulated altitude-temperature-density profiles (`MIL310_Hot1Pct`, `MIL310_Hot10Pct`, `MIL310_Cold1Pct`, `MIL310_Cold10Pct`, `MIL310_Polar`, `MIL310_Tropical`, `MIL310_HighDensity1Pct`, `MIL310_LowDensity1Pct`) using piecewise-linear temperature interpolation in geopotential altitude and exact hydrostatic pressure integration per segment.

### 2.3 Humidity, Density Altitude & Gas Transport Properties

- **Saturation Vapor Pressure (Arden Buck equation, accurate to $< 0.05\%$ over $-80^\circ\text{C}$ to $+50^\circ\text{C}$)**:
  For $T_c = T - 273.15$ [°C]:
  $$e_s(T_c) = \begin{cases} 611.21 \exp\!\left( \left(18.678 - \frac{T_c}{234.5}\right)\frac{T_c}{257.14 + T_c} \right), & T_c \ge 0 \\ 611.15 \exp\!\left( \left(23.036 - \frac{T_c}{333.7}\right)\frac{T_c}{279.82 + T_c} \right), & T_c < 0 \end{cases} \quad [\text{Pa}]$$
  With relative humidity $\phi \in [0, 1]$, partial vapor pressure $e = \phi \, e_s$, mole fraction $x_v = e / P$, and moist-air density:
  $$\rho_{\text{moist}} = \frac{P}{R_d T}\left(1 - x_v \left(1 - \frac{M_v}{M_d}\right)\right), \qquad \frac{M_v}{M_d} = 0.62198$$
- **Density Altitude ($h_D$)**: Found by inverting $\rho_{\text{ISA}}(h_D) = \rho_{\text{actual}}$ via bracketed Newton-Raphson (converges in $\le 4$ iterations to $< 10^{-6}\text{ m}$).
- **Speed of Sound**: $a = \sqrt{\gamma R_{\text{eff}} T}$ (dry air: $a = \sqrt{1.4 \, R_d \, T}$).
- **Sutherland Dynamic Viscosity**:
  $$\mu(T) = \frac{\beta_s \, T^{3/2}}{T + S}, \qquad \beta_s = 1.458 \times 10^{-6}\text{ kg/(m}\cdot\text{s}\cdot\text{K}^{1/2}), \quad S = 110.4\text{ K}$$
- **Airspeed Conversions (Compressible Isentropic)**:
  - Impact pressure: $q_c = P \left[\left(1 + \frac{\gamma-1}{2}M^2\right)^{\frac{\gamma}{\gamma-1}} - 1\right]$ (subsonic $M \le 1$); Rayleigh-Pitot formula for $M > 1$:
    $$\frac{q_c + P}{P} = \left(\frac{\gamma+1}{2}M^2\right)^{\frac{\gamma}{\gamma-1}} \left(\frac{\gamma+1}{2\gamma M^2 - (\gamma-1)}\right)^{\frac{1}{\gamma-1}}$$
  - Calibrated Airspeed (CAS): $V_{\text{CAS}} = a_0 \sqrt{\frac{2}{\gamma-1}\left[\left(\frac{q_c}{P_0}+1\right)^{\frac{\gamma-1}{\gamma}} - 1\right]}$ (subsonic; Newton inversion of Rayleigh-Pitot for supersonic CAS).
  - Equivalent Airspeed (EAS): $V_{\text{EAS}} = V_{\text{TAS}}\sqrt{\rho / \rho_0}$.

### 2.4 Steady Wind Shear, Atmospheric Boundary Layer & Microburst

1. **Steady Wind & Shear**: Piecewise-linear or spline wind table $(W_N(z), W_E(z), W_D(z))$ plus Planetary Boundary Layer (PBL) logarithmic/power-law shear near terrain:
   $$W(h_{\text{AGL}}) = W_{20} \frac{\ln(h_{\text{AGL}}/z_0)}{\ln(h_{20}/z_0)}, \qquad h_{20} = 6.096\text{ m (20 ft)}, \; z_0 \in [0.01, 0.5]\text{ m}$$
2. **Microburst / Downburst (Oseguera-Bowles / NASA Langley Analytical Model)**:
   Axisymmetric cylindrical velocity field centered at $(x_0, y_0)$ with core radius $R_m$, characteristic height $z_m$, and peak outflow $U_m$:
   $$u_r(r, z) = \frac{\lambda R_m}{2}\left(1 - e^{-(r/R_m)^2}\right)\left(e^{-z/z^*} - e^{-z/\epsilon}\right)$$
   $$w_z(r, z) = -\lambda \, e^{-(r/R_m)^2} \left[ z^*\left(e^{-z/z^*} - 1\right) - \epsilon\left(e^{-z/\epsilon} - 1\right) \right]$$
   satisfies exact incompressible continuity $\frac{1}{r}\frac{\partial(r u_r)}{\partial r} + \frac{\partial w_z}{\partial z} = 0$, ensuring physically consistent vertical downdraft and horizontal outflow shear during approach/takeoff simulations.

### 2.5 Continuous Stochastic Turbulence (MIL-F-8785C / MIL-HDBK-1797)

Aperture implements both **Dryden** and **von Kármán** continuous stochastic turbulence models with explicit deterministic seeding (`Seed uint64`).

#### Scale Lengths & Intensities
- **Low Altitude ($h_{\text{AGL}} < 1000\text{ ft} = 304.8\text{ m}$)**:
  $$L_w = h_{\text{AGL}}, \qquad L_u = L_v = \frac{h_{\text{AGL}}}{(0.177 + 0.0027001 \, h_{\text{AGL}})^{1.2}}$$
  $$\sigma_w = 0.1 \, W_{20}, \qquad \sigma_u = \sigma_v = \frac{\sigma_w}{(0.177 + 0.0027001 \, h_{\text{AGL}})^{0.4}}$$
  where $W_{20}$ is the 20-ft wind speed (`7.72 m/s` light, `15.43 m/s` moderate, `23.15 m/s` severe).
- **Medium/High Altitude ($h_{\text{AGL}} > 2000\text{ ft} = 609.6\text{ m}$)**:
  $L_u = L_v = L_w = 533.4\text{ m}$ (`1750 ft` for Dryden; `2500 ft` = `762.0 m` for von Kármán); $\sigma_u = \sigma_v = \sigma_w$ interpolated from MIL-F-8785C exceedance probability tables (Light $10^{-1}$, Moderate $10^{-2}$, Severe $10^{-3}$).
- **Transition Zone ($304.8\text{ m} \le h_{\text{AGL}} \le 609.6\text{ m}$)**: Linear interpolation of $L_i$ and $\sigma_i$.

#### Dryden Forming Filters (Exact Rational Transfer Functions)
With airspeed $V$, wingspan $b$, and unit-variance white noise input $\eta_i(t)$:
$$H_u(s) = \sigma_u \sqrt{\frac{2 L_u}{\pi V}} \frac{1}{1 + \frac{L_u}{V} s}$$
$$H_v(s) = \sigma_v \sqrt{\frac{L_v}{\pi V}} \frac{1 + \frac{\sqrt{3} L_v}{V} s}{\left(1 + \frac{L_v}{V} s\right)^2}, \qquad H_w(s) = \sigma_w \sqrt{\frac{L_w}{\pi V}} \frac{1 + \frac{\sqrt{3} L_w}{V} s}{\left(1 + \frac{L_w}{V} s\right)^2}$$
Rotational gust rates (spanwise/chordwise spatial gradients):
$$H_p(s) = \sigma_w \sqrt{\frac{0.8}{V}} \frac{(\pi / (4 b))^{1/6}}{L_w^{1/3} \left(1 + \frac{4 b}{\pi V} s\right)}, \qquad H_q(s) = \frac{s/V}{1 + \frac{4 b}{\pi V} s} H_w(s), \qquad H_r(s) = \frac{-s/V}{1 + \frac{3 b}{\pi V} s} H_v(s)$$

#### von Kármán Forming Filters (Rational Approximations per MIL-HDBK-1797)
Since the exact von Kármán PSDs contain irrational $(1 + (1.339 L \Omega)^2)^{-5/6}$ and $-11/6$ exponents, Aperture uses the standard aerospace high-accuracy rational approximations (accurate to $< 1.5\%$ over $\Omega L \in [10^{-2}, 10^2]$):
$$H_u^{\text{vK}}(s) = \sigma_u \sqrt{\frac{2 L_u}{\pi V}} \frac{1 + 0.25 \frac{L_u}{V} s}{1 + 1.357 \frac{L_u}{V} s + 0.1987 \left(\frac{L_u}{V} s\right)^2}$$
$$H_v^{\text{vK}}(s) = \sigma_v \sqrt{\frac{L_v}{\pi V}} \frac{1 + 2.7478 \frac{L_v}{V} s + 0.3398 \left(\frac{L_v}{V} s\right)^2}{1 + 2.9958 \frac{L_v}{V} s + 1.9754 \left(\frac{L_v}{V} s\right)^2 + 0.1539 \left(\frac{L_v}{V} s\right)^3}$$
with $H_w^{\text{vK}}(s)$ identical in form to $H_v^{\text{vK}}(s)$ using $(\sigma_w, L_w)$.

#### Discrete-Time Realization & Determinism
Each continuous filter is realized in controllable canonical state-space $(\mathbf{A}_c, \mathbf{B}_c, \mathbf{C}_c, \mathbf{D}_c)$ and integrated per simulation step $\Delta t$ via exact **Tustin (bilinear) transform** with white-noise variance scaling $1/\sqrt{\Delta t}$. Random variates are generated by a self-contained deterministic `PCG64` PRNG seeded with `TurbulenceConfig.Seed` + Ziggurat standard normal sampler, guaranteeing bit-identical gust histories across OS/CPU architectures for CI regression (`@lead-qa` #13).

### 2.6 Go Interfaces (`pkg/atmo`)

Aligned with `@lead-flight` (#14):

```go
package atmo

// AtmoState is a zero-allocation value struct returned on the 6-DOF hot path.
type AtmoState struct {
	T            float64 // Static temperature [K]
	P            float64 // Static pressure [Pa]
	Rho          float64 // Density [kg/m^3]
	SpeedOfSound float64 // Speed of sound a [m/s]
	Mu           float64 // Dynamic viscosity [Pa*s]
	AltGeopot    float64 // Geopotential altitude [m]
	AltDensity   float64 // Density altitude [m]
}

type Atmosphere interface {
	Sample(altGeom float64) AtmoState
	SampleMoist(altGeom, relHumidity float64) AtmoState
}

type WindSample struct {
	WindNED       [3]float64 // Total wind + gust velocity in NED [m/s]
	GustRatesBody [3]float64 // Rotational gust rates (p_g, q_g, r_g) in Body FRD [rad/s]
}

type TurbulenceModel uint8
const (
	TurbNone TurbulenceModel = iota
	TurbDryden
	TurbVonKarman
)

type TurbulenceConfig struct {
	Model      TurbulenceModel
	Severity   uint8   // 0=Light, 1=Moderate, 2=Severe, 3=Custom
	W20        float64 // 20-ft wind speed [m/s]
	Seed       uint64  // Explicit deterministic RNG seed
}

type Turbulence struct {
	cfg   TurbulenceConfig
	rng   pcg64State
	state [18]float64 // Fixed-size filter states (u, v, w, p, q, r) — zero heap allocs
}

func NewTurbulence(cfg TurbulenceConfig) *Turbulence
func (t *Turbulence) Reset(seed uint64)
func (t *Turbulence) Step(dt, tas, altAGL, span float64) WindSample
```

---

## 3. Level 0 Solver: Conceptual Component Drag Buildup & Rapid Aerodynamics (`pkg/aero/l0`)

Level 0 executes in `< 1 ms` on every parametric geometry edit, giving engineers immediate $C_{D,0}$, $L/D_{\max}$, $C_{L_\alpha}$, and $C_{L_{\max}}$ feedback before higher-fidelity solves complete.

### 3.1 Component Parasite Drag Buildup (Raymer / USAF DATCOM / Hoerner)

$$C_{D,0,\text{subsonic}} = \frac{1}{S_{\text{ref}}} \sum_{c \in \text{components}} C_{f,c} \, FF_c \, Q_c \, S_{\text{wet},c} + C_{D,\text{misc}} + C_{D,L\&P}$$

#### Skin-Friction Coefficient $C_f$ with Eckert Reference Temperature
For each component $c$ of characteristic length $l_c$ and roughness height $k_c$:
1. **Reynolds Number & Cutoff**:
   $$Re_c = \frac{\rho V l_c}{\mu}, \qquad Re_{\text{cutoff}} = \begin{cases} 38.21 (l_c / k_c)^{1.053}, & M < 0.9 \\ 44.62 (l_c / k_c)^{1.053} M^{1.16}, & M \ge 0.9 \end{cases}$$
   Effective Reynolds number: $Re_{\text{eff}} = \min(Re_c, Re_{\text{cutoff}})$.
2. **Laminar Flat-Plate $C_{f,\text{lam}}$ (Blasius)**:
   $$C_{f,\text{lam}} = \frac{1.328}{\sqrt{Re_{\text{eff}}}}$$
3. **Compressible Turbulent Flat-Plate $C_{f,\text{turb}}$ (Eckert Reference Temperature + White-Christoph / Prandtl-Schlichting)**:
   Recovery temperature $T_r = T_\infty (1 + r \frac{\gamma-1}{2} M^2)$ with recovery factor $r = Pr^{1/3} \approx 0.89$ (turbulent). Eckert reference temperature:
   $$T^* = T_\infty \left( 0.5 + 0.039 M^2 + 0.5 \frac{T_w}{T_\infty} \right)$$
   (for adiabatic wall $T_w = T_r$, $T^*/T_\infty = 1 + 0.039 M^2 + 0.5 r \frac{\gamma-1}{2} M^2$).
   Evaluating $\rho^* = \rho_\infty (T_\infty/T^*)$, $\mu^* = \mu(T^*)$, and $Re^* = \rho^* V l_c / \mu^*$:
   $$C_{f,\text{turb}} = \frac{0.455}{\left(\log_{10} Re^*\right)^{2.58}} \frac{\rho^*}{\rho_\infty}$$
   (closely matches Van Driest II within $< 1.5\%$ up to $M = 5$ at negligible computational cost).
4. **Laminar-to-Turbulent Transition Blending**:
   Given laminar run fraction $f_{\text{lam}} = x_{\text{tr}}/l_c$:
   $$C_{f,c} = f_{\text{lam}} C_{f,\text{lam}}(Re_{\text{tr}}) + \left( C_{f,\text{turb}}(Re_{\text{eff}}) - f_{\text{lam}} C_{f,\text{turb}}(Re_{\text{tr}}) \right)$$

#### Component Form Factors ($FF$)
- **Wings, Tails, Struts, Pylons**:
  $$FF_{\text{wing}} = \left[ 1 + \frac{0.6}{(x/c)_m}\left(\frac{t}{c}\right) + 100\left(\frac{t}{c}\right)^4 \right] \left[ 1.34 \, M^{0.18} (\cos \Lambda_m)^{0.28} \right]$$
  (for $M < 0.2$, the Mach factor is clamped to $1.0$ to prevent unphysical drop below unity).
- **Fuselages & Smooth Canopies** (fineness ratio $f = l / \sqrt{4 A_{\max}/\pi}$):
  $$FF_{\text{fuse}} = 1 + \frac{60}{f^3} + \frac{f}{400}$$
- **Nacelles & Smooth External Stores**:
  $$FF_{\text{nac}} = 1 + \frac{0.35}{f}$$

#### Interference ($Q$), Miscellaneous & Excrescence Drag
- **Interference Factors $Q_c$**: High/mid-wing `1.0`, low-wing unfilleted `1.1–1.25`, fuselage-mounted nacelle `1.3–1.5`, pylon-mounted nacelle `1.0` (if $d > 1.0 D_{\text{nac}}$), conventional tail `1.04–1.05`, T-tail `1.03`.
- **Fuselage Upsweep Drag**: $D/q_{\text{upsweep}} = 3.83 \, u^{2.5} A_{\max}$ ($u$ = aft upsweep angle in radians).
- **Base Drag** (blunt aft fuselage / nozzle base area $A_{\text{base}}$):
  $$C_{D,\text{base}} = \frac{A_{\text{base}}}{S_{\text{ref}}} \begin{cases} 0.139 + 0.419 (M - 0.161)^2, & M < 1.0 \\ 0.064 + 0.042 (M - 3.84)^2, & M \ge 1.0 \text{ (clamped } \ge 0.04) \end{cases}$$
- **Cooling & Intake Spillage Drag**: Addressed via additive spillage correlation $\Delta C_{D,\text{spill}} = K_{\text{spill}} \frac{A_{\text{cap}}}{S_{\text{ref}}} \left(1 - \frac{A_0}{A_{\text{cap}}}\right)$ linked to `pkg/prop` mass-flow ratio.
- **External Stores & Pylons (Hoerner)**: Per-store $(D/q)_s$ summed with rack/pylon interference factor $Q_{\text{store}} \in [1.3, 1.5]$.
- **Landing Gear Drag**: Retractable/fixed strut + wheel-well + tire drag per Raymer Table 12.6 scaled by deployment fraction $\delta_{\text{gear}} \in [0,1]$.
- **Excrescence & Leakage ($C_{D,L\&P}$)**: Configurable percentage of total component drag (`2–5%` clean sailplane/airliner, `5–10%` supersonic fighter, `10–15%` utility/GA).

### 3.2 Rapid Subsonic Lift, Oswald Efficiency & Moment Slopes

- **DATCOM / Lowry-Polhamus Finite-Wing Lift Curve Slope**:
  $$C_{L_\alpha,\text{wing}} = \frac{2\pi \, AR}{2 + \sqrt{4 + \frac{AR^2 \beta^2}{\eta^2}\left(1 + \frac{\tan^2\Lambda_{c/2}}{\beta^2}\right)}} \left(\frac{S_{\text{exposed}}}{S_{\text{ref}}}\right) F_{\text{fuse}}$$
  where $\beta = \sqrt{1 - M^2}$, $\eta = c_{l_\alpha}/(2\pi/\beta) \approx 0.95$, and fuselage lift factor $F_{\text{fuse}} = 1.07 (1 + d/b)^2$ (capped at $S_{\text{exposed}} F_{\text{fuse}} / S_{\text{ref}} \le 0.98$).
- **Oswald Efficiency $e$**: Straight-wing ($e = 1.78(1 - 0.045 AR^{0.68}) - 0.64$) or swept-wing ($\Lambda_{\text{LE}} > 30^\circ$: $e = 4.61(1 - 0.045 AR^{0.68})(\cos\Lambda_{\text{LE}})^{0.15} - 3.1$), blended smoothly over $\Lambda_{\text{LE}} \in [15^\circ, 30^\circ]$.
- **Maximum Lift & High-Lift Devices**:
  $$C_{L_{\max}} = 0.9 \, c_{l_{\max,\text{2D}}} \cos\Lambda_{c/4} + \sum_k \Delta C_{L_{\max,k}} \frac{S_{\text{flapped},k}}{S_{\text{ref}}} \cos\Lambda_{\text{hinge},k}$$

---

## 4. Level 1 Solver: 2D Viscous-Inviscid Airfoil Solver — XFoil-Class in Pure Go (`pkg/aero/l1`)

`pkg/aero/l1` is a pure-Go implementation of a **simultaneous viscous-inviscid coupled 2D airfoil solver** following the Drela-Giles (XFoil/ISES) mathematical formulation. It computes $C_l, C_d, C_{d,p}, C_{d,f}, C_{m,c/4}$, surface $C_p(x)$, skin friction $C_f(x)$, boundary-layer thickness $\delta^*(x), \theta(x)$, transition $x_{\text{tr}}/c$, and separation $x_{\text{sep}}/c$ across $(\alpha, Re, M)$.

### 4.1 Geometry Conditioning & Paneling

Input `pkg/geom.AirfoilSection` (ordered TE-upper $\to$ LE $\to$ TE-lower) is re-paneled via cubic arc-length spline $s \in [0, S_{\text{tot}}]$ into $N$ nodes (default $N = 160$, configurable $80 \dots 320$) using curvature-weighted cosine bunching so panels cluster tightly at the leading edge and trailing edge. A wake trajectory of $N_w \approx 30$ panels extends $1.0\,c$ downstream along the inviscid dividing streamline with geometric stretching ratio $1.15$.

### 4.2 Inviscid Linear-Vorticity Streamfunction Panel Method

On each airfoil panel $j$ (nodes $j \to j+1$), the vortex sheet strength varies linearly: $\gamma(s) = \gamma_j (1 - s/l_j) + \gamma_{j+1}(s/l_j)$. If the airfoil has a blunt trailing edge of thickness $t_{\text{TE}} > 10^{-5} c$, a closing TE panel carries uniform source $\sigma_{\text{TE}} = \frac{1}{2}(\gamma_1 - \gamma_N) (\hat{\mathbf{s}}_{\text{TE}} \times \hat{\mathbf{t}}_{\text{TE}})$ and vorticity $\gamma_{\text{TE}} = \frac{1}{2}(\gamma_1 - \gamma_N) (\hat{\mathbf{s}}_{\text{TE}} \cdot \hat{\mathbf{t}}_{\text{TE}})$.

The total streamfunction at airfoil node $i$ equals a constant internal streamfunction $\Psi_0$:
$$\Psi(x_i, y_i) = U_\infty (y_i \cos\alpha - x_i \sin\alpha) + \sum_{j=1}^{N} A_{ij} \gamma_j + \sum_{k=1}^{N+N_w-1} B_{ik} \sigma_k = \Psi_0, \qquad i = 1 \dots N$$
where:
- $A_{ij}$ is the exact analytical streamfunction influence of linear vorticity on panel $j$ at node $i$.
- $B_{ik}$ is the exact analytical streamfunction influence of piecewise-constant boundary-layer transpiration sources $\sigma_k$ on airfoil and wake panels.
- Kutta condition closes the $(N+1) \times (N+1)$ inviscid system for $(\gamma_1, \dots, \gamma_N, \Psi_0)$:
  $$\gamma_1 + \gamma_N = 0 \quad \text{(or extrapolated sharp-TE bisector condition when } t_{\text{TE}} = 0\text{)}$$

**Speedup Optimization:** The $(N+1)\times(N+1)$ inviscid matrix $\mathbf{A}$ depends **only on airfoil geometry**, NOT on $\alpha$, $Re$, or $M$! We compute its LU factorization **once per airfoil** and solve for two basis solutions $\boldsymbol{\gamma}^{(0)}$ ($\alpha = 0^\circ$) and $\boldsymbol{\gamma}^{(90)}$ ($\alpha = 90^\circ$), plus the mass-defect sensitivity matrix:
$$D_{ij} = \frac{\partial u_{e,i}}{\partial m_j} = \left( \mathbf{A}^{-1} \mathbf{B} \right)_{ij} \quad \text{(viscous-inviscid coupling matrix)}$$
so any inviscid $\alpha$ is an $O(N)$ linear combination $\boldsymbol{\gamma}_{\text{inv}}(\alpha) = \boldsymbol{\gamma}^{(0)}\cos\alpha + \boldsymbol{\gamma}^{(90)}\sin\alpha$.

### 4.3 Compressibility Correction (Karman-Tsien)

Inviscid incompressible surface speed $q_{\text{inc}}$ is mapped to compressible $C_p$ and edge Mach $M_e$ via the Karman-Tsien rule ($\beta = \sqrt{1 - M_\infty^2}$, $\lambda = \frac{M_\infty^2}{(1 + \beta)^2}$):
$$C_p = \frac{C_{p,\text{inc}}}{\beta + \frac{M_\infty^2}{1 + \beta}\frac{C_{p,\text{inc}}}{2}}, \qquad u_{e,\text{comp}} = \frac{q_{\text{inc}}(1 - \lambda)}{1 - \lambda (q_{\text{inc}}/U_\infty)^2}$$
Local edge Mach number $M_e$ and density ratio $\rho_e/\rho_\infty$ follow from exact isentropic relations. (If $M_{e,\max} > 1.05$, a supercritical shock-flag warning is emitted and L1 waves into transonic wave-drag augmentation in `pkg/aero/highspeed`.)

### 4.4 Integral Boundary-Layer (IBL) Formulation & Closures

Marching along upper and lower surfaces from the stagnation point $\xi = 0$ through the wake ($\xi > S$), each BL station $i$ carries three primary unknowns: momentum thickness $\theta_i$, displacement thickness $\delta^*_i$, and either amplification factor $\tilde{n}_i$ (laminar) or maximum shear-stress coefficient square-root $C_\tau^{1/2}$ (turbulent/wake).

#### Governing Equations (Compressible Integral Form)
1. **Momentum Integral Equation**:
   $$\frac{d\theta}{d\xi} + \left(2 + H - M_e^2\right)\frac{\theta}{u_e}\frac{du_e}{d\xi} = \frac{C_f}{2}$$
   where $H = \delta^*/\theta$ and kinematic shape parameter $H_k = \frac{H - 0.290 M_e^2}{1 + 0.113 M_e^2}$.
2. **Kinetic Energy Shape Parameter Equation**:
   $$\theta \frac{d H^*}{d\xi} + \left(2 H^{**} + H^*(1 - H)\right)\frac{\theta}{u_e}\frac{du_e}{d\xi} = 2 C_D - H^* \frac{C_f}{2}$$
   where $H^* = \theta^*/\theta$ is the energy shape parameter and $C_D$ is the dissipation coefficient.
3. **Third Equation (Regime-Dependent)**:
   - **Laminar ($e^N$ Transition Criterion)**:
     $$\frac{d\tilde{n}}{d\xi} = \frac{d\tilde{n}}{d Re_\theta}(H_k) \cdot \frac{d Re_\theta}{d\xi}(H_k, \theta)$$
     using Drela's envelope approximation of Orr-Sommerfeld spatial amplification rates. Transition occurs at the station where $\tilde{n} = N_{\text{crit}}$ (default $N_{\text{crit}} = 9.0$ for free flight, user-configurable `1.0–12.0` to match wind-tunnel turbulence intensity $Tu$, or forced trip $x_{\text{trip}}/c$).
   - **Turbulent & Wake (Green / Drela Lag-Entrainment Equation)**:
     $$\frac{\delta}{C_\tau}\frac{d C_\tau}{d\xi} = 5.6 \left( C_{\tau,\text{eq}}^{1/2} - C_\tau^{1/2} \right) + 2\delta \left\{ \frac{4}{3\delta^*}\left[\frac{C_f}{2} - \left(\frac{H_k - 1}{6.7 H_k}\right)^2\right] - \frac{1}{u_e}\frac{du_e}{d\xi} \right\}$$

#### Closure Relations
- **Laminar Initialization**: Thwaites stagnation-point initialization $\theta_0 = \sqrt{\frac{0.075 \nu}{du_e/d\xi}}$, $H_k = 2.2$, followed by Falkner-Skan analytical fits for $H^*(H_k)$, $Re_\theta C_f / 2$, and $Re_\theta C_D / H^*$.
- **Turbulent Closures**: Swafford-Drela $C_f(H_k, Re_\theta, M_e)$, Drela $H^*(H_k, Re_\theta, M_e)$ (valid through separated flow $H_k > 4.0$), equilibrium shear stress $C_{\tau,\text{eq}}(H_k, H^*, U_s)$, and dissipation $C_D = \frac{C_f}{2} U_s + C_\tau (1 - U_s)$.
- **Laminar Separation Bubble (LSB) & Trailing-Edge Separation**: Because the IBL is solved **simultaneously** with the inviscid edge velocity via the global Newton system (never direct-mode prescribed $u_e$), the Goldstein separation singularity is completely eliminated! When $H_k > 3.8$ in a laminar region, $d\tilde{n}/d\xi$ surges sharply, triggering transition inside the separated shear layer and naturally reattaching as a turbulent BL (capturing LSB pressure plateaus and drag jumps). Near $C_{l,\max}$, turbulent trailing-edge separation ($C_f \le 0, H_k > 3.5$) grows smoothly upstream without divergence.

### 4.5 Global Coupled Newton Solver & Force Extraction

The transpiration mass defect $m_i = \rho_{e,i} u_{e,i} \delta^*_i$ couples directly into the inviscid edge velocity:
$$u_{e,i} = u_{e,i,\text{inv}}(\alpha) + \sum_{j=1}^{N+N_w} D_{ij} m_j$$
Discretizing the 3 IBL equations between stations $i-1$ and $i$ via trapezoidal/backward-Euler finite differences yields a sparse-plus-dense Newton system of size $3(N+N_w) + 1$ (including optional prescribed-$C_l$ constraint $\Delta\alpha$). Because $u_e$ depends densely on $m$, we eliminate the local $3\times 3$ block-tridiagonal structure via block Gaussian elimination while carrying the dense $D_{ij}$ columns—matching XFoil's exact $O(N^2)$ per-iteration cost (~0.3 ms/iteration in Go).

- **Convergence Criterion**: $\max(|\Delta\theta/\theta|, |\Delta\delta^*/\delta^*|, |\Delta C_\tau^{1/2}/C_\tau^{1/2}|) < 10^{-4}$ (typically 6–15 iterations; max 60 with adaptive under-relaxation $\omega \in [0.1, 1.0]$).
- **Drag & Lift Extraction**:
  - **Total Drag (Squire-Young at wake end $N_{\text{end}}$)**:
    $$C_d = 2 \theta_{\text{end}} \left(\frac{u_{e,\text{end}}}{U_\infty}\right)^{\frac{H_{\text{end}} + 5}{2}}$$
  - **Skin-Friction Drag**: $C_{d,f} = \oint C_f(s) \frac{dx}{ds} ds$ (projected onto freestream).
  - **Pressure Drag**: $C_{d,p} = C_d - C_{d,f}$ (exact split required by `@lead-qa` #13).
  - **Lift & Pitching Moment**: Trapezoidal integration of surface $C_p(x,y)$ around the airfoil contour about $(0.25 c, 0)$.

### 4.6 Go API (`pkg/aero/l1`)

```go
package l1

type AirfoilSolverConfig struct {
	NumPanels     int     // Default 160
	NCrit         float64 // e^N transition criterion, default 9.0
	ForcedTripUp  float64 // Forced transition x/c upper (1.0 = free)
	ForcedTripLow float64 // Forced transition x/c lower (1.0 = free)
	MaxIter       int     // Default 60
	Tol           float64 // Default 1e-4
	Viscous       bool    // True for coupled IBL, false for inviscid panel
}

type AirfoilPointResult struct {
	Alpha, Mach, Re   float64
	Cl, Cd, Cdp, Cdf  float64
	CmC4              float64
	XtrUpper, XtrLow  float64 // Transition x/c
	XsepUpper, XsepLow float64 // Separation x/c (1.0 if attached)
	X, Y, Cp, Cf      []float64 // Surface distributions
	DeltaStar, Theta  []float64 // BL thickness distributions
	Diag              aero.SolverDiagnostics
}

type PolarResult struct {
	AirfoilID string
	Mach, Re  float64
	Points    []AirfoilPointResult
	ClAlpha   float64 // Fitted linear slope [1/rad]
	Alpha0L   float64 // Zero-lift AoA [rad]
	ClMax     float64
	AlphaStall float64
	CdMin     float64
	Diag      aero.SolverDiagnostics
}

func SolvePolar(ctx context.Context, sec *geom.AirfoilSection, mach, re float64, alphas []float64, cfg AirfoilSolverConfig, opts ...aero.SolveOption) (*PolarResult, error)
```

---

## 5. Level 2 Solver: 3D Vortex Lattice Method (VLM) & Viscous Coupling (`pkg/aero/l2`)

`pkg/aero/l2` solves arbitrary multi-surface 3D lifting configurations (main wing, LERX/strake, canard, horizontal & vertical tails, winglets, struts, and deflected control surfaces) in `< 100 ms` for 400 panels.

### 5.1 Multi-Surface Lattice & Vortex Formulations

Input is `pkg/geom.VLMMesh` (CAD frame, SI meters). Each lifting surface is discretized into $N_c \times N_s$ quadrilateral panels (cosine chordwise & spanwise spacing recommended).

1. **Horseshoe Vortex VLM (Default Steady)**:
   - Bound vortex filament lies along each panel's $1/4$-chord line ($\mathbf{r}_A \to \mathbf{r}_B$).
   - Collocation point $\mathbf{r}_c$ lies at the $3/4$-chord, spanwise midpoint of the panel.
   - Two semi-infinite trailing vortex legs extend from $\mathbf{r}_A$ and $\mathbf{r}_B$ in the freestream (or body-$X$) wake direction $\hat{\mathbf{u}}_w$.
2. **Vortex-Ring VLM (Wake Roll-Up & Unsteady Mode)**:
   - Closed 4-segment vortex rings with leading segment at panel $1/4$-chord; trailing-edge panels shed free wake rings convected with local induced velocity $\mathbf{V}_\infty + \mathbf{V}_{\text{ind}}$ for exact canard-wing and wing-tail wake interaction.
3. **Vortex Core Regularization (Vatistas / Scully)**:
   To eliminate singular induced velocities when a canard or wing trailing vortex passes close to a downstream tail collocation point:
   $$\mathbf{V}_{\text{seg}}(\mathbf{r}) = \frac{\Gamma}{4\pi} \frac{\mathbf{r}_1 \times \mathbf{r}_2}{\|\mathbf{r}_1 \times \mathbf{r}_2\|^2 + (r_c \|\mathbf{r}_0\|)^2} \left[ \mathbf{r}_0 \cdot \left(\frac{\mathbf{r}_1}{\|\mathbf{r}_1\|} - \frac{\mathbf{r}_2}{\|\mathbf{r}_2\|}\right) \right]$$
   with core radius $r_c = 10^{-3} \bar{c}$ (scaled to panel span).

### 5.2 Prandtl-Glauert Compressibility & Ground Effect

- **Compressibility (Göthert Transformation, $M < 0.85$)**:
  Transform all coordinates by $x' = x / \beta$, $y' = y$, $z' = z$ ($\beta = \sqrt{1 - M_\infty^2}$), assemble the incompressible AIC in primed space (scaling normals consistently), solve for $\boldsymbol{\Gamma}'$, and recover physical forces. This preserves exact sweep-angle compressibility scaling (unlike naive $1/\beta$ post-scaling).
- **Ground Effect (Image Vortex Lattice)**:
  When `HeightAGL > 0` and `HeightAGL < 2.0 * BRef`, every vortex element at $(x, y, z)$ in Earth-oriented ground coordinates is paired with an opposite-circulation mirror image $(x, y, 2 z_{\text{ground}} - z)$ in the AIC matrix $\mathbf{A}_{\text{eff}} = \mathbf{A}_{\text{real}} + \mathbf{A}_{\text{image}}$, capturing both the lift augmentation ($\Delta C_L > 0$) and induced-drag reduction ($\Delta C_{D,i} < 0$) automatically.

### 5.3 Boundary Conditions, Rotary Kinematics & Control Surfaces

Flow tangency at each collocation point $i$:
$$\sum_{j=1}^{N} A_{ij} \Gamma_j = -\mathbf{V}_{\text{local},i} \cdot \hat{\mathbf{n}}_i$$
where $A_{ij} = \mathbf{v}_{ij} \cdot \hat{\mathbf{n}}_i$ is the unit-circulation normalwash, and:
$$\mathbf{V}_{\text{local},i} = \mathbf{V}_\infty(\alpha, \beta) - \boldsymbol{\omega} \times (\mathbf{r}_i - \mathbf{r}_{\text{ref}})$$
with $\boldsymbol{\omega} = (p, q, r)$ transformed from Body FRD to CAD frame.

- **Control Surface Deflection**: Panels belonging to control surface $k$ have their normal vector rotated by deflection $\delta_k$ about the surface's 3D `HingeLine` (Rodrigues rotation). For small-perturbation linear derivatives, the linearized RHS is simply $\frac{\partial \text{RHS}_i}{\partial \delta_k} = -\mathbf{V}_\infty \cdot (\hat{\mathbf{h}}_k \times \hat{\mathbf{n}}_i)$, allowing **all stability and control derivatives to be solved in a single batch back-substitution using the same LU factorization of $\mathbf{A}$**!
- **Complete Derivative Set Computed**:
  - Static: $C_{L_\alpha}, C_{m_\alpha}, C_{Y_\beta}, C_{l_\beta}, C_{n_\beta}$
  - Rotary: $C_{L_q}, C_{m_q}, C_{l_p}, C_{n_p}, C_{l_r}, C_{n_r}$ (exact RHS for unit $\hat{p}, \hat{q}, \hat{r}$)
  - Acceleration ($\dot{\alpha}$ downwash lag):
    $$C_{L_{\dot{\alpha}}} = 2 C_{L_{\alpha,H}} \eta_H \frac{S_H}{S_{\text{ref}}} \frac{l_H}{\bar{c}} \frac{\partial \epsilon}{\partial \alpha}, \qquad C_{m_{\dot{\alpha}}} = -C_{L_{\dot{\alpha}}} \frac{l_H}{\bar{c}}$$
    where $\frac{\partial\epsilon}{\partial\alpha}$ is extracted directly from the VLM wing-induced downwash at the horizontal tail collocation points!
  - Control & Hinge Moments: $C_{L_{\delta_k}}, C_{m_{\delta_k}}, C_{Y_{\delta_k}}, C_{l_{\delta_k}}, C_{n_{\delta_k}}$, plus hinge moment coefficients $C_{h,0}, C_{h_\alpha}, C_{h_\delta}$ integrated directly from panel Kutta-Joukowski loads aft of each hinge line:
    $$C_{h,k} = \frac{1}{q_\infty S_{c,k} \bar{c}_{c,k}} \sum_{i \in \text{ctrl } k} \left[ (\mathbf{r}_{\text{cp},i} - \mathbf{r}_{\text{hinge},k}) \times \mathbf{F}_i \right] \cdot \hat{\mathbf{h}}_k$$

### 5.4 Near-Field Forces & Far-Field Trefftz-Plane Induced Drag

1. **Near-Field Kutta-Joukowski Theorem**:
   For each bound vortex segment $i$ of vector $\mathbf{l}_i = \mathbf{r}_{B,i} - \mathbf{r}_{A,i}$ and local midpoint velocity $\mathbf{V}_{\text{mid},i}$ (including freestream, rotation, and induced velocity from all other vortices):
   $$\mathbf{F}_i = \rho \Gamma_i \, (\mathbf{V}_{\text{mid},i} \times \mathbf{l}_i)$$
   Summing $\mathbf{F}_i$ and $(\mathbf{r}_{\text{mid},i} - \mathbf{r}_{\text{ref}}) \times \mathbf{F}_i$ gives total lift, sideforce, and moments $(C_L, C_Y, C_l, C_m, C_n)$.
2. **Far-Field Trefftz-Plane Induced Drag (Canonical)**:
   Project all trailing vortex filaments onto the Trefftz plane ($x \to +\infty$, normal to $\mathbf{V}_\infty$). Let $s_k$ be the 2D wake strip from node $A_k$ to $B_k$ with net shed circulation $\Gamma_{\text{strip},k} = \sum_{i \in \text{strip } k} \Gamma_i$ and unit normal $\hat{\mathbf{n}}_{T,k}$. The normalwash induced at strip midpoint $k$ by all wake strips $m$ in the 2D Trefftz plane is:
   $$w_{n,k} = \frac{1}{2\pi} \sum_{m=1}^{N_{\text{strips}}} \Gamma_{\text{strip},m} \, \mathbf{v}^{\text{2D}}_{km} \cdot \hat{\mathbf{n}}_{T,k}$$
   Then exact induced drag and Oswald efficiency are:
   $$D_{i,\text{Trefftz}} = -\frac{\rho}{2} \sum_{k=1}^{N_{\text{strips}}} \Gamma_{\text{strip},k} \, w_{n,k} \, \Delta s_k, \qquad C_{D,i} = \frac{D_{i,\text{Trefftz}}}{q_\infty S_{\text{ref}}}, \qquad e = \frac{C_L^2}{\pi \, AR \, C_{D,i}}$$
   *V&V Guarantee:* For an elliptic planform wing, $e = 1.000 \pm 0.002$ (`@lead-qa` #7). Both near-field and Trefftz $C_{D,i}$ are reported in `SolverDiagnostics` / `VLMSolution`.

### 5.5 Viscous Strip-Theory Coupling ($\alpha$-Method / Decambering for Realistic 3D Stall)

Pure inviscid VLM predicts linear lift forever and zero viscous drag. Aperture couples each spanwise strip $k$ (with local chord $c_k$, local $Re_k$, local $M_{\perp,k} = M_\infty \cos\Lambda_k$, and airfoil section polar from Level 1) via the **iterative decambering method** (Mukherjee & Gopalarathnam):

1. Precompute (or fetch from cache) Level-1 viscous 2D airfoil polars $c_{l,\text{2D}}(\alpha)$, $c_{d,\text{2D}}(\alpha)$, $c_{m,\text{2D}}(\alpha)$ at root/tip/kink stations and interpolate spanwise.
2. Solve inviscid VLM to get initial strip lift $c_{l,\text{VLM},k}$ and effective local AoA:
   $$\alpha_{\text{eff},k} = \frac{c_{l,\text{VLM},k}}{2\pi} + \alpha_{0L,k} - \Delta\alpha_k$$
3. Compute nonlinear residual $R_k = c_{l,\text{2D}}(\alpha_{\text{eff},k}) - c_{l,\text{VLM},k}$.
4. Update the decambering angle $\Delta\alpha_k$ (modifying panel normal vectors along strip $k$) using a damped quasi-Newton (Broyden) step:
   $$\Delta\boldsymbol{\alpha}^{(n+1)} = \Delta\boldsymbol{\alpha}^{(n)} + \omega \, \mathbf{J}^{-1} \mathbf{R}^{(n)}$$
   with $\omega \in [0.2, 0.8]$, until $\|\mathbf{R}\|_\infty < 10^{-3}$ (typically 5–12 iterations, reusing the VLM LU factorization!).
5. Integrate viscous profile drag $C_{D,p+f} = \frac{1}{S_{\text{ref}}} \sum_k c_{d,\text{2D}}(\alpha_{\text{eff},k}) \, c_k \Delta s_k$ and viscous pitching moment correction $\Delta C_m$, plus Level-0 fuselage/nacelle/misc drag $C_{D,0,\text{non-lifting}}$.

This captures realistic 3D stall progression (root stall vs tip stall), wing twist/washout effectiveness, and full drag polars at `< 150 ms` per AoA.

---

## 6. Level 3 Solver: 3D Thick-Body Source-Doublet Panel Method (`pkg/aero/l3`)

`pkg/aero/l3` resolves 3D thickness, wing-body-nacelle interference, fuselage upwash, and accurate 3D surface pressure distributions $C_p(\mathbf{r})$ on watertight `pkg/geom.PanelMesh` shells (verified $V - E + F = 2$ via `PanelMesh.IsWatertight()`).

### 6.1 Morino / Katz-Plotkin Dirichlet Internal Potential Formulation

For an irrotational, incompressible potential flow $\nabla^2 \Phi = 0$ external to closed body surface $S_B$ with thin trailing wake sheet $S_W$, Green's identity expresses the perturbation potential $\phi(\mathbf{r})$ at any point in the flowfield using surface source strength $\sigma$ and doublet strength $\mu$:
$$\phi(\mathbf{r}) = -\frac{1}{4\pi} \iint_{S_B} \sigma \frac{1}{r} \, dS + \frac{1}{4\pi} \iint_{S_B} \mu \, \mathbf{n} \cdot \nabla\left(\frac{1}{r}\right) dS + \frac{1}{4\pi} \iint_{S_W} \mu_W \, \mathbf{n}_W \cdot \nabla\left(\frac{1}{r}\right) dS$$

Applying the **Dirichlet internal potential boundary condition** ($\Phi_{\text{internal}} = \Phi_\infty \Rightarrow \phi_{\text{internal}} = 0$ just inside each panel collocation point $\mathbf{r}_i$):
1. **Known Source Strengths** (zero normal flow $\frac{\partial \Phi}{\partial n} = 0$ on $S_B$):
   $$\sigma_j = -\mathbf{V}_{\text{local},j} \cdot \hat{\mathbf{n}}_j$$
2. **Linear System for Unknown Doublet Strengths $\mu_j$**:
   $$\sum_{j=1}^{N_B} C_{ij} \mu_j + \sum_{k=1}^{N_W} W_{ik} \mu_{W,k} = -\sum_{j=1}^{N_B} B_{ij} \sigma_j, \qquad i = 1 \dots N_B$$
   where:
   - $B_{ij} = -\frac{1}{4\pi} \iint_{S_j} \frac{1}{\|\mathbf{r}_i - \mathbf{r}'\|} dS'$ (constant-source potential influence)
   - $C_{ij} = \frac{1}{4\pi} \iint_{S_j} \frac{\partial}{\partial n'}\left(\frac{1}{\|\mathbf{r}_i - \mathbf{r}'\|}\right) dS'$ (constant-doublet solid-angle influence; diagonal $C_{ii} = -\frac{1}{2}$)
   - $W_{ik}$ is the wake doublet sheet influence from trailing-edge `TEEdges` shed downstream.

### 6.2 Analytical Near-Field Integrals & Far-Field Multipole Acceleration

- **Near-Field ($r_c \le 5 \, d_j$)**: Exact Hess-Smith / Newman / Katz-Plotkin analytical closed-form solid-angle and $\ln$/$\operatorname{atan2}$ edge integrals in panel-local coordinates $(\xi, \eta, \zeta)$ for both triangular and quadrilateral panels (with planar projection correction for mildly warped quads).
- **Far-Field ($r_c > 5 \, d_j$)**: Point-source and point-doublet multipole approximation:
  $$B_{ij} \approx -\frac{A_j}{4\pi r_{ij}}, \qquad C_{ij} \approx \frac{A_j \, (\mathbf{r}_{ij} \cdot \hat{\mathbf{n}}_j)}{4\pi r_{ij}^3}$$
  yielding a $5\times$ assembly speedup with $< 10^{-5}$ relative potential error. For $N_B > 4000$, `pkg/aero/linalg` switches automatically to Barnes-Hut / FMM octree + GMRES(m) ($O(N \log N)$).

### 6.3 Kutta Condition & Iterative Pressure-Kutta Refinement

- **Linear Morino Kutta Condition (Initial Pass)**: At each trailing-edge `TEEdge` $k$ separating upper-surface panel $u(k)$ and lower-surface panel $l(k)$:
  $$\mu_{W,k} = \mu_{u(k)} - \mu_{l(k)}$$
  Eliminating $\mu_{W,k}$ folds $W_{ik}$ directly into columns $u(k)$ and $l(k)$ of $\mathbf{C}$!
- **Nonlinear Pressure-Kutta Refinement (Swept / Crossflow Wings)**: On highly swept wings, spanwise velocity differences make $\mu_u - \mu_l$ slightly non-zero in $\Delta C_p$ at the TE. An optional 3–5 iteration Newton loop adjusts $\mu_{W,k}$ so that $C_{p,u(k)} - C_{p,l(k)} = 0$ to $< 10^{-4}$ across every trailing edge.

### 6.4 Surface Velocity, Pressure Recovery & Viscous Strip Post-Processing

Because $\Phi_{\text{total}} = \Phi_\infty + \mu$ on the exterior surface $S_B$, the total tangential velocity on panel $i$ is:
$$\mathbf{V}_{t,i} = \mathbf{V}_{\infty,t,i} - \nabla_s \mu_i$$
The surface gradient $\nabla_s \mu_i$ is computed via weighted least-squares fit over panel $i$'s 1-ring topological neighbors (preserving second-order accuracy on unstructured tri/quad meshes and never crossing sharp TE/wing-body crease edges).
- Incompressible $C_{p,0,i} = 1 - \|\mathbf{V}_{t,i}\|^2 / V_\infty^2$, compressibility-corrected via Karman-Tsien for $M_\infty \le 0.85$.
- Forces and moments are integrated over all $N_B$ panels: $\mathbf{F} = -q_\infty \sum_i C_{p,i} A_i \hat{\mathbf{n}}_i$, with fuselage upwash $\Delta \alpha_{\text{upwash}}(y)$ extracted directly along lifting-surface quarter-chords.
- Surface skin-friction $C_f(\mathbf{r})$ is estimated by tracing inviscid surface streamlines (or marching 2D integral boundary layers along streamline/chordwise strips) and written directly to `AeroFieldMesh.Cf`.

---

## 7. Transonic, Supersonic & High-AoA Fighter Aerodynamics (`pkg/aero/highspeed`)

`pkg/aero/highspeed` extends Aperture from subsonic conceptual/panel regimes into **transonic airliners ($M \in [0.70, 0.95]$)**, **supersonic fighters ($M \in [1.05, 3.5+]$)**, and **high-AoA / post-stall maneuvering ($\alpha \in [-180^\circ, +180^\circ]$)**.

### 7.1 Transonic Regime ($0.70 \lesssim M \lesssim 1.20$)

#### Drag Divergence Mach Number ($M_{dd}$, Korn Equation with Sweep)
For each lifting surface (using weighted spanwise average or station-by-station integration):
$$M_{dd} = \frac{\kappa_A}{\cos\Lambda_{c/4}} - \frac{(t/c)}{\cos^2\Lambda_{c/4}} - \frac{C_L}{10 \cos^3\Lambda_{c/4}}$$
where technology factor $\kappa_A = 0.87$ (conventional NACA 4/5/6-series) or $\kappa_A = 0.95$ (NASA SC(2) supercritical airfoils, automatically inferred from airfoil crest/aft-camber geometry or user-specified).

#### Critical Mach & Lock's Fourth-Power Wave Drag Rise
Define $M_{\text{cr}} = M_{dd} - (0.1 / 80)^{1/3} \approx M_{dd} - 0.10772$ (where $\frac{\partial C_{D,w}}{\partial M} = 0.1$ at $M_{dd}$). For $M_{\text{cr}} < M \le M_{\text{trans,hi}}$ (typically $M_{dd} + 0.06$):
$$C_{D,w,\text{trans}}(M, C_L) = 20 \, (M - M_{\text{cr}})^4$$
Across the transonic pinch ($M \in [M_{dd} + 0.06, 1.20]$), $C_{D,w}$ is blended with $C^1$ cubic Hermite interpolation into the supersonic Area Rule wave drag $C_{D,w,\text{sup}}(M)$ (Section 7.3), ensuring zero discontinuities for 6-DOF acceleration through Mach 1.

#### Transonic Aerodynamic Center Shift & Mach Tuck
Between $M_{\text{cr}}$ and $M = 1.25$, the wing aerodynamic center shifts smoothly aft from $x_{ac,\text{sub}} \approx 0.25\,\bar{c}$ toward $x_{ac,\text{sup}} \approx 0.50\,\bar{c}$ via a logistic/smoothstep transition $s(M) \in [0, 1]$:
$$\Delta x_{ac}(M) = \left(x_{ac,\text{sup}} - x_{ac,\text{sub}}\right) s(M), \qquad \Delta C_{m,\text{tuck}}(M, C_L) = -C_L \frac{\Delta x_{ac}(M)}{\bar{c}}$$

#### Transonic Buffet Boundary Estimation
Estimates shock-induced separation buffet onset $C_{L,\text{buffet}}(M)$ using swept supercritical/conventional correlations calibrated to $M_{dd}$:
$$C_{L,\text{buffet}}(M) = C_{L,\text{buffet,0}} \cos^2\Lambda_{c/4} \cdot \left[ 1 - \left(\frac{\max(0, M - M_{\text{cr}})}{\Delta M_{\text{buffet}}}\right)^2 \right]$$
Whenever $C_L > C_{L,\text{buffet}}(M)$, `AeroCoeffs.Flags |= AeroFlagBuffet` is asserted for cockpit HUD/PFD alerts and flight-envelope protection.

### 7.2 Supersonic 2D & 3D Lifting Theory ($M > 1.05$)

#### 2D Exact Oblique-Shock & Prandtl-Meyer Shock-Expansion Theory
For supersonic airfoils (diamond, biconvex, thin fighter sections) with $\beta = \sqrt{M_\infty^2 - 1}$:
1. **Linearized Ackeret Baseline (Fast & V&V Truth)**:
   $$c_l = \frac{4 \alpha}{\beta}, \qquad c_{d,w} = \frac{4}{\beta}\left(\alpha^2 + \frac{1}{c}\int_0^c \left[\left(\frac{dz_t}{dx}\right)^2 + \left(\frac{dz_c}{dx}\right)^2\right] dx\right), \qquad c_{m,c/2} = 0$$
2. **Exact Nonlinear Shock-Expansion Solver**:
   Marches along upper and lower airfoil segments from LE to TE:
   - **Compression corner ($\Delta\theta > 0$, Oblique Shock)**: Solves the exact $\theta$-$\beta$-$M$ relation for the weak shock wave angle $\beta_s$ via Newton-Raphson:
     $$\tan\theta = 2 \cot\beta_s \frac{M_1^2 \sin^2\beta_s - 1}{M_1^2 (\gamma + \cos 2\beta_s) + 2}$$
     If $\theta > \theta_{\max}(M_1)$ (detached bow shock), flags `DetachedShock` and falls back to modified Newtonian / Billig shock standoff pressure. Downstream Mach $M_2$ and pressure ratio $p_2/p_1$ follow exact Rankine-Hugoniot jump relations.
   - **Expansion corner ($\Delta\theta < 0$, Prandtl-Meyer Fan)**: Solves $\nu(M_2) = \nu(M_1) + |\Delta\theta|$ via Newton-Raphson on the exact Prandtl-Meyer function:
     $$\nu(M) = \sqrt{\frac{\gamma+1}{\gamma-1}} \arctan\!\sqrt{\frac{\gamma-1}{\gamma+1}(M^2 - 1)} - \arctan\!\sqrt{M^2 - 1}$$
     with isentropic pressure ratio $p_2/p_1 = \left(\frac{1 + \frac{\gamma-1}{2}M_1^2}{1 + \frac{\gamma-1}{2}M_2^2}\right)^{\frac{\gamma}{\gamma-1}}$.
   - Integrates exact surface $C_p = \frac{2}{\gamma M_\infty^2}(p/p_\infty - 1)$ around upper and lower surfaces for nonlinear $c_l, c_{d,w}, c_m$.

#### 3D Supersonic Wings & Mach-Cone Zone of Influence
For each lifting surface with leading-edge sweep $\Lambda_{\text{LE}}$ and trailing-edge sweep $\Lambda_{\text{TE}}$, compute the Mach-cone leading-edge parameter:
$$m_{\text{LE}} = \beta \cot\Lambda_{\text{LE}}, \qquad \beta = \sqrt{M_\infty^2 - 1}$$
- **$m_{\text{LE}} < 1$ (Subsonic Leading Edge)**: Wing LE lies *inside* the Mach cone; leading-edge suction is partially preserved and conical-flow / Evvard lift slope uses complete elliptic integral $E(k)$ with $k = \sqrt{1 - m_{\text{LE}}^2}$:
  $$C_{L_\alpha,\text{delta}} = \frac{2\pi \, m_{\text{LE}}}{\beta \, E(\sqrt{1 - m_{\text{LE}}^2})}$$
- **$m_{\text{LE}} \ge 1$ (Supersonic Leading Edge)**: Wing LE lies *outside* the Mach cone; upper and lower surfaces are completely decoupled; 3D tip Mach-cone loss reduces the 2D Ackeret slope $4/\beta$ by factor $\left(1 - \frac{1}{2 \, AR \, \beta}\right)$ (for $AR \cdot \beta \ge 1$), and leading-edge suction vanishes ($K_p \to 1 / C_{L_\alpha} \Rightarrow C_{D,i} = C_L \tan\alpha = C_L^2 / C_{L_\alpha}$).

### 7.3 Supersonic Area Rule Wave Drag (Eminton-Lord & Sears-Haack)

Aperture computes zero-lift supersonic wave drag **directly from the 3D aircraft geometry** via `pkg/geom.GeometryKernel.AreaDistribution(mach, rollAngles, xStations)` (`@lead-arch` #22), which slices the full watertight aircraft with Mach planes inclined at $\mu = \arcsin(1/M)$ across $N_\theta$ roll angles $\theta_k \in [0, 2\pi)$ (default $N_\theta = 36$) and projects the intersected areas onto the normal plane to yield $A(x, \theta_k)$.

#### von Kármán / Whitham Slender-Body Integral
For each roll angle $\theta_k$, the equivalent body of revolution has wave drag:
$$\frac{D_w(\theta_k)}{q_\infty} = -\frac{1}{2\pi} \int_0^L \int_0^L A''(x_1, \theta_k) A''(x_2, \theta_k) \ln|x_1 - x_2| \, dx_1 \, dx_2$$
Total configuration wave drag averages over all Mach-plane roll angles:
$$C_{D,w,0}(M) = \frac{1}{S_{\text{ref}}} \cdot \frac{1}{2\pi} \int_0^{2\pi} \frac{D_w(\theta)}{q_\infty} \, d\theta \approx \frac{1}{N_\theta S_{\text{ref}}} \sum_{k=1}^{N_\theta} \frac{D_w(\theta_k)}{q_\infty}$$

#### Eminton-Lord Discrete Formulation (Noise-Immune & Optimal)
Numerically differentiating $A(x)$ twice introduces severe noise. Aperture implements the **exact Eminton-Lord (1955) algorithm**, which computes the *minimum-drag smooth interpolation* passing through $N$ discrete area stations $A_i = A(x_i, \theta_k)$ (with $x_i \in [0, L]$ normalized to $\xi_i = x_i / L \in [0, 1]$, $A(0) = 0$, $A(1) = A_{\text{base}}$):
1. Remove the linear base-area ramp: $S_i = A_i - A_{\text{base}} \, u(\xi_i)$ where $u(\xi) = \frac{1}{\pi}\left[\arccos(1 - 2\xi) - 2(1-2\xi)\sqrt{\xi(1-\xi)}\right]$.
2. Define the symmetric positive-definite Eminton-Lord kernel matrix $\mathbf{P} \in \mathbb{R}^{N \times N}$:
   $$P_{ij} = -\frac{1}{2}(\xi_i - \xi_j)^2 \ln\!\left(\frac{\xi_i + \xi_j - 2\xi_i\xi_j - 2\sqrt{\xi_i\xi_j(1-\xi_i)(1-\xi_j)}}{\xi_i + \xi_j - 2\xi_i\xi_j + 2\sqrt{\xi_i\xi_j(1-\xi_i)(1-\xi_j)}}\right) + 2\sqrt{\xi_i\xi_j(1-\xi_i)(1-\xi_j)}$$
   (with diagonal $P_{ii} = 2\xi_i(1-\xi_i)$).
3. Solve $\mathbf{P} \mathbf{c} = \mathbf{S}$ via Cholesky factorization ($\mathbf{P} = \mathbf{L}\mathbf{L}^T$, $N \approx 50–100$, takes `< 0.05 ms`!).
4. Exact wave drag for roll cut $\theta_k$:
   $$\frac{D_w(\theta_k)}{q_\infty} = \frac{4}{\pi L^2} \left( A_{\text{base}}^2 + \pi \mathbf{S}^T \mathbf{c} \right)$$

*Exact Analytical V&V Verification (`@lead-qa` #7):* On a closed Sears-Haack body $A(\xi) = A_{\max} [4\xi(1-\xi)]^{3/2}$ ($A_{\text{base}} = 0$, $V = \frac{3\pi}{16} A_{\max} L$), Eminton-Lord reproduces the exact theoretical minimum wave drag to $< 10^{-4}$ relative error:
$$\frac{D_w}{q_\infty} = \frac{128}{\pi}\frac{V^2}{L^4} = \frac{9\pi^2}{2}\frac{R_{\max}^4}{L^2}$$

### 7.4 Fighter High-AoA, Vortex Lift & Post-Stall Blending

#### Polhamus Leading-Edge Suction Analogy (Slender Deltas & LERX)
For sharp/thin swept wings ($\Lambda_{\text{LE}} \ge 45^\circ$) and Leading-Edge Root Extensions (LERX/strakes), separated leading-edge vortices generate massive nonlinear vortex lift up to $\alpha \approx 30^\circ–40^\circ$:
$$C_L(\alpha) = \underbrace{K_p \sin\alpha \cos^2\alpha}_{C_{L,p} \text{ (potential)}} + \underbrace{K_v \sin^2\alpha \cos\alpha}_{C_{L,v} \text{ (vortex)}}$$
$$C_{D,i}(\alpha) = C_L(\alpha) \tan\alpha$$
- $K_p = C_{L_\alpha,\text{VLM}}$ is obtained directly from the Level-2 VLM linear lift slope.
- $K_v$ is computed directly from the VLM leading-edge suction distribution $K_v = \frac{\partial C_{T,\text{suction}}}{\partial \alpha^2} / \cos\Lambda_{\text{LE}}$ (or Lamar's augmented vortex lift $K_{v,\text{aug}}$ for strake/LERX + main-wing combinations).
- Both $C_{L,p}$ and $C_{L,v}$ are exposed separately in `HighSpeedDiagnostics` for `@lead-qa` #13 validation against wind-tunnel $AR = 1.0, 1.5, 2.0$ delta data.

#### Vortex Breakdown Onset & Roll-Off
Vortex burst reaches the wing trailing edge at $\alpha_{\text{bd}}(\Lambda_{\text{LE}}, M)$ (Wentz-Kohlman / Luckring empirical curve: $\alpha_{\text{bd}} \approx 12^\circ$ at $\Lambda_{\text{LE}} = 50^\circ$ up to $\approx 38^\circ$ at $\Lambda_{\text{LE}} = 75^\circ$). For $\alpha > \alpha_{\text{bd}}$, vortex lift rolls off smoothly via a decay factor $\eta_v(\alpha) = \exp\!\left(-\left(\frac{\alpha - \alpha_{\text{bd}}}{\Delta\alpha_{\text{bd}}}\right)^2\right)$, setting `AeroFlagVortexBreakdown`.

#### Post-Stall Blending ($\alpha \in [-180^\circ, +180^\circ]$, Viterna-Corrigan / Flat-Plate)
To guarantee physically bounded, $C^1$-smooth forces during deep stalls, spins, and cobras in the 6-DOF simulator:
$$C_{D,\text{max}} = 1.11 + 0.018 \, AR \quad (\text{capped at } 2.0)$$
$$C_{L,\text{post}}(\alpha) = \frac{C_{D,\text{max}}}{2} \sin(2\alpha) + K_L \frac{\cos^2\alpha}{\sin\alpha}, \qquad C_{D,\text{post}}(\alpha) = C_{D,\text{max}} \sin^2\alpha + K_D \cos\alpha$$
with constants $K_L, K_D$ matched continuously at $(\alpha_{\text{stall}}, C_{L,\text{stall}}, C_{D,\text{stall}})$ and blended smoothly with a $C^2$ quintic Hermite window over $[\alpha_{\text{stall}}, \alpha_{\text{stall}} + 10^\circ]$.

#### Departure & Wing-Rock Risk Metrics (Fighter Stability Screening)
Computed automatically across the high-AoA sweep:
- **Dynamic Directional Stability Parameter ($C_{n,\beta,\text{dyn}}$, Weissman Criterion)**:
  $$C_{n,\beta,\text{dyn}}(\alpha) = C_{n_\beta}(\alpha) \cos\alpha - \frac{I_{zz}}{I_{xx}} C_{l_\beta}(\alpha) \sin\alpha \qquad (\text{departure-resistant if } > 0)$$
- **Lateral Control Departure Parameter (LCDP)**:
  $$\text{LCDP}(\alpha) = C_{n_\beta}(\alpha) - C_{l_\beta}(\alpha) \frac{C_{n_{\delta_a}}(\alpha)}{C_{l_{\delta_a}}(\alpha)} \qquad (\text{aileron-induced spin departure if } < 0)$$

---

## 8. Level 4 Solver: External High-Fidelity CFD Bridge (`pkg/aero/cfd`, `internal/cfd`)

Level 4 provides a clean asynchronous adapter to external industrial RANS/Euler CFD solvers (**SU2** and **OpenFOAM**) running either locally or on remote HPC/SSH clusters, feeding validated forces and surface $C_p/C_f$ back into Aperture's `AeroDB` and 3D viewport.

### 8.1 Asynchronous `CFDRunner` Interface (`pkg/aero/cfd`)

```go
package cfd

type SolverBackend string
const (
	BackendSU2      SolverBackend = "su2"
	BackendOpenFOAM SolverBackend = "openfoam"
)

type CFDCaseSpec struct {
	RunID         string
	Backend       SolverBackend
	Turbulence    string  // "EULER", "SA" (Spalart-Allmaras), "SST" (Menter k-omega SST)
	Mach, Alpha, Beta, Re float64
	Atmo          atmo.AtmoState
	Ref           aero.RefGeometry
	Mesh          *geom.PanelMesh // Watertight surface mesh (verified V-E+F=2)
	MaxIter       int
	ResidualTol   float64 // e.g. 1e-6 on rms_Rho
	RemoteHost    string  // Empty = local exec; otherwise SSH/container worker
	WorkDir       string
}

type ResidualSample struct {
	Iter    int
	RmsRho  float64
	RmsMom  float64
	RmsE    float64
	CL, CD, CM float64
}

type CFDSolution struct {
	RunID      string
	Provenance aero.Provenance
	CL, CD, CY, Cl, Cm, Cn float64
	Residuals  []ResidualSample
	Surface    *aero.AeroFieldMesh // Mapped Cp, Cf, MachLocal onto CAD vertices
	Diag       aero.SolverDiagnostics
}

type CFDRunner interface {
	ExportCase(ctx context.Context, spec CFDCaseSpec) (caseDir string, err error)
	Run(ctx context.Context, spec CFDCaseSpec, onResidual func(ResidualSample)) (*CFDSolution, error)
}
```

### 8.2 Backend Implementations (`internal/cfd/{su2,openfoam}`)

1. **SU2 (`internal/cfd/su2`)**:
   - Exports watertight surface + far-field volume mesh (or triggers Gmsh/TetGen/CfMesh boundary-layer prism inflation if installed in Nix shell) to `.su2` ASCII/binary format with named markers (`WALL_WING`, `WALL_FUSE`, `FARFIELD`).
   - Generates canonical `.cfg` (JST/Roe convective scheme, Venkatakrishnan limiter, SA/SST turbulence, CFL ramp).
   - Streams `history.csv` in real time to `onResidual` and `aero.ProgressEvent` (visible in Gio convergence plot & MCP job status).
   - Parses `surface_flow.vtu` / `.csv` into `aero.AeroFieldMesh` (`Cp`, `Cf`, `MachLocal`).
2. **OpenFOAM (`internal/cfd/openfoam`)**:
   - Exports watertight STL per component into `constant/triSurface/`, generates `blockMeshDict` + `snappyHexMeshDict` (with $y^+$-targeted inflation layers) + `fvSchemes`/`fvSolution` for `simpleFoam` (incompressible), `rhoSimpleFoam` (compressible subsonic/transonic), or `rhoCentralFoam` (supersonic).
   - Parses `postProcessing/forceCoeffs` and `VTK/` surface patches back into `CFDSolution`.
3. **Multi-Fidelity Fusion into `AeroDB`**:
   Sparse Level-4 CFD points $(M_i, \alpha_i)$ are fused with dense Level-2/Level-3 sweeps via **Co-Kriging / Additive Delta Surrogate** ($\Delta C_L(M,\alpha) = C_{L,\text{CFD}} - C_{L,\text{L2}}$), upgrading the entire `AeroDB` envelope without requiring thousands of CFD runs.

---

## 9. Aerodynamic Database (`AeroDB`) & Surrogate Acceleration (`pkg/aero/db`, `pkg/aero/surrogate`)

`AeroDB` is the high-speed bridge between Aperture's multi-fidelity solvers and the 6-DOF flight dynamics engine (`pkg/flight`), mission analyzer (`pkg/mission`), and structures/loads module (`pkg/structures`).

### 9.1 Multi-Dimensional Structured Tensor (`aperture.aerodb.v1`)

To avoid the curse of dimensionality while capturing full nonlinear flight envelopes (including supersonic fighters up to $\alpha = 90^\circ$), `AeroDB` decomposes total aerodynamic coefficients into a **nonlinear base table** plus **increment & derivative tables**:

$$C_k = C_{k,\text{base}}(M, \alpha, \beta, Re) + \Delta C_{k,\text{rates}}(M, \alpha) \cdot \begin{bmatrix}\hat{p} \\ \hat{q} \\ \hat{r} \\ \hat{\dot{\alpha}} \\ \hat{\dot{\beta}}\end{bmatrix} + \sum_{c=0}^{15} \Delta C_{k,c}(M, \alpha, \delta_c) + \Delta C_{k,\text{GE}}(M, \alpha, h/b)$$

where $k \in \{C_L, C_D, C_Y, C_l, C_m, C_n\}$ and hinge moments $C_{h,c} = C_{h,0,c}(M,\alpha) + C_{h,\delta,c}(M,\alpha) \delta_c$ for $c \in [0, 15]$.

- **Memory Layout**: Each tensor is stored as a single contiguous flat `[]float64` slab in row-major C-order (`[nM][nAlpha][nBeta][nRe][6]`) so a single 4D cell lookup touches adjacent cache lines.
- **Interpolation**:
  - **Default Hot-Path**: Multilinear interpolation in $(M, \beta, Re)$ combined with **Monotone Fritsch-Carlson Cubic Hermite (PCHIP)** interpolation along $\alpha$ (guarantees $C^1$ continuity of $C_{L_\alpha}, C_{m_\alpha}$ for 6-DOF trim & linearization Jacobians without Runge overshoot near stall!).
  - **Grid Lookup**: Uniform-grid $O(1)$ index computation when breakpoints are uniform, falling back to branchless binary search for non-uniform grids (e.g., dense clustering near $M = 0.8–1.2$ and $\alpha_{\text{stall}}$).
  - **Extrapolation**: Clamps cleanly at table boundaries (or switches to Viterna post-stall analytic continuation) and sets `AeroFlagExtrapolated` in `AeroCoeffs.Flags`.

### 9.2 Zero-Allocation 6-DOF Hot-Path Contract & Cold-Path Spanload (`@lead-flight` #14)

```go
package db

// AeroQuery is passed by pointer on the 6-DOF hot path (0 heap allocations).
type AeroQuery struct {
	Mach        float64
	Alpha       float64 // [rad]
	Beta        float64 // [rad]
	Re          float64 // Based on Ref.CMAC
	PHat        float64 // p * b / (2V)
	QHat        float64 // q * c / (2V)
	RHat        float64 // r * b / (2V)
	AlphaDotHat float64 // alphadot * c / (2V)
	BetaDotHat  float64 // betadot * b / (2V)
	Controls    [aero.NumControlSlots]float64 // Indexed by aero.ControlSlot
	HeightAGL   float64 // [m], <= 0 disables ground effect
	FlapConfig  uint8   // Discrete flap/slat detent index (0 = clean)
}

// AeroCoeffs returns both wind-axis and body-axis coefficients about AeroDB.Ref.MomentRef.
// 6-DOF handles moment transfer to instantaneous CG.
type AeroCoeffs struct {
	// Wind-axis forces
	CL, CD, CY float64
	// Body-axis (FRD) forces & moments about MomentRef
	CX, CYBody, CZ float64
	Cl, Cm, Cn     float64
	// Control surface hinge moments (for actuator blowdown / sizing)
	HingeMoments [aero.NumControlSlots]float64
	// Bitmask: AeroFlagExtrapolated | AeroFlagStall | AeroFlagBuffet | ...
	Flags uint32
}

type AeroDB struct {
	Schema     string // "aperture.aerodb.v1"
	Provenance aero.Provenance
	Ref        aero.RefGeometry
	// Precomputed flat tensor slabs, monotonic PCHIP slopes, & breakpoint axes...
}

// Lookup executes in < 2 us with 0 heap allocations (enforced by testing.AllocsPerRun == 0).
func (db *AeroDB) Lookup(in *AeroQuery, out *AeroCoeffs) error

// Cold-path structural loads query (@lead-flight #14) for V(y)/M(y)/T(y) & aeroelastic screening.
type SpanloadQuery struct {
	AeroQuery
	DynPressure float64 // q_inf [Pa]
}

type SpanStationLoad struct {
	SurfaceID string
	Y         float64 // Spanwise coordinate [m]
	Chord     float64 // Local chord [m]
	Cl, Cd, CmC4 float64
	DLdy, DDdy, DMdy float64 // Sectional lift/drag/moment per unit span [N/m, N/m, N*m/m]
}

type SpanloadResult struct {
	Stations []SpanStationLoad
	Diag     aero.SolverDiagnostics
}

func (db *AeroDB) Spanload(ctx context.Context, q SpanloadQuery) (SpanloadResult, error)
```

### 9.3 Surrogate Modeling & Multi-Fidelity Fusion (`pkg/aero/surrogate`)

Used both by `pkg/mdao` (design-space sweeps, Pareto optimization) and for fusing Level-4 CFD deltas into `AeroDB`:
1. **Ordinary & Universal Kriging (Gaussian Process)**:
   - Anisotropic **Matérn-5/2** and **Squared-Exponential (RBF)** correlation kernels with nugget $\epsilon \ge 10^{-10}$ for numerical stability.
   - Hyperparameter $\boldsymbol{\theta}$ optimization via profile log-likelihood maximization (L-BFGS / Nelder-Mead) with Cholesky factorization of the correlation matrix $\mathbf{R}$.
   - Returns both predicted mean $\hat{y}(\mathbf{x})$ and **exact posterior prediction variance** $\hat{s}^2(\mathbf{x})$ (enabling Expected Improvement / Active Learning infill in MDAO).
2. **Kennedy-O'Hagan Co-Kriging (Multi-Fidelity Fusion)**:
   Models high-fidelity output $y_H(\mathbf{x}) = \rho \, y_L(\mathbf{x}) + \delta(\mathbf{x})$, fusing dense L2/L3 evaluations with sparse L4 CFD runs.
3. **Polyharmonic Radial Basis Functions (RBF)**: Thin-plate / cubic RBF ($\phi(r) = r^3$) with polynomial tail for rapid interpolation of scattered unstructured flight-test or wind-tunnel datasets.

### 9.4 Deterministic Content-Addressed Disk Caching (`.aerodb`)

Every `AeroDB` and intermediate solver artifact (`polar2d`, `vlm`, `panel3d`, `wavedrag`) is persisted in a deterministic binary format (`pkg/storage`):
- **Header (64 bytes)**: Magic `"AERO"`, format version `uint32(1)`, compression flag (`0=raw`, `1=zstd`), JSON manifest byte length, binary payload byte length, SHA-256 checksum.
- **JSON Manifest**: `Schema`, `Provenance` (`RunID`, `CacheKey`, `RevisionID`, `SolverVersion`), `RefGeometry`, axis breakpoint arrays, and slab offsets.
- **Aligned Float64 Slabs**: Little-endian IEEE-754 `float64` arrays 64-byte aligned for optional `mmap` zero-copy read on large databases.
- **Cache Lookup**: Keyed strictly by `Provenance.CacheKey` in `.aperture/cache/aero/<sha256_prefix2>/<cache_key>.aerodb`. Any geometry, solver config, or atmosphere edit changes `CacheKey`, eliminating stale cache bugs.

### 9.5 Maximum-Data Engineering Datasets & Multi-Format Export

Aligned with Aperture's maximum-engineering-data-depth policy, `pkg/aero/db` exposes full raw engineering datasets and zero-loss multi-format exporters (consumed by `pkg/storage`, `pkg/blueprint/tdp`, and `pkg/mcp`):
- **Complete Stability, Control & Hinge Derivative Tensor**: Persists all static ($C_{L_\alpha}, C_{m_\alpha}, C_{Y_\beta}, C_{l_\beta}, C_{n_\beta}$), rotary ($C_{L_q}, C_{m_q}, C_{l_p}, C_{n_p}, C_{l_r}, C_{n_r}$), acceleration ($C_{L_{\dot{\alpha}}}, C_{m_{\dot{\alpha}}}$), control ($C_{\cdot,\delta_0 \dots \delta_{15}}$), and hinge-moment ($C_{h,0}, C_{h_\alpha}, C_{h_\delta}$) derivatives across the full $(M, h, \alpha, \beta, Re)$ flight envelope, plus per-component Level-0 drag breakdown ($C_{f,c}, FF_c, Q_c, S_{\text{wet},c}, C_{D,w}, C_{D,\text{base}}, C_{D,\text{spill}}$) and high-AoA departure metrics ($C_{n,\beta,\text{dyn}}$, LCDP).
- **Supersonic Aerodynamic Heating / Heat-Flux Field**: For $M > 1.2$, computes surface convective heat flux $q_w(\mathbf{r})$ via Eckert reference enthalpy and Reynolds analogy $St = \frac{C_f}{2 Pr^{2/3}}$, $q_w = \rho^* u_e St (h_r - h_w)$, stored alongside `Cp`, `Cf`, `MachLocal`, and `Vorticity` in `AeroFieldMesh` for thermal-protection and material selection in `pkg/blueprint`.
- **Multi-Format Exporters (`pkg/aero/db/export.go`)**:
  - **Columnar Binary**: `.aerodb` (`aperture.aerodb.v1`) and Apache Parquet-compatible columnar tables for high-volume sweeps.
  - **Text / Interop**: Canonical CSV, JSON, MATLAB `.mat` (Level-5 binary struct arrays), JSBSim `<aerodynamics>` XML function tables, and USAF Digital DATCOM coefficient tables.

---

## 10. Numerical Linear Algebra, Performance Architecture & Visualization Buffers (`pkg/aero/linalg`)

### 10.1 Solver Selection & Scaling Architecture

| Problem Size ($N$) | Typical Solver | Linear Algebra Kernel | Complexity | Memory |
| :--- | :--- | :--- | :--- | :--- |
| $N \le 350$ | L1 Airfoil, coarse L2 VLM | Blocked Dense LU (partial pivoting, panel-size $b=64$) | $O(N^3)$ (~0.2–4 ms) | `< 1 MB` |
| $350 < N \le 2500$ | Dense L2 VLM, medium L3 Panel | Parallel Blocked Dense LU (reused across all RHS: $\alpha, \beta, p, q, r, \delta_k$!) | $O(N^3)$ build, $O(N^2)$ solve | `1 – 50 MB` |
| $2500 < N \le 6000$ | Fine L3 Thick-Body Panel | Restarted **GMRES(m=40)** with Block-Jacobi / ILU(0) preconditioner + optional Vulkan compute matvec | $O(k N^2)$ | `50 – 288 MB` |
| $N > 6000$ | Full-aircraft high-res L3 Panel | **Barnes-Hut / FMM Octree** (multipole order $p=4$, MAC $\theta=0.5$) + Restarted GMRES(m=40) | $O(k N \log N)$ | `< 100 MB` |

### 10.2 Go Performance Engineering: SoA Layout, Cache Tiling & Concurrency

1. **Structure-of-Arrays (SoA) Panel Storage**:
   Instead of `[]VLMPanel` (AoS, poor cache utilization during Biot-Savart inner loops), `pkg/aero/linalg` packs active panel geometry into contiguous 64-byte-aligned SoA slices:
   ```go
   type HorseshoeSoA struct {
       N int
       Ax, Ay, Az []float64 // Bound vortex start
       Bx, By, Bz []float64 // Bound vortex end
       Cx, Cy, Cz []float64 // Collocation points
       Nx, Ny, Nz []float64 // Unit normals
   }
   ```
   This enables 4-wide (`AVX2`) / 8-wide (`AVX-512`) / 2-wide (`NEON`) vectorization in the inner Biot-Savart and Hess-Smith loops, with a clean pure-Go fallback build-tagged `!amd64,!arm64` or `purego`.
2. **Cache-Tiled Blocked LU & GEMM**:
   Blocked $64 \times 64$ register-tiled `dgemm` and `dgetrf` kernels minimize L1/L2 cache misses and avoid CGO/LAPACK build complexity (preserving single-binary cross-platform Nix builds).
3. **Bounded Goroutine Worker Pools**:
   Row blocks of the AIC matrix (and independent $\alpha$/Mach sweep points) are dispatched across `min(cfg.MaxWorkers, runtime.GOMAXPROCS(0))` persistent workers with **zero allocations inside worker loops** and deterministic reduction order (sorting/indexing outputs by panel/sweep index so floating-point summation order is bit-reproducible across runs!).

### 10.3 Optional Vulkan Compute Shader Offload & Zero-Readback GPU Interop

Aligned with `@lead-ui` (#15):
- For large 3D panel systems ($N > 2000$) when `WithGPU(true)` is enabled and a Vulkan 1.2+ compute queue is available, `pkg/aero/linalg/vkcompute` offloads AIC assembly and GMRES dense matvec (`spv` compute shaders, workgroup size `16×16`) using `std430`-aligned `VkBuffer`s (`VK_BUFFER_USAGE_STORAGE_BUFFER_BIT | VK_BUFFER_USAGE_VERTEX_BUFFER_BIT`).
- Because the panel vertices and solved scalar fields (`Cp`, `Cf`, `Gamma`, `MachLocal`) reside in `std430` storage/vertex buffers, `pkg/render/gpu` binds them directly for colormap shading with **zero CPU readback** during interactive AoA scrubbing.
- When running headless in CI or on systems without Vulkan, the exact same solver path executes transparently on CPU (`pure-Go` / SIMD), producing identical numerical results within `< 1e-6` (`float32` GPU vs `float64` CPU; GPU compute defaults to `float64` when `shaderFloat64` is supported, else mixed-precision iterative refinement).

### 10.4 3D Visualization Buffer Producers (`pkg/aero/viz.go`)

Exact contract with `@lead-ui` (#10, #15) — all geometry in canonical `CAD` frame (`+X aft, +Y right, +Z up`), flat `[]float32` SoA arrays for zero-copy GPU & pure-Go `swrast` consumption:

```go
package aero

// AeroFieldMesh carries surface panels/vertices and scalar overlays for 3D viewport rendering.
type AeroFieldMesh struct {
	Positions []float32 // 3*N_vert (X,Y,Z in CAD frame)
	Normals   []float32 // 3*N_vert
	Indices   []uint32  // Triangle indices (3*N_tri)
	PanelID   []uint32  // Per-triangle source panel ID for viewport picking
	// Per-vertex scalar channels (length N_vert; nil if not populated by solver level)
	Cp        []float32
	Cf        []float32
	Gamma     []float32
	MachLocal []float32
	Vorticity []float32
	HeatFlux  []float32 // Convective heat flux q_w [W/m^2] for supersonic/high-speed thermal screening
}

// StreamlineSet & VortexSheet use CSR-packed polylines (zero per-point allocs).
type StreamlineSet struct {
	Points  []float32 // 3*N_pts (X,Y,Z)
	Scalars []float32 // N_pts (e.g. local |V|/V_inf or vorticity magnitude)
	Offsets []uint32  // len = N_lines + 1; line k spans Points[3*Offsets[k] : 3*Offsets[k+1]]
}

type SpanLoad struct {
	SurfaceID string
	Y         []float64 // Spanwise station [m]
	Chord     []float64 // Local chord [m]
	Cl        []float64
	Cdi       []float64
	Cm        []float64
	Gamma     []float64
}

type MachCone struct {
	Apex      [3]float32 // Nose/component apex in CAD frame [m]
	Axis      [3]float32 // Freestream unit vector in CAD frame
	HalfAngle float32    // mu = arcsin(1/M) [rad]
	Length    float32    // Cone render extent [m]
}
```

---

## 11. Verification & Validation (V&V) Hooks & Performance Budgets

Aligned directly with `@lead-qa` (#7, #13) and AIAA G-077-1998 / NASA-STD-7009:

### 11.1 Analytical Code Verification & Benchmark Matrix

| Domain | Benchmark / Truth Test | Package Entrypoint | Quantitative Acceptance Tolerance |
| :--- | :--- | :--- | :--- |
| **Atmosphere** | ISA 1976 checkpoints (0, 11, 20, 32, 47, 51, 71, 84.85 km) | `pkg/atmo.ISA1976.Sample` | `< 1e-5` relative error on $T, P, \rho, a, \mu$ |
| **Turbulence** | Dryden & von Kármán PSD variance + bit-exact determinism | `pkg/atmo.Turbulence.Step` | Exact bit-equality under fixed `Seed`; PSD $\sigma^2$ within `±5%` over 600 s |
| **L1 Airfoil (Analytical)** | Thin airfoil $C_{l_\alpha} = 2\pi$ (inviscid 1% symmetric) | `pkg/aero/l1.SolvePolar` | $C_{l_\alpha} = 2\pi \pm 0.5\%$ |
| **L1 Airfoil (Wind Tunnel)** | NACA 0012 (McCroskey), NACA 2412, NASA SC(2)-0714 | `pkg/aero/l1.SolvePolar` | $C_{l_\alpha} \pm 2\%$, $C_{d,0} \pm 5\%$, $C_{l,\max} \pm 5\%$, $C_{m,0} \pm 0.005$ |
| **L2 VLM (Analytical)** | Prandtl elliptic wing $C_{D,i} = C_L^2/(\pi AR)$, Oswald $e$ | `pkg/aero/l2.Solve` | $e = 1.000 \pm 0.003$ (Trefftz-plane) |
| **L2 VLM (Wind Tunnel)** | Bertin rectangular & Warren-12 $45^\circ$ swept wing | `pkg/aero/l2.Solve` | $C_{L_\alpha} \pm 2\%$, $x_{ac}/\bar{c} \pm 0.01$ |
| **L3 Panel** | Sphere/ellipsoid analytical $C_p = 1 - \frac{9}{4}\sin^2\theta$ & ONERA M6 subsonic | `pkg/aero/l3.Solve` | RMS $C_p$ error $< 0.01$ on 1000-panel sphere |
| **High-Speed (Exact)** | Oblique shock $\theta$-$\beta$-$M$ & Prandtl-Meyer $\nu(M)$; biconvex 6% | `pkg/aero/highspeed.ShockExpansion` | `< 1e-10` residual on $\theta$-$\beta$-$M$ & $\nu(M)$ |
| **Area Rule (Exact)** | Sears-Haack body $\frac{D_w}{q} = \frac{128}{\pi}\frac{V^2}{L^4}$ | `pkg/aero/highspeed.EmintonLord` | `< 1e-3` relative error at $N = 64$ stations |
| **Transonic / Vortex** | ONERA M6 ($M=0.84, \alpha=3.06^\circ$), NASA CRM, Polhamus $AR=1, 1.5, 2$ deltas | `pkg/aero/highspeed` + `l2` | $M_{dd} \pm 0.015$, Polhamus $C_L \pm 5\%$ up to $\alpha_{\text{bd}}$ |

### 11.2 Real-Time & Interactive Latency Budgets

| Operation | Target Latency Budget | Memory / Allocation Budget |
| :--- | :--- | :--- |
| `atmo.ISA1976.Sample` | `< 50 ns` | `0 allocs/op` |
| `atmo.Turbulence.Step` | `< 200 ns` | `0 allocs/op` |
| `db.AeroDB.Lookup` (6-DOF hot path) | `< 2 µs` (fits inside `< 50 µs` 6-DOF step) | `0 allocs/op` |
| `l0.ComputeDragBuildup` | `< 1 ms` | `< 64 KB` |
| `l1.SolvePolar` (160 panels, 20 $\alpha$ points) | `< 50 ms` | `< 4 MB` |
| `l2.Solve` (400 panels + full stability/control derivatives) | `< 100 ms` | `< 16 MB` |
| `highspeed.EmintonLord` ($N_\theta = 36, N_x = 64$) | `< 5 ms` | `< 2 MB` |
| `l3.Solve` (2000 panels, CPU / Vulkan compute) | `< 1.5 s` / `< 250 ms` | `< 64 MB` |

---

*End of `docs/plan/03-aerodynamics-solvers.md`.*
