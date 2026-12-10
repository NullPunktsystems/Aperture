# Aperture Master Plan 08: Verification & Validation (V&V), Aerospace Benchmarks & Automated QA Specification

**Module:** `github.com/cinderflaer/aperture` (Go 1.26+, Native UI `gioui.org` v0.10+)  
**Owner Package:** `pkg/vv/...`, `testdata/vv/...`, CI quality gates (`nix flake check`, `aperture-cli vv`)  
**Standards Alignment:** AIAA G-077-1998 (*Guide for the Verification and Validation of Computational Fluid Dynamics Simulations*), NASA-STD-7009B (*Standard for Models and Simulations*), MIL-STD-1797A (*Flying Qualities of Piloted Aircraft*), FAR Part 23 & Part 25, ASME V&V 20-2009.

---

## 0. Executive Overview & V&V Governance

Aperture is an **industrial-grade aerospace engineering IDE and flight simulator**, not an entertainment game. Every aerodynamic coefficient, thermodynamic station state, structural margin of safety, and 6-DOF trajectory computed by Aperture must be mathematically verified, quantitatively validated against primary wind-tunnel and flight-test data, and guarded against numerical regression on every commit.

### 0.1 AIAA G-077-1998 & NASA-STD-7009B Methodology

Aperture enforces a strict four-pillar V&V separation:

1. **Code Verification (Mathematical Correctness — "Solving the equations right")**
   - Proves that the Go implementation of every PDE, ODE, integral boundary layer, matrix solver, coordinate transform, and thermodynamic equation matches exact analytical solutions, Method of Manufactured Solutions (MMS), and conservation laws to machine or discretization precision.
   - Zero empirical fudging is permitted to pass a Code Verification test.
2. **Solution Verification (Numerical Error Estimation — "Estimating discretization error")**
   - Quantifies spatial (panel/mesh count) and temporal ($\Delta t$) discretization error using systematic grid refinement, observed order of accuracy $\hat{p}$, Richardson extrapolation, and Roache's Grid Convergence Index (GCI).
   - Quantifies iterative convergence via residual norms (`SolverDiagnostics.FinalResidual`) and matrix conditioning (`SolverDiagnostics.CondEst`).
3. **Solution Validation (Physical Fidelity — "Solving the right equations")**
   - Compares Aperture outputs against curated, published wind-tunnel, engine-test, and flight-test datasets across the full subsonic, transonic, and supersonic envelope with explicit quantitative acceptance bands (`PASS` / `WARN` / `FAIL`) tailored to each fidelity level (L0–L4).
4. **Reproducibility, Provenance & Regression Governance**
   - Every solver run produces a content-addressed `ProvenanceHash`:
     ```text
     ProvenanceHash = SHA-256(canonical_json(RevisionID, SolverID, SolverVersion, SolverConfig, AtmoConfig, Seed))
     ```
   - All stochastic components (Dryden/von Karman turbulence, Monte Carlo dispersion, Differential Evolution / NSGA-II MDAO, Sobol/LHS sampling) require an explicit `Seed uint64` for **zero-flake determinism**.
   - Every committed binary artifact, golden numerical snapshot, and reference aircraft ships with a schema version (`aperture.vv.report.v1`) and automated CI enforcement.

### 0.2 NASA-STD-7009B Credibility Assessment Scale (CAS) Targets

| Aperture Subsystem | Fidelity Level | Target CAS Level | Verification Basis | Validation Basis |
| :--- | :--- | :---: | :--- | :--- |
| Atmosphere (`pkg/atmo`) | Exact ISA 1976 + MIL-HDBK-310 | **Level 4** | Exact table checkpoints ($<10^{-5}$), hydrostatic ODE | US Standard Atmosphere 1976, MIL-F-8785C PSD |
| Geometry & Mesh (`pkg/geom`) | NURBS/CST, VLM/3D/Area-Rule | **Level 4** | Analytical primitives, Euler $\chi=2$, exact Sears-Haack $A(x)$ | OpenVSP / CAD reference cross-checks |
| Level 0 Aero (`pkg/aero/l0`) | DATCOM / Raymer Component Buildup | **Level 2** | Flat-plate $C_f$ & Eckert $T^*$ exact checks | NASA CRM / C172 / F-16 $C_{D0}$ buildup |
| Level 1 Aero (`pkg/aero/l1`) | 2D Viscous Airfoil + Shock-Expansion | **Level 3** | Thin-airfoil $2\pi$, oblique shock, Prandtl-Meyer, GCI | NACA 0012/2412, NASA SC(2)-0714, 6% biconvex |
| Level 2 Aero (`pkg/aero/l2`) | 3D VLM + Trefftz + Viscous Strip | **Level 3** | Elliptic wing $e=1.000$, Prandtl-Glauert, GCI | Bertin rect, Warren-12, NACA RM A50K27, wing-tail |
| Level 3 / High-Speed (`pkg/aero/l3`, `highspeed`) | 3D Panel, Area Rule, Polhamus | **Level 3** | Exact Sears-Haack $D_w/q$, Ackeret, GCI | ONERA M6, CRM, RM-10, AR=1.0/1.5/2.0 deltas |
| Level 4 CFD Bridge (`internal/cfd`) | External SU2 / OpenFOAM RANS | **Level 3–4** | Mesh watertightness, residual convergence $<10^{-6}$ | ONERA M6 $\lambda$-shock $C_p$, NASA CRM DPW-5/6 |
| Propulsion (`pkg/prop`) | 1D Brayton Cycle + BEMT + Inlet | **Level 3** | Energy balance, isentropic relations, MIL-E-5008B | J85 / F100 / CFM56 (Mattingly & EngineSim), NACA TR-640 |
| Structures & Aeroelastic (`pkg/mass`, `pkg/structures`) | V-n, Beam Sizing, p-k Flutter | **Level 3** | Cantilever beam exact $V,M,T$, Theodorsen 2-DOF flutter | FAR 23/25, MIL-A-8861, HALE Ref-4 screening |
| 6-DOF, Trim, Linear & FCS (`pkg/flight`, `pkg/fcs`, `pkg/mission`) | Full Nonlinear WGS-84 + FBW | **Level 4** | Energy/H conservation, quat norm, Coriolis, Lanchester | Ref-1 C172/Navion, Ref-2 B747-100, Ref-3 F-16 TP-1538 |
| Production Blueprints & TDP (`pkg/blueprint`) | STEP AP242+PMI, DXF R2018, PDF/A-1b, DFM | **Level 4** | ISO 10303-21 entity check, DXF contour closure, 7/7 DFM faults | Ref-1..4 full TDP bundle & CMM inspection round-trip |

### 0.3 Canonical `pkg/vv` Package Architecture & Cross-Lead V&V Hooks

```text
github.com/cinderflaer/aperture/
├── pkg/vv/
│   ├── vv.go                    # Core Suite, Case, Tolerance, Verdict, CredibilityReport types
│   ├── tolerance.go             # Float64 relative/absolute/ULP/RMSE/Linf/SSIM comparators
│   ├── gci.go                   # Roache 3-grid Richardson extrapolation & GCI calculator
│   ├── verify/                  # Part I: Code Verification suites
│   │   ├── atmo_test.go         # ISA 1976 checkpoints, hydrostatic ODE, Dryden/vK PSD
│   │   ├── geom_test.go         # Primitives, Euler chi=2, Sears-Haack A(x), coord roundtrips
│   │   ├── aero_truth_test.go   # Thin airfoil 2*pi, elliptic e=1, oblique shock, PM, Sears-Haack Dw/q
│   │   ├── flight_truth_test.go # Conservation laws, quat drift, WGS-84/Coriolis, Lanchester phugoid
│   │   └── gci_test.go          # Spatial & temporal convergence order verification
│   ├── validate/                # Part II: Wind-Tunnel & Flight-Test Validation suites
│   │   ├── airfoils_test.go     # NACA 0012, NACA 2412, NASA SC(2)-0714, 6% biconvex
│   │   ├── wings_subsonic_test.go # Bertin rect, Warren-12, NACA RM A50K27, wing-tail downwash
│   │   ├── wings_highspeed_test.go # ONERA M6, NASA CRM, Sears-Haack/RM-10, Polhamus deltas
│   │   ├── propulsion_test.go   # J85 turbojet, F100-class AB turbofan, CFM56-class, BEMT prop
│   │   └── aircraft_6dof_test.go # Ref-1 C172/Navion, Ref-2 B747/CRM, Ref-3 F-16, Ref-4 HALE UAV
│   ├── blueprint/               # Blueprint, STEP AP242, DXF R2018, PDF/A & DFM gate tests
│   │   └── tdp_gate_test.go
│   ├── visual/                  # Headless 3D swrast & 2D plot PNG perceptual regression harness
│   │   ├── golden_test.go
│   │   └── ssim.go              # Deterministic SHA-256 + SSIM + CIEDE2000 + diff-PNG generator
│   ├── mcpsuite/                # MCP protocol compliance, schema audit & closed-loop AI E2E suite
│   │   ├── protocol_test.go     # stdio io.Pipe + loopback Streamable HTTP JSON-RPC 2.0 tests
│   │   ├── schema_audit_test.go # ToolSchemaRegistry Draft 2020-12 & SI-unit enforcement
│   │   ├── concurrency_test.go  # Parallel calls, ctx cancel <50ms, budget enforcement, IDE IPC
│   │   └── ai_e2e_test.go       # Deterministic scripted-agent MDAO closed-loop smoke test
│   ├── fuzz/                    # Property-based & Go native testing.F fuzz targets
│   │   └── fuzz_test.go         # CAD, airfoil, VLM, propulsion, 6-DOF NaN/Inf/panic fuzzing
│   ├── perf/                    # Latency & allocation budget benchmarks (testing.B + FrameMetrics)
│   │   └── budgets_test.go
│   └── report/                  # Machine-readable JSON & Markdown V&V Certification Dossier
│       └── dossier.go
├── pkg/refdata/                 # Built-in validated reference aircraft & wind-tunnel data (//go:embed)
│   ├── registry.go              # ReferenceAircraft metadata + Load(id) (*model.AircraftModel, *AeroDB)
│   ├── ref1_c172_navion.go      # Ref-1: General Aviation (Roskam/Nelson)
│   ├── ref2_b747_crm.go         # Ref-2: Transonic Airliner (NASA CR-2144 / CRM)
│   ├── ref3_f16_tp1538.go       # Ref-3: Supersonic Fighter (NASA TP-1538 Nguyen et al.)
│   └── ref4_hale_uav.go         # Ref-4: High-AR Tactical / HALE UAV
└── testdata/vv/
    ├── reference_data/          # Curated CSV/JSON wind-tunnel & flight-test truth tables (with DOIs)
    ├── golden_numeric/          # Canonical JSON numerical regression baselines
    └── golden_png/              # Pinned headless swrast & plot PNG baselines (1280x720)
```

### 0.4 Standardized Cross-Lead V&V Hook Contracts

Every subsystem exposes explicit, zero-hack V&V hooks agreed across all leads:

```go
package vv

// SolverDiagnostics is embedded in every aero, propulsion, structures, and trim result.
type SolverDiagnostics struct {
    Converged      bool     `json:"converged"`
    Iterations     int      `json:"iterations"`
    FinalResidual  float64  `json:"final_residual"`
    CondEst        float64  `json:"cond_est"`         // Estimated condition number of linear system
    ElapsedNs      int64    `json:"elapsed_ns"`
    ProvenanceHash [32]byte `json:"provenance_hash"`
    Warnings       []string `json:"warnings,omitempty"`
}

// ToleranceSpec defines the AIAA/ASME quantitative acceptance criterion:
// PASS if |actual - expected| <= AbsTol + RelTol * |expected|.
type ToleranceSpec struct {
    Name         string  `json:"name"`
    Unit         string  `json:"unit"`
    AbsTol       float64 `json:"abs_tol"`
    RelTol       float64 `json:"rel_tol"`
    WarnFactor   float64 `json:"warn_factor"` // e.g., 0.75 => WARN if error exceeds 75% of tolerance
    ReferenceDOI string  `json:"reference_doi"`
}

// SimIsolationFlags (defined in pkg/flight) enables pure analytical isolation in 6-DOF truth tests.
type SimIsolationFlags struct {
    DisableAero          bool
    DisablePropulsion    bool
    DisableGravity       bool
    DisableEarthRotation bool
    FlatEarth            bool
    FixedMass            bool
}
```

Additional locked hooks:
- **`pkg/geom`:** `PanelMesh.EulerCharacteristic() int`, `PanelMesh.IsWatertight() bool`, `GeometryKernel.AreaDistribution(mach, rollAngles, xStations)`, `WetArea()`, `Volume()`, `MAC()`, `ReferenceArea()`.
- **`pkg/aero`:** L1 `Cp(x), Cf(x), XtrUpper/Lower, XsepUpper/Lower, Cdp/Cdf`; L2 Trefftz vs near-field `CDi`, Oswald `e`, spanload `cl(y)`/`Gamma(y)`; High-speed `Mdd`, `CD_wave`, Polhamus `CL_p`/`CL_v`; Turbulence explicit `Seed uint64`.
- **`pkg/prop`:** Station-by-station `StationState{StationID, Name, Tt, Pt, Mach, MassFlow, Gamma, Cp, Area}` for Stations `0..9`.
- **`pkg/flight`, `pkg/fcs`, `pkg/mission`:** Canonical 12-state ordering `x = [u, v, w, p, q, r, phi, theta, psi, pN, pE, pD]` and input `u = [de, da, dr, df, throttle, tvPitch, tvYaw, ...]` in `(A, B, C, D)`, plus `TrimDiagnostics`.
- **`pkg/render`, `pkg/plot` & `internal/ui`:** Pure-Go `pkg/render/swrast` (`BackendSoftware`), `pkg/plot.Export(ctx, PlotSpec)` (PNG/SVG), and `internal/ui/app.FrameMetrics` + `gio/app/headless`.
- **`pkg/blueprint`:** STEP AP242 entity/PMI validator, DXF R2018 contour closure & nesting verifier, PDF/A-1b check, DFM release gate fault matrix, and MIL-DTL-31000B SHA-256 TDP manifest verification.
- **`pkg/mcp` & `pkg/mdao`:** `mcp.NewStdioTransport(r, w)`, `mcp.NewHTTPHandler(srv, opts)`, `mcp.ToolSchemaRegistry()`, `seed` override, `ctx` cancellation hooks, and `pkg/mdao/fixtures` deterministic smoke test.

---

## 1. Part I: Code Verification (Analytical & Exact Mathematical Truth Tests)

All Code Verification tests live in `pkg/vv/verify/...` and execute on **every pull request**. Any failure blocks merge unconditionally.

### 1.1 Atmosphere & Turbulence (`pkg/atmo`)

#### 1.1.1 US Standard Atmosphere 1976 (ISA 1976) Exact Checkpoints

Constants locked to ISO 2533 / US Standard Atmosphere 1976:
- $g_0 = 9.80665\text{ m/s}^2$, $r_0 = 6{,}356{,}766\text{ m}$, $R = 287.05287\text{ J/(kg}\cdot\text{K)}$, $\gamma = 1.4$
- Geopotential altitude $H = \frac{r_0 h}{r_0 + h}$; Sutherland dynamic viscosity $\mu(T) = \frac{\beta_s T^{3/2}}{T + S_s}$ with $\beta_s = 1.458 \times 10^{-6}\text{ kg/(m}\cdot\text{s}\cdot\text{K}^{1/2})$ and $S_s = 110.4\text{ K}$.

| Layer Base | Geopotential $H$ (m) | Geometric $h$ (m) | Lapse $L_M$ (K/km) | $T_{\text{ref}}$ (K) | $P_{\text{ref}}$ (Pa) | $\rho_{\text{ref}}$ ($\text{kg/m}^3$) | $a_{\text{ref}}$ (m/s) | $\mu_{\text{ref}}$ ($\text{Pa}\cdot\text{s}$) | Max Rel Error |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | :---: |
| Troposphere | `0` | `0.0` | `-6.5` | `288.150` | `101325.0` | `1.225000` | `340.294` | `1.78938e-5` | `< 1e-5` |
| Tropopause | `11000` | `11019.1` | `0.0` | `216.650` | `22632.06` | `3.63918e-1` | `295.069` | `1.42162e-5` | `< 1e-5` |
| Stratosphere 1 | `20000` | `20063.1` | `+1.0` | `216.650` | `5474.889` | `8.80349e-2` | `295.069` | `1.42162e-5` | `< 1e-5` |
| Stratosphere 2 | `32000` | `32161.9` | `+2.8` | `228.650` | `868.0187` | `1.32250e-2` | `303.131` | `1.48678e-5` | `< 1e-5` |
| Stratopause | `47000` | `47350.1` | `0.0` | `270.650` | `110.9063` | `1.42753e-3` | `329.799` | `1.70369e-5` | `< 1e-5` |
| Mesosphere 1 | `51000` | `51412.5` | `-2.8` | `270.650` | `66.93887` | `8.61606e-4` | `329.799` | `1.70369e-5` | `< 1e-5` |
| Mesosphere 2 | `71000` | `71802.0` | `-2.0` | `214.650` | `3.956420` | `6.42110e-5` | `293.704` | `1.41060e-5` | `< 1e-5` |
| Mesopause | `84852` | `86000.0` | `—` | `186.946` | `0.373384` | `6.95788e-6` | `274.095` | `1.25335e-5` | `< 1e-5` |

**Additional Atmosphere Invariants:**
- **Tighter core precision:** $T$ and $a = \sqrt{\gamma R T}$ must match to $< 10^{-7}$ relative error; $P, \rho, \mu$ to $< 10^{-5}$ relative error across all 8 checkpoints and mid-layer test altitudes (`5000 m`, `15000 m`, `25000 m`, `40000 m`, `60000 m`, `80000 m`).
- **Layer-boundary $C^0$ continuity:** $|\Phi(H_i + \epsilon) - \Phi(H_i - \epsilon)| / \Phi(H_i) < 10^{-6}$ for $\epsilon = 10^{-3}\text{ m}$ at every layer boundary.
- **Hydrostatic ODE consistency:** Central-difference $\frac{P(H+\Delta H) - P(H-\Delta H)}{2\Delta H}$ matches $-\rho(H) g_0$ to $< 10^{-6}$ relative error.
- **Dryden & von Karman Turbulence Spectral Verification:** With fixed `Seed = 0xA3505717`, run $N = 2^{17}$ steps ($\Delta t = 0.01\text{ s}$, $V = 100\text{ m/s}$, $h = 1000\text{ m}$, moderate turbulence $\sigma_w = 3.0\text{ m/s}$). Verify:
  1. Bitwise identical output across two runs with the same seed.
  2. Sample variance $\hat{\sigma}_u^2, \hat{\sigma}_v^2, \hat{\sigma}_w^2$ within $\pm 4\%$ of theoretical MIL-F-8785C values.
  3. Welch PSD matches theoretical $\Phi_u(\omega), \Phi_w(\omega)$ across $\omega \in [0.1, 20]\text{ rad/s}$ within $\pm 1.5\text{ dB}$ RMS.

---

### 1.2 Geometry, Topology & Meshing Verification (`pkg/geom`, `pkg/coord`)

#### 1.2.1 Analytical Primitive & Wing Planform Invariants

| Test Case | Exact Analytical Formula | Acceptance Tolerance |
| :--- | :--- | :---: |
| Trapezoidal Wing Area $S$ | $S = \frac{b}{2} c_r (1 + \lambda)$ | `< 1e-12` (parametric), `< 1e-4` (meshed) |
| Trapezoidal Wing MAC $\bar{c}$ | $\bar{c} = \frac{2}{3} c_r \frac{1 + \lambda + \lambda^2}{1 + \lambda}$ | `< 1e-12` |
| Spanwise MAC Location $y_{\text{MAC}}$ | $y_{\text{MAC}} = \frac{b}{6} \frac{1 + 2\lambda}{1 + \lambda}$ | `< 1e-12` |
| Cranked (2-panel) Wing $S, \bar{c}$ | Area-weighted composite $\bar{c} = \frac{S_1 \bar{c}_1 + S_2 \bar{c}_2}{S_1 + S_2}$ | `< 1e-11` |
| Sphere ($R = 1\text{ m}$) | $S_{\text{wet}} = 4\pi R^2$, $V = \frac{4}{3}\pi R^3$, $I = \frac{2}{5} m R^2 \mathbf{I}_3$ | `< 5e-4` (32×64 mesh), $O(h^2)$ |
| Solid Cylinder ($R, L$) | $S_{\text{wet}} = 2\pi R(R+L)$, $V = \pi R^2 L$, $I_{xx} = \frac{1}{2}mR^2$, $I_{yy}=I_{zz}=\frac{1}{12}m(3R^2+L^2)$ | `< 5e-4`, $O(h^2)$ |
| Solid Rectangular Box ($a, b, c$) | $V = abc$, $I_{xx} = \frac{1}{12}m(b^2+c^2)$, exact off-diagonal $I_{xy}=0$ | `< 1e-12` (exact polyhedron) |
| Ellipsoid ($a, b, c$) | $V = \frac{4}{3}\pi abc$, $I_{xx} = \frac{1}{5}m(b^2+c^2)$ | `< 5e-4`, $O(h^2)$ |
| Parallel-Axis Composite Inertia | $\mathbf{I}_{\text{total}} = \sum_k \left(\mathbf{I}_k + m_k [(\mathbf{r}_k \cdot \mathbf{r}_k)\mathbf{I}_3 - \mathbf{r}_k \otimes \mathbf{r}_k]\right)$ | `< 1e-12` |

#### 1.2.2 Watertightness & Manifold Topology Invariants

Every closed 3D surface shell produced by `pkg/geom` (`PanelMesh`) MUST satisfy:
1. **Euler-Poincaré Characteristic:** $\chi = V - E + F = 2$ for every genus-0 closed component (fuselage, wing, nacelle, store) and $\chi = 2 - 2g$ for genus-$g$ flow-through ducts ($g=1 \implies \chi = 0$).
2. **Manifold Edge Condition:** Every undirected edge is shared by **exactly 2** faces with opposite half-edge orientations (0 boundary edges, 0 non-manifold edges).
3. **Outward Normal Orientation:** Signed divergence-theorem volume $V = \frac{1}{6}\sum_{f} \mathbf{v}_{f,0} \cdot (\mathbf{v}_{f,1} \times \mathbf{v}_{f,2}) > 0$ (strictly positive).
4. **Minimum Mesh Quality:** Zero degenerate triangles ($\text{area} < 10^{-12}\text{ m}^2$), aspect ratio $< 100$ on VLM/panel surfaces, zero self-intersecting face pairs on canonical reference aircraft.

#### 1.2.3 Exact Sears-Haack Body Area Distribution $A(x)$

For a Sears-Haack body of length $L$, maximum radius $R_{\max}$, and normalized axial coordinate $\xi = x/L \in [0, 1]$:
$$R(\xi) = R_{\max} \left[4\xi(1-\xi)\right]^{3/4}, \qquad A(\xi) = \pi R_{\max}^2 \left[4\xi(1-\xi)\right]^{3/2}, \qquad V = \frac{3\pi^2}{16} R_{\max}^2 L$$
- **Verification Test:** Generate the 3D lofted Sears-Haack body in `pkg/geom` ($L = 10\text{ m}, R_{\max} = 0.5\text{ m}$), slice via `AreaDistribution(M = 1.0, N_x = 200)`:
  - Pointwise $|A_{\text{mesh}}(\xi_i) - A_{\text{exact}}(\xi_i)| / A_{\max} < 10^{-4}$ for all $\xi_i \in [0.02, 0.98]$.
  - Integrated volume $|V_{\text{mesh}} - V_{\text{exact}}| / V_{\text{exact}} < 10^{-4}$.

#### 1.2.4 Coordinate Frame & Sign Convention Bijectivity (`pkg/coord`)

- Round-trip transforms `CAD -> Body FRD -> Stability -> Wind -> Body FRD -> CAD` and `LLA -> ECEF -> NED -> ECEF -> LLA` (WGS-84 $a = 6378137.0\text{ m}$, $f = 1/298.257223563$) across 1,000 randomized states (including poles, antimeridian, $\alpha \in [-45^\circ, 45^\circ]$, $\beta \in [-45^\circ, 45^\circ]$) must invert to $< 10^{-12}\text{ m}$ / $< 10^{-12}\text{ rad}$.
- Sign-convention unit assertions enforcing #11: $+\delta_e \implies C_{m_{\delta_e}} < 0$, $+\delta_r \implies C_{n_{\delta_r}} < 0$, $+\delta_a \implies C_{l_{\delta_a}} < 0$.

---

### 1.3 Aerodynamics Analytical Truth Tests (`pkg/aero`)

| ID | Truth Test | Solver | Exact Analytical Target | Acceptance Tolerance |
| :--- | :--- | :--- | :--- | :---: |
| **V-AERO-01** | Thin Airfoil Lift Slope (NACA 0001, inviscid, $M=0$) | L1 Panel | $C_{l_\alpha} = 2\pi \approx 6.283185\text{ rad}^{-1}$ | $\pm 0.5\%$ ($N \ge 160$ panels) |
| **V-AERO-02** | Thin Airfoil Aerodynamic Center | L1 Panel | $x_{\text{ac}}/c = 0.2500$ | $\pm 0.002c$ |
| **V-AERO-03** | NACA 4-Digit Camber Thin-Airfoil Integrals (NACA 2401, inviscid) | L1 Panel | $\alpha_{L0} = -2.077^\circ$, $C_{m,c/4} = -0.0532$ | $\alpha_{L0} \pm 0.08^\circ$, $C_m \pm 0.003$ |
| **V-AERO-04** | Prandtl Elliptic Wing Induced Drag ($AR = 8$, untwisted elliptic chord) | L2 VLM (Trefftz) | $C_{D_i} = \frac{C_L^2}{\pi AR}$, Oswald $e = 1.0000$ | $e \in [0.995, 1.005]$ ($\pm 0.5\%$) |
| **V-AERO-05** | Prandtl Elliptic Spanload Distribution | L2 VLM | $\Gamma(y)/\Gamma_0 = \sqrt{1 - (2y/b)^2}$ | $L_2$ error $< 1.0\%$ |
| **V-AERO-06** | Prandtl-Glauert Compressibility Law ($M \in \{0.3, 0.5, 0.7\}$) | L1 / L2 VLM | $\frac{C_L(M)}{C_L(0)} = \frac{1}{\sqrt{1 - M^2}}$ | $< 10^{-4}$ (exact scaling) |
| **V-AERO-07** | Normal Shock Rankine-Hugoniot Jumps ($M_1 \in [1.05, 5.0]$) | High-Speed | Exact $M_2, P_2/P_1, T_2/T_1, \rho_2/\rho_1, P_{t2}/P_{t1}$ | $< 10^{-10}$ rel error |
| **V-AERO-08** | Oblique Shock $\theta\text{-}\beta\text{-}M$ & Detachment $\theta_{\max}(M)$ | High-Speed | $\tan\theta = 2\cot\beta \frac{M_1^2\sin^2\beta - 1}{M_1^2(\gamma + \cos 2\beta) + 2}$ | Residual $< 10^{-10}$ (weak & strong branches) |
| **V-AERO-09** | Prandtl-Meyer Function $\nu(M)$ & Inverse $M(\nu)$ ($M \in [1.0, 10.0]$) | High-Speed | $\nu(M) = \sqrt{\frac{\gamma+1}{\gamma-1}}\arctan\sqrt{\frac{\gamma-1}{\gamma+1}(M^2-1)} - \arctan\sqrt{M^2-1}$ | Round-trip $|M(\nu(M)) - M| < 10^{-10}$ |
| **V-AERO-10** | Ackeret Linear Supersonic Flat Plate ($M = 2.0, \alpha = 2^\circ$) | High-Speed | $C_l = \frac{4\alpha}{\sqrt{M^2-1}}$, $C_d = \frac{4\alpha^2}{\sqrt{M^2-1}}$, $x_{\text{ac}}/c = 0.500$ | $< 10^{-6}$ (linear), $< 2\%$ (shock-exp) |
| **V-AERO-11** | Exact Sears-Haack Minimum Wave Drag ($M \in \{1.2, 1.6, 2.0, 3.0\}$) | Area Rule (Eminton-Lord) | $\frac{D_w}{q_\infty} = \frac{128}{\pi}\frac{V^2}{L^4} = \frac{9\pi^2}{2}\frac{R_{\max}^4}{L^2}$ | $< 0.5\%$ relative error |
| **V-AERO-12** | Flat-Plate Laminar (Blasius) & Turbulent (Schlichting/White) $C_f$ | L0 / L1 BL | $C_{f,\text{lam}} = \frac{1.328}{\sqrt{Re_x}}$, $C_{f,\text{turb}} = \frac{0.455}{(\log_{10} Re_x)^{2.58}}$ | $< 10^{-6}$ (L0), $< 2\%$ (L1 integral BL) |

---

### 1.4 6-DOF Flight Mechanics & Rigid-Body Truth Tests (`pkg/flight`)

Executed using `SimIsolationFlags` to isolate individual physical laws without aerodynamic noise:

| ID | Truth Test | Isolation Flags | Exact Analytical Invariant | Acceptance Tolerance |
| :--- | :--- | :--- | :--- | :---: |
| **V-6DOF-01** | Torque-Free Asymmetric Rigid Body ($I_{xx}=100, I_{yy}=250, I_{zz}=400\text{ kg}\cdot\text{m}^2$, $\boldsymbol{\omega}_0 = [0.5, 1.2, 0.3]\text{ rad/s}$, $T=10^4\text{ s}$) | `DisableAero`, `DisablePropulsion`, `DisableGravity`, `DisableEarthRotation` | Rotational kinetic energy $E_{\text{rot}} = \frac{1}{2}\boldsymbol{\omega}^T\mathbf{I}\boldsymbol{\omega} = \text{const}$ and inertial $\|\mathbf{H}_I\| = \|\mathbf{R}_{IB}\mathbf{I}\boldsymbol{\omega}\| = \text{const}$ | Rel drift $< 10^{-10}$ (RK4 $\Delta t=0.01\text{ s}$ & DOPRI54) |
| **V-6DOF-02** | Dzhanibekov Intermediate-Axis Instability | Same as V-6DOF-01 | Perturbed spin about $I_{yy}$ ($\boldsymbol{\omega}_0 = [10^{-3}, 5.0, 0]$) flips sign of $\omega_y$ periodically while conserving $E_{\text{rot}}, \|\mathbf{H}\|$ | Flip occurs; $E_{\text{rot}}, \|\mathbf{H}\|$ drift $< 10^{-10}$ |
| **V-6DOF-03** | Quaternion Unit-Norm Drift & Gimbal-Lock Vertical Loop | `DisableAero`, `DisableGravity` | $10^6$ steps at $400\text{ Hz}$ ($2500\text{ s}$) continuous pitch rate $q = 1.0\text{ rad/s}$ through $\theta = \pm 90^\circ$ | $\max_k \left|\|\mathbf{q}_k\| - 1\right| < 10^{-12}$; zero NaN/discontinuity at $\theta = \pm 90^\circ$ |
| **V-6DOF-04** | WGS-84 Gravity Model (Somigliana + Free-Air / $J_2$) | `DisableAero`, `DisablePropulsion` | Equator $g(0^\circ, 0) = 9.7803253\text{ m/s}^2$, Pole $g(90^\circ, 0) = 9.8321849\text{ m/s}^2$, $45^\circ$ $g = 9.806199\text{ m/s}^2$ | $< 10^{-6}$ relative error |
| **V-6DOF-05** | Rotating-Earth Coriolis Free-Fall Deflection ($\phi = 45^\circ\text{ N}$, $h_0 = 1000\text{ m}$, $v_0 = 0$) | `DisableAero`, `DisablePropulsion`, `FlatEarth=false` | Exact eastward deflection $\Delta E = \frac{1}{3}\Omega_\oplus \cos\phi \, g \, t^3$ ($\Omega_\oplus = 7.292115\times 10^{-5}\text{ rad/s}$) | $< 10^{-5}$ relative error vs exact rotating-frame solution |
| **V-6DOF-06** | Horizontal Projectile Coriolis Acceleration | `DisableAero`, `DisablePropulsion`, `DisableGravity` | Lateral acceleration $\mathbf{a}_c = -2\boldsymbol{\Omega}_\oplus \times \mathbf{v}$ | $< 10^{-10}$ relative error |
| **V-6DOF-07** | Analytical Lanchester Phugoid Mode | Synthetic constant-$C_L$, $C_m=0$, $T=D$ point-mass 6-DOF at $V_0 = 100\text{ m/s}$ | Natural frequency $\omega_{n,\text{ph}} = \frac{\sqrt{2}\, g}{V_0} = 0.13869\text{ rad/s}$; damping $\zeta_{\text{ph}} = \frac{1}{\sqrt{2}(L/D)}$ | Eigenvalue & time-domain FFT match within $< 2.0\%$ |

---

### 1.5 Solution Verification: Grid & Timestep Convergence (Roache GCI)

Implemented in `pkg/vv/gci.go` per AIAA G-077-1998 and ASME V&V 20-2009:

Given three systematically refined discretizations $(h_1 < h_2 < h_3)$ with constant refinement ratio $r = h_2/h_1 = h_3/h_2 \ge 1.3$ and solution functionals $(f_1, f_2, f_3)$:
$$\hat{p} = \frac{\ln\!\left(\left|\frac{f_3 - f_2}{f_2 - f_1}\right|\right)}{\ln r}, \qquad \text{GCI}_{\text{fine}}^{21} = \frac{F_s}{r^{\hat{p}} - 1}\left|\frac{f_2 - f_1}{f_1}\right|, \qquad F_s = 1.25$$
Asymptotic range check: $\frac{\text{GCI}_{32}}{r^{\hat{p}} \text{GCI}_{21}} \approx 1.00 \pm 0.10$.

| Solver | Functional $f$ | 3-Level Refinement Sequence | Expected Order $\hat{p}$ | Max $\text{GCI}_{\text{fine}}$ |
| :--- | :--- | :--- | :---: | :---: |
| L1 2D Airfoil (NACA 0012, $\alpha=4^\circ$) | $C_l, C_d$ | $N \in \{80, 160, 320\}$ panels ($r = 2$) | $\hat{p} \in [1.5, 2.2]$ | $< 0.5\%$ ($C_l$), $< 2.0\%$ ($C_d$) |
| L2 3D VLM (Warren-12, $\alpha=5^\circ$) | $C_L, C_{D_i}$ | $(N_c \times N_b) \in \{4\times 10, 8\times 20, 16\times 40\}$ | $\hat{p} \in [1.2, 2.1]$ | $< 0.8\%$ |
| L3 3D Source-Doublet Panel (Ellipsoid) | $C_{p,\min}$ | $N_{\text{panels}} \in \{256, 1024, 4096\}$ | $\hat{p} \in [1.5, 2.2]$ | $< 1.0\%$ |
| 6-DOF RK4 Integrator (Phugoid 60 s) | $\Delta V(60\text{ s})$ | $\Delta t \in \{0.04, 0.02, 0.01\}\text{ s}$ | $\hat{p} \in [3.8, 4.2]$ | $< 10^{-6}$ |

---

## 2. Part II: Solution Validation (Published Wind-Tunnel & Flight-Test Benchmarks)

All reference wind-tunnel datasets, engine cycle decks, and flight-test parameters are embedded in `pkg/refdata` via `//go:embed` (with primary literature citations, tunnel correction notes, and SHA-256 integrity hashes) and exposed via MCP resources (`aperture://library/reference-aircraft`, `aperture://library/airfoils`).

Validation tolerances follow a two-tier gate:
- **PASS:** $|\text{error}| \le \text{Tol}$
- **WARN:** $0.75 \cdot \text{Tol} < |\text{error}| \le \text{Tol}$ (flagged in certification dossier; does not break PR)
- **FAIL:** $|\text{error}| > \text{Tol}$ (blocks release / nightly V&V gate)

### 2.1 2D Airfoil Benchmarks (`pkg/aero/l1`, `pkg/aero/highspeed`)

| Airfoil & Primary Reference | Flow Condition | Metric | Reference Value | Solver Level | Acceptance Tolerance |
| :--- | :--- | :--- | ---: | :--- | :---: |
| **NACA 0012** *(McCroskey 1987 AGARD-CP-437; Ladson NASA TM-4074; Abbott & von Doenhoff)* | $M = 0.15, Re = 6.0\times 10^6$, free transition ($N_{\text{crit}} = 9$) | $C_{l_\alpha}$ ($\alpha \in [0^\circ, 8^\circ]$) | `6.28–6.42 /rad` | L1 Viscous | $\pm 2.5\%$ |
| | | $C_{l_{\max}}$ | `1.58–1.62` | L1 Viscous | $\pm 5.0\%$ |
| | | $\alpha_{\text{stall}}$ | `16.0 deg` | L1 Viscous | $\pm 1.2^\circ$ |
| | | $C_{d0}$ ($\alpha = 0^\circ$) | `0.0056` (56 counts) | L1 Viscous | $\pm 8\%$ ($\pm 4.5$ cts) |
| | | $C_{m,c/4}$ ($\alpha = 0^\circ$) | `0.0000` | L1 Viscous | $\pm 0.002$ |
| | | $C_p(x/c)$ at $\alpha = 0^\circ, 10^\circ$ | Ladson Cp table | L1 Viscous | RMSE $< 0.030$ |
| **NACA 2412** *(Abbott & von Doenhoff, Theory of Wing Sections)* | $M = 0.15, Re = 3.0\times 10^6$, $N_{\text{crit}} = 9$ | $\alpha_{L0}$ | `-2.10 deg` | L1 Viscous | $\pm 0.15^\circ$ |
| | | $C_{l_\alpha}$ | `6.25 /rad` | L1 Viscous | $\pm 2.5\%$ |
| | | $C_{l_{\max}}$ | `1.68` | L1 Viscous | $\pm 5.0\%$ |
| | | $C_{m0}$ ($x = 0.25c$) | `-0.050` | L1 Viscous | $\pm 0.005$ |
| | | $C_{d0}$ ($C_l = 0.20$) | `0.0060` | L1 Viscous | $\pm 8\%$ |
| **NASA SC(2)-0714 Supercritical** *(Harris NASA TP-2969; Bartels)* | $M = 0.72, Re = 1.5\times 10^7$, fixed transition $x/c = 0.05$ | Design $C_l$ at $\alpha = 0.0^\circ$ | `0.70` | L1 + K-T / L4 | $\pm 5\%$ (L1), $\pm 2\%$ (L4) |
| | | Aft-loaded $C_{m,c/4}$ | `-0.140` | L1 / L4 | $\pm 0.015$ (L1), $\pm 0.008$ (L4) |
| | | Drag divergence $M_{dd}$ (Korn $\kappa_A = 0.95$) | `0.745` | High-Speed / L4 | $\pm 0.015$ |
| | | Upper-surface rooftop $C_p$ plateau | TP-2969 table | L4 CFD | RMSE $< 0.040$ |
| **6% Supersonic Biconvex** *(Ackeret / Busemann 2nd-Order & Shock-Expansion)* | $M = 2.0$ and $M = 3.0$, $\alpha \in [0^\circ, 10^\circ]$ | $C_l(\alpha)$ | Exact Shock-Exp | High-Speed 2D | $\pm 1.5\%$ |
| | | Wave drag $C_{d_w}(\alpha=0^\circ)$ | $\frac{16}{3\sqrt{M^2-1}}(t/c)^2$ | High-Speed 2D | $\pm 2.0\%$ |
| | | Surface $C_p(x/c)$ | Shock-Exp exact | High-Speed 2D | RMSE $< 0.005$ |

---

### 2.2 3D Subsonic & Swept Wing Benchmarks (`pkg/aero/l2`, `pkg/aero/l3`)

| Benchmark & Reference | Geometry & Condition | Metric | Reference Value | Acceptance Tolerance |
| :--- | :--- | :--- | ---: | :---: |
| **Bertin Canonical Rectangular Wing** *(Bertin & Cummings, Aerodynamics for Engineers)* | $AR = 5.0$, $\lambda = 1.0$, $\Lambda = 0^\circ$, flat/NACA 0012, $M = 0.1$ | $C_{L_\alpha}$ | `4.14 /rad` (VLM ref) | $\pm 1.5\%$ |
| | | $C_{D_i}/C_L^2$ (Trefftz) | `0.0645` ($e \approx 0.987$) | $\pm 1.5\%$ |
| | | $x_{\text{ac}}/\bar{c}$ | `0.242` | $\pm 0.008\bar{c}$ |
| **Warren-12 Swept Tapered Wing** *(ESDU / Katz & Plotkin / AVL Benchmark)* | $AR = 2.828$, $\lambda = 1/3$, $\Lambda_{LE} = 53.54^\circ$, $\Lambda_{c/4} = 45.0^\circ$, $M = 0.0$ | $C_{L_\alpha}$ | `2.743 /rad` | $\pm 1.5\%$ |
| | | $C_{D_i}/C_L^2$ | `0.1145` | $\pm 2.0\%$ |
| | | $x_{\text{ac}}/\bar{c}$ | `0.258` (from MAC LE) | $\pm 0.008\bar{c}$ |
| | | Spanload $c_l(y)/C_L$ | Published VLM table | $L_2 < 1.5\%$ |
| **NACA RM A50K27 $45^\circ$ Swept Wing** *(Kolbe & Boltz, NACA RM A50K27)* | $AR = 3.0$, $\lambda = 0.5$, $\Lambda_{c/4} = 45^\circ$, NACA 64A010, $M = 0.25$ & $M = 0.80$ | $C_{L_\alpha}$ ($M=0.25$) | `2.86 /rad` | $\pm 3.0\%$ |
| | | $C_{L_\alpha}$ ($M=0.80$, P-G) | `3.52 /rad` | $\pm 4.0\%$ |
| | | $C_p(x/c)$ at $\eta = 0.20, 0.60, 0.85$ | RM A50K27 table | L3 Panel RMSE $< 0.05$ |
| **Wing-Tail Downwash Interaction** *(Silverstein & Katzoff, NACA TR-648)* | $AR_w = 6.0$ wing + $AR_t = 4.0$ horizontal tail at $l_t = 2.5\bar{c}$, $z_t = 0.2\bar{c}$ | Downwash slope $d\varepsilon/d\alpha$ | `0.38` | $\pm 4.0\%$ |
| | | Elevator effectiveness $C_{m_{\delta_e}}$ | `-1.12 /rad` | $\pm 4.0\%$ |

---

### 2.3 3D Transonic & Supersonic Benchmarks (`pkg/aero/l3`, `pkg/aero/highspeed`, `internal/cfd`)

#### 2.3.1 ONERA M6 Wing (AGARD-AR-138, Schmitt & Charpin 1979)
- **Condition:** $M = 0.8395$, $\alpha = 3.06^\circ$, $Re_{\bar{c}} = 11.72\times 10^6$, $\Lambda_{LE} = 30^\circ$, $AR = 3.8$, $\lambda = 0.562$, ONERA D symmetric airfoil.
- **Spanwise $C_p(x/c)$ Validation Stations:** $\eta = 2y/b \in \{0.20, 0.44, 0.65, 0.80, 0.90, 0.96\}$.
- **Fidelity-Tiered Acceptance:**
  - **L2/L3 + Transonic Correction (Rapid IDE Tier):** Integrated $C_L = 0.270 \pm 6\%$, $C_D$ within $\pm 15$ counts, subsonic lower-surface $C_p$ RMSE $< 0.06$.
  - **L4 External CFD Bridge (SU2 Euler / RANS SA):** Integrated $C_L = 0.270 \pm 2.5\%$, $C_D = 0.0175 \pm 8$ counts (RANS), upper-surface $\lambda$-shock coalescing at $\eta = 0.80$ ($x_s/c \approx 0.28 \pm 0.03$), all 6 span stations $C_p$ RMSE $< 0.045$.

#### 2.3.2 NASA Common Research Model — CRM (AIAA DPW-4/5/6, Vassberg et al.)
- **Condition:** Wing-Body-Tail (WBT) configuration, $M = 0.85$, design $C_L = 0.500$, $Re_{\bar{c}} = 5.0\times 10^6$.
- **Acceptance:**
  - **L0 + L2 + Transonic Drag Divergence:** Cruise $C_D(C_L=0.50)$ within $\pm 12$ drag counts of DPW-5/6 median ($C_D \approx 0.0253$), $M_{dd} = 0.855 \pm 0.012$, trimmed $C_m = 0 \pm 0.005$.
  - **L4 CFD Bridge (SU2 RANS):** Cruise $C_D$ within $\pm 5$ drag counts, $L/D_{\max}$ within $\pm 2.5\%$, sectional $C_p$ RMSE $< 0.04$.

#### 2.3.3 Supersonic Wave-Drag Bodies: Sears-Haack & NACA RM-10
- **Conditions:** $M \in \{1.60, 2.00, 2.50\}$, $\alpha = 0^\circ$, fineness ratio $L/D = 12.2$ (RM-10 parabolic body of revolution, NACA TN-2944).
- **Acceptance:**
  - **Sears-Haack:** Eminton-Lord Mach-cut wave drag $C_{D_w}$ within $\pm 0.5\%$ of exact analytical $\frac{9\pi^2}{2}\frac{R_{\max}^4}{L^2 S_{\text{ref}}}$ (code verification) and $\pm 3\%$ vs wind-tunnel total $C_D$ after adding Eckert skin friction.
  - **NACA RM-10:** Wave drag $C_{D_w}$ + skin friction $C_{D_f}$ matches NACA TN-2944 / NASA Langley wind tunnel data within $\pm 6\%$ across $M \in [1.6, 2.5]$.

#### 2.3.4 Supersonic / High-AoA Slender Delta Wings — Polhamus Vortex-Lift Validation
- **Reference:** Polhamus (NASA TN D-3767, 1966) & Wentz & Kohlman (NASA CR-1778, 1971) sharp-leading-edge flat delta wings, $\alpha \in [0^\circ, 35^\circ]$.
- **Equation Verified:** $C_L(\alpha) = K_p \sin\alpha \cos^2\alpha + K_v \cos\alpha \sin^2\alpha$ with $K_p, K_v$ extracted directly from Aperture's L2 VLM leading-edge suction distribution.

| Delta Aspect Ratio | $\Lambda_{LE}$ | Pre-Breakdown $\alpha$ Range | Vortex Breakdown $\alpha_{bd,\text{ref}}$ | $C_L(\alpha)$ Tolerance (Pre-Breakdown) | $\alpha_{bd}$ Tolerance |
| :---: | :---: | :---: | :---: | :---: | :---: |
| **$AR = 1.0$** | $76.0^\circ$ | $0^\circ\text{–}30^\circ$ | $\approx 33^\circ$ | $\pm 5.0\%$ | $\pm 2.5^\circ$ |
| **$AR = 1.5$** | $69.4^\circ$ | $0^\circ\text{–}25^\circ$ | $\approx 28^\circ$ | $\pm 5.0\%$ | $\pm 2.5^\circ$ |
| **$AR = 2.0$** | $63.4^\circ$ | $0^\circ\text{–}20^\circ$ | $\approx 22^\circ$ | $\pm 5.0\%$ | $\pm 2.5^\circ$ |

---

### 2.4 Propulsion Cycle-Deck Benchmarks (`pkg/prop`)

Validated using station-by-station `StationState{StationID, Tt, Pt, Mach, MassFlow, Gamma, Cp}` outputs (Stations `0, 2, 2.5, 3, 4, 4.5, 5, 6, 7, 8, 9`) against Mattingly (*Elements of Propulsion*, 2nd Ed.) and NASA EngineSim reference decks.

| Engine Reference Class | Operating Checkpoint | Metrics Validated | Reference Source | Tolerance |
| :--- | :--- | :--- | :--- | :---: |
| **Pure Turbojet (J85-GE-21 / Mattingly Ch. 5)** | SLS ($M=0, h=0$) & $M=0.9, h=11\text{ km}$, $\pi_c = 8.3, T_{t4} = 1250\text{ K}$ | Station $T_{t3}, P_{t3}, T_{t5}, P_{t9}$, Specific Thrust $F/\dot{m}_0$, TSFC | Mattingly Textbook / NASA EngineSim | Station $T_t, P_t \pm 1.0\%$; $F_n, \text{TSFC} \pm 2.0\%$ |
| **Low-Bypass Afterburning Fighter Turbofan (F100-PW-229 class)** | SLS Mil & Max AB; $M=0.9/9\text{ km}$; $M=1.6/11\text{ km}$; $M=2.0/12\text{ km}$ ($\text{BPR}=0.36, \text{OPR}=32, T_{t4}=1750\text{ K}, T_{t7}=2100\text{ K}$) | Installed $F_n$, TSFC, nozzle exit $M_9$, MIL-E-5008B inlet recovery $\eta_r(M) = 1 - 0.075(M-1)^{1.35}$ | Mattingly AEDsys / Public F100-229 Deck | $\eta_r(M) < 0.1\%$; $F_n, \text{TSFC} \pm 3.0\%$ |
| **High-Bypass Civil Turbofan (CFM56-5B/7B class)** | SLS Takeoff ($120\text{ kN}$), TOC ($M=0.78, 10.7\text{ km}$), Cruise ($M=0.80, 11\text{ km}$), $\text{BPR}=5.5, \text{OPR}=32.6$ | Installed $F_n$, Cruise TSFC ($\approx 17.0\text{ g/(kN}\cdot\text{s)}$), core/bypass thrust split | NASA EngineSim / ICAO EEDB | $F_n \pm 2.5\%$; Cruise TSFC $\pm 2.5\%$ |
| **BEMT Propeller (NACA 5868-9 / Clark-Y 2-Blade)** | Advance ratio $J \in [0.2, 1.2]$, blade pitch $\beta_{0.75R} = 20^\circ, 30^\circ$ | $C_T(J), C_P(J)$, propulsive efficiency $\eta_p(J)$ | NACA TR-640 (Hartman & Biermann) | $\pm 3.0\%$ across unstalled $J$ |

---

### 2.5 6-DOF Stability, Control & Built-In Reference Aircraft Library (`pkg/refdata`, `pkg/flight`, `pkg/fcs`, `pkg/structures`)

Aperture ships **four industrial, fully validated Reference Aircraft** inside `pkg/refdata` (loadable directly in the GUI, CLI, and MCP via `aperture://library/reference-aircraft/{id}`). Every release must pass all eigenmode, trim, flying-qualities, structural, and performance checkpoints for all four aircraft.

#### Ref-1: General Aviation — Cessna 172 / Navion (`ref1_ga_navion`)
- **Primary Reference:** Roskam (*Airplane Flight Dynamics*, Part I) & Nelson (*Flight Stability and Automatic Control*, Appendix B — Navion at $V_0 = 53.64\text{ m/s}$ [176 ft/s], SL, $m = 1247\text{ kg}$, $S = 17.1\text{ m}^2$, $b = 10.18\text{ m}$, $\bar{c} = 1.74\text{ m}$).
- **Validated Checkpoints:**
  - Trim: $\alpha_{\text{trim}}, \delta_{e,\text{trim}}$, throttle setting within $\pm 3\%$ (residual norm $< 10^{-10}$).
  - Stability derivatives: $C_{L_\alpha}, C_{m_\alpha}, C_{m_q}, C_{Y_\beta}, C_{l_\beta}, C_{n_\beta}, C_{l_p}, C_{n_r}$ within $\pm 4\%$.
  - Linearized 12-state `(A, B, C, D)` eigenmodes:

| Mode | Ref $\omega_n$ (rad/s) or $\tau$ (s) | Ref $\zeta$ | Acceptance Tolerance |
| :--- | :--- | :---: | :---: |
| Short Period | $\omega_n = 3.63\text{ rad/s}$ | $\zeta = 0.69$ | $\omega_n \pm 5\%$, $\zeta \pm 0.04$ |
| Phugoid | $\omega_n = 0.214\text{ rad/s}$ | $\zeta = 0.040$ | $\omega_n \pm 5\%$, $\zeta \pm 0.015$ |
| Dutch Roll | $\omega_n = 2.34\text{ rad/s}$ | $\zeta = 0.21$ | $\omega_n \pm 5\%$, $\zeta \pm 0.03$ |
| Roll Subsidence | $\tau_r = 0.119\text{ s}$ ($\lambda = -8.40$) | — | $\pm 5\%$ |
| Spiral | $\tau_s = 113\text{ s}$ ($\lambda = -0.0088$) | — | Sign match; $|\Delta\lambda| < 0.005$ |

#### Ref-2: Transonic Airliner — Boeing 747-100 / NASA CRM (`ref2_airliner_b747`)
- **Primary Reference:** Heffley & Jewell (*Aircraft Handling Qualities Data*, NASA CR-2144, 1972) — Condition 1: Cruise ($M = 0.80, h = 12{,}192\text{ m}$ [40,000 ft], $m = 288{,}773\text{ kg}$); Condition 2: Power Approach ($M = 0.25$, SL).
- **Validated Checkpoints:**
  - Full longitudinal & lateral-directional eigenmodes at Cruise & Approach:
    - Cruise Short Period: $\omega_n \approx 1.10\text{ rad/s}, \zeta \approx 0.37$ ($\pm 5\%$ / $\pm 0.04$).
    - Cruise Phugoid: $\omega_n \approx 0.067\text{ rad/s}, \zeta \approx 0.048$ ($\pm 5\%$ / $\pm 0.015$).
    - Cruise Dutch Roll: $\omega_n \approx 0.95\text{ rad/s}, \zeta \approx 0.062$ (yaw-damper off $\to$ Level 2/3) and $\zeta \ge 0.19$ (yaw-damper on $\to$ **MIL-STD-1797A / FAR 25 Level 1**).
  - Automated `HQReport` verifies MIL-STD-1797A Class III Category B/C compliance transitions accurately when yaw damper is toggled.
  - FAR Part 25 V-n envelope ($n_{\max} = +2.5g$, $n_{\min} = -1.0g$, $V_A, V_C, V_D$) and OEI minimum control speed $V_{MC}$ trim convergence.

#### Ref-3: Supersonic Fighter — F-16 (`ref3_fighter_f16`)
- **Primary Reference:** Nguyen et al. (*Simulator Study of Stall/Post-Stall Characteristics of a Fighter Airplane with Relaxed Longitudinal Static Stability*, NASA TP-1538, 1979) & Stevens & Lewis (*Aircraft Control and Simulation*).
- **Validated Checkpoints:**
  1. **Relaxed Static Stability (RSS) Bare Airframe:** At $x_{cg} = 0.35\bar{c}$, $M = 0.6, h = 4572\text{ m}$ (15,000 ft), linearization MUST detect an **unstable real longitudinal pole** ($\lambda > 0$, $T_2 \approx 0.5\text{–}1.5\text{ s}$), proving the solver does not artificially clamp unstable modes.
  2. **Closed-Loop FBW Stabilization (`pkg/fcs`):** Engaging the NASA TP-1538 pitch-rate / $\alpha$-limiter CAS stabilizes the bare airframe into **MIL-STD-1797A Class IV Category A Level 1** flying qualities, with `BodeSweep` verifying Gain Margin $\ge 6.0\text{ dB}$ and Phase Margin $\ge 45^\circ$ across the flight envelope.
  3. **High-AoA Nonlinear Aerodynamics & $\alpha$-Limiter:** Full $\alpha \in [-10^\circ, +45^\circ]$ lookup + full aft-stick pull-up maneuver demonstrates $\alpha$ smoothly limited to $\le 25^\circ$ and $N_z \le 9.0g$ without departure or integrator blowup.
  4. **Energy-Maneuverability ($P_s$) Envelopes (`pkg/mission`):** At $h = 4572\text{ m}$ (15,000 ft), $50\%$ internal fuel, Max AB:
     - $1g$ level $P_s(M)$ peak near $M \approx 0.90\text{–}0.95$ ($\approx 200\text{–}240\text{ m/s}$) within $\pm 6\%$ of reference EM chart.
     - Corner velocity $V_{\text{corner}}$ ($9g$ structural limit intersects $C_{L_{\max}}$ aerodynamic limit) at $M \approx 0.65\text{–}0.72$, sustained turn rate $\omega_{\text{sust}}$ within $\pm 5\%$.
     - MIL-A-8861 V-n envelope ($+9.0g / -3.0g$ limit, $1.5\times$ ultimate).

#### Ref-4: Tactical / High-Aspect-Ratio HALE UAV (`ref4_hale_uav`)
- **Primary Reference:** High-$AR$ ($AR = 22.0$, $b = 35.0\text{ m}$, $Re \in [2.5\times 10^5, 1.5\times 10^6]$, laminar NACA 64-series / E387-class airfoil, flexible composite wingbox).
- **Validated Checkpoints:**
  1. **Low-Reynolds Transition & Separation Bubble:** L1 viscous solver detects laminar separation bubble at $Re = 3\times 10^5$ and captures $C_{d0}$ rise and $C_{l_{\max}}$ drop vs $Re = 1.5\times 10^6$ within $\pm 6\%$ of Selig UIUC low-$Re$ wind-tunnel database.
  2. **Coupled Aeroelastic Screening (`pkg/structures`):**
     - Static torsional divergence dynamic pressure $q_D = \frac{K_\theta}{e_a S c C_{L_\alpha}}$ matches exact analytical beam theory within $< 1.0\%$.
     - Modal **p-k flutter solver** validated against the exact **2-DOF Theodorsen typical-section benchmark** (Isogai / Goland wing: $V_f = 137.2\text{ m/s}, \omega_f = 70.7\text{ rad/s}$) within $\pm 5.0\%$ on flutter speed $V_f$ and frequency $\omega_f$.
     - Coupled 1st wing bending mode in 6-DOF (`eta_1, etaDot_1`) alters short-period damping in the expected direction without numerical instability.

---

## 3. Part III: Automated Testing Strategy, Visual/MCP/Blueprint Suites & CI/CD Quality Gates

### 3.1 Go Test Pyramid, Property-Based Fuzzing & Golden Numerical Regression

Aperture enforces four test tiers using standard Go 1.26 tooling (`go test`, `testing.F`, `testing.B`) with zero external flaky runners:

1. **Unit & Analytical Verification Tests (`go test ./...`, PR Gate `< 30 s`)**
   - All Part I Code Verification suites (`pkg/vv/verify/...`), coordinate round-trips, unit conversions, `RevisionID`/`ProvenanceHash` determinism, and fast L0/L1/L2/6-DOF unit tests.
   - Executed with `-race` on every PR to catch data races across solver goroutine pools, lock-free SPSC telemetry rings, and UI snapshot channels.
2. **Property-Based & Fuzzing Suite (`pkg/vv/fuzz/...`, Go Native `testing.F`)**
   - Fuzzes all parametric inputs across `pkg/geom`, `pkg/aero`, `pkg/prop`, `pkg/mass`, `pkg/structures`, `pkg/flight`, and `pkg/blueprint` to guarantee **zero panics, zero NaN/Inf leaks, zero singular-matrix crashes, and zero unphysical outputs** (e.g., $\rho \le 0$, $C_D < 0$, $\|\mathbf{q}\| \notin [1-10^{-9}, 1+10^{-9}]$, negative mass/inertia diagonals).
   - **Targeted Fuzz Harnesses:**
     - `FuzzAirfoilCSTAndL1`: arbitrary CST weights, thickness $t/c \in [0.005, 0.35]$, $\alpha \in [-30^\circ, 30^\circ]$, $Re \in [10^4, 10^8]$, $M \in [0, 3.0]$.
     - `FuzzWingVLMAndMesher`: arbitrary sweep $[-45^\circ, 75^\circ]$, taper $[0.05, 2.0]$, dihedral $[-20^\circ, 45^\circ]$, twist $[-15^\circ, 15^\circ]$, control deflections $[-45^\circ, 45^\circ]$ — asserts finite $C_L, C_D, C_m$, graceful error on degenerate geometry, and `EulerCharacteristic() == 2` on valid closed shells.
     - `FuzzPropulsionCycle`: arbitrary OPR, BPR, $T_{t4}$, Mach, altitude — asserts conservation of energy and clean `ErrCompressorSurge` / `ErrThermalChoke` instead of NaN/panic.
     - `Fuzz6DOFStepAndTrim`: randomized states, inertias, wind gusts, and fault injections — asserts finite derivatives and bounded quaternion norm.
     - `FuzzDataExporters`: round-trip fuzzing of `.aperture` YAML/JSON, columnar binary `.aerodb`/`.telemetry`, CSV, MATLAB `.mat`, JSBSim XML, and DATCOM exports verifying bit-exact / `< 1e-12` schema fidelity.
3. **Golden Numerical Regression Tests (`testdata/vv/golden_numeric/...`)**
   - Canonical sorted-key JSON snapshots for every reference aircraft (`Ref-1`..`Ref-4`), airfoil polar, VLM spanload, engine cycle deck, linearized `(A,B,C,D)` matrix, and `AeroDB` slice.
   - Strict float comparator: $|a - b| \le \text{AbsTol} + \text{RelTol} \cdot |b|$ (default $\text{AbsTol} = 10^{-10}$, $\text{RelTol} = 10^{-7}$ for deterministic pure-Go solvers).
   - **Zero-Flake Determinism Gate:** Every golden test executes twice in CI (including with `GOMAXPROCS=1` vs `GOMAXPROCS=8`) and asserts identical `ProvenanceHash` and identical numerical results within $10^{-12}$ (guarding against nondeterministic parallel reduction order in goroutine pools).
4. **Full Validation & External CFD Suite (`go test -tags=vv_full ./pkg/vv/validate/...`)**
   - Runs all Part II wind-tunnel and flight-test benchmarks, Roache 3-grid GCI convergence checks, Monte Carlo dispersion tests, and (when SU2/OpenFOAM is present in the Nix nightly runner) the L4 ONERA M6 & CRM CFD smoke benchmarks.

---

### 3.2 Native UI & Headless 3D Renderer Visual Regression Suite (NixOS CI)

Because CI runs on **headless Linux/NixOS** with zero physical display or GPU guaranteed, visual verification uses Aperture's deterministic pure-Go rendering pipeline (`pkg/render/swrast`, `pkg/plot`, and `gio/app/headless`):

#### 3.2.1 Golden PNG Visual Regression Corpus (`pkg/vv/visual/...`)
Every PR renders a curated 10-image golden corpus at `1280×720` via `pkg/render.RenderViewport(ctx, RenderRequest{Backend: BackendSoftware, ...})` and `pkg/plot.Export(ctx, PlotSpec{Format: FormatPNG, ...})`:

| Golden ID | Target Renderer | Scene / Engineering View | Verification Focus |
| :--- | :--- | :--- | :--- |
| `vis_01_ref3_3view_ortho` | `pkg/render/swrast` | Ref-3 F-16 Orthographic 3-View + FS/BL/WL Datum Grid | Exact orthographic projection, hidden-line removal, CAD axes |
| `vis_02_ref2_iso_matcap` | `pkg/render/swrast` | Ref-2 B747/CRM Isometric CAD MatCap + CG/NP/MAC Markers | Shading normals, watertightness (no cracks/holes), marker placement |
| `vis_03_m6_cp_heatmap` | `pkg/render/swrast` | ONERA M6 Surface $C_p$ Colormap (Viridis) + Calibrated Colorbar | Scalar-to-RGB perceptual mapping, colorbar ticks & units |
| `vis_04_warren12_streamlines` | `pkg/render/swrast` | Warren-12 Wing + 3D Streamlines + Trailing Vortex Sheet | CSR-packed streamline rendering, depth sorting |
| `vis_05_ref3_mach_cone` | `pkg/render/swrast` | Ref-3 F-16 at $M = 1.8$ + Translucent Mach Cone + Area-Rule Slice | Alpha blending, cross-section slice plane intersection |
| `vis_06_plot_drag_polar` | `pkg/plot` (PNG+SVG) | NACA 0012 / 2412 Multi-Series $C_l(\alpha)$ & $C_l(C_d)$ Polar | Axis scaling, gridlines, legend, tabular monospace ticks |
| `vis_07_plot_vn_envelope` | `pkg/plot` (PNG+SVG) | Ref-2 FAR 25 V-n Maneuver & Gust Envelope with Shaded Regions | Filled polygons, $V_A/V_C/V_D/V_S$ annotations |
| `vis_08_plot_root_locus` | `pkg/plot` (PNG+SVG) | Ref-3 F-16 Open vs Closed-Loop $s$-Plane Pole-Zero Map | Constant-$\zeta$/$\omega_n$ radial grid, unstable RHP shading |
| `vis_09_plot_ps_doghouse` | `pkg/plot` (PNG+SVG) | Ref-3 F-16 $P_s(M, h)$ & Turn-Rate Doghouse Contour Plot | Iso-contour marching squares, corner-velocity callout |
| `vis_10_blueprint_ga_sheet` | `pkg/blueprint` (PDF→PNG) | Ref-1 ISO A1 General Arrangement Sheet + Title Block + GD&T | Sheet border, zone grid, line weights, non-overlapping callouts |

#### 3.2.2 Perceptual Diff & Tolerance Gate (`pkg/vv/visual/ssim.go`)
- **Primary Check (Pinned Nix Toolchain):** Bit-exact SHA-256 match for `pkg/render/swrast` pure-Go software rasterizer.
- **Secondary Perceptual Gate (Cross-Arch / Font-Minor Tolerance):**
  - Structural Similarity Index: $\text{SSIM} \ge 0.9985$
  - Max per-pixel perceptual color difference (CIEDE2000): $\max \Delta E_{00} < 1.5$ and 99.9th-percentile $\Delta E_{00} < 0.5$
  - Max per-channel RGB delta: $\le 2 / 255$ on $> 99.9\%$ of pixels.
- On failure, CI automatically writes `actual.png`, `diff_heatmap.png` (amplified $10\times$ pixel deltas), and `metrics.json` to CI artifacts.

#### 3.2.3 Gio UI Frame Budget & Idle-Zero Verification
Using `gio/app/headless` + `internal/ui/app.FrameMetrics`:
- **Active Interaction Budget:** Simulate 120 consecutive frames with live 3D viewport blit + 6-DOF telemetry strip-chart update; assert 99th-percentile `FrameMetrics.TotalNs < 4_000_000` (`4.0 ms` @ 240 Hz) and `FrameMetrics.HeapAllocs < 64` allocs/frame.
- **Idle-Zero Invariant:** With no input events and simulation paused, run event loop for `2.0 s`; assert `0` unnecessary `FrameEvent` redraws (`0%` idle GPU/CPU burn).

---

### 3.3 Production Blueprint, CAD/PMI & DFM Verification Gates (`pkg/blueprint`)

Per the zero-human-cleanup manufacturing requirement (`docs/plan/09-production-blueprints-tdp.md`), `pkg/vv` enforces five automated manufacturing verification gates on every Reference Aircraft TDP export:

| Gate ID | Artifact / Subsystem | Automated Verification Checks | Acceptance Criterion |
| :--- | :--- | :--- | :--- |
| **MFG-01** | **STEP AP242 + PMI (`ISO 10303-242`)** | Parse exported `.stp` with strict ISO 10303-21 lexical/entity validator: verify `ADVANCED_BREP_SHAPE_REPRESENTATION` uses exact `B_SPLINE_SURFACE_WITH_KNOTS` (zero faceted `POLY_LOOP` triangles on OML/IML), valid assembly `NEXT_ASSEMBLY_USAGE_OCCURRENCE` tree, embedded semantic PMI datum/tolerance entities, and round-trip BBox & surface-area agreement with `pkg/geom`. | `0` syntax/entity errors; BBox/area diff $< 10^{-5}$ |
| **MFG-02** | **DXF R2018 (`AC1032`) 1:1 Flat Patterns** | Parse every exported `.dxf`: verify strict layer taxonomy (`OML_VISIBLE`, `HIDDEN`, `CENTERLINE`, `DATUM_GRID`, `DIM_GDT`, `CUT_PROFILE_1TO1`, `BEND_LINE`, `TOOLING_HOLE`, `PLY_BOUNDARY`, `TITLE_BLOCK`), **100% geometric closure** of every `CUT_PROFILE_1TO1` polyline (endpoint gap $< 10^{-4}\text{ mm}$), zero self-intersections, bend-allowance unfolded length vs 3D neutral-axis length $< 0.05\text{ mm}$, and nested-sheet minimum kerf clearance with zero overlapping bounding polygons. | `0` open contours; `0` overlaps; length err $< 0.05\text{ mm}$ |
| **MFG-03** | **PDF/A-1b Multi-Sheet Drawing Set** | Validate PDF/A-1b structure, embedded fonts, vector-only geometry (zero low-res raster fallbacks), ASME Y14.5 / ISO 128 line-weight hierarchy (`0.50/0.25/0.18/0.70 mm`), non-overlapping text/dimension bounding boxes, and title-block cryptographic `ProvenanceHash` + `RevisionID` match. | `0` PDF/A violations; `0` colliding callout bboxes |
| **MFG-04** | **DFM Release Gate (Positive & Negative Tests)** | Run DFM validator on clean Reference Aircraft (must `PASS` with `0` blockers) AND on **7 injected fault fixtures**: (1) bend radius $< R_{\min}$, (2) fastener edge distance $< 2D$, (3) composite ply drop-off $> 1:20$, (4) trailing-edge thickness $<$ machinable min, (5) internal spar/gear-bay geometric clash, (6) structural $\text{MoS} < 0$, (7) missing datum reference frame. Every fault MUST trigger the exact hard-block DFM error code and prevent TDP release. | `100%` fault detection (`7/7` hard-blocked) |
| **MFG-05** | **MIL-DTL-31000B Signed TDP & CMM Pack** | Verify deterministic SHA-256 manifest of `<aircraft>_rev-<hash>_TDP.zip`, 1:1 part-number referential integrity across BOM / Fastener Schedule / Drawing Callouts / STEP nodes, and CMM inspection point cloud (`X,Y,Z,Nx,Ny,Nz`) unit-normal validity ($\|\mathbf{n}\|=1 \pm 10^{-9}$) + zero out-of-tolerance nominal points on OML. | `100%` hash & BOM cross-ref integrity |

---

### 3.4 MCP Protocol Compliance & Closed-Loop AI Agent End-to-End Suite (`pkg/vv/mcpsuite/...`)

1. **Dual-Transport Protocol Compliance (`protocol_test.go`)**
   - Tests identical JSON-RPC 2.0 sequences over both `mcp.NewStdioTransport(r, w)` (`io.Pipe`) and `mcp.NewHTTPHandler(srv, opts)` (`httptest.NewServer` Streamable HTTP/SSE).
   - Verifies `initialize` handshake, protocol version negotiation (`2025-03-26`), capability advertisement, bearer-token auth enforcement (401/403 on missing/invalid token), `tools/list`, `tools/call`, `resources/read` (`aperture://...`), and `prompts/get`.
2. **Programmatic JSON Schema & SI-Unit Audit (`schema_audit_test.go`)**
   - Iterates over `mcp.ToolSchemaRegistry()` and asserts:
     - Every tool input & output schema compiles as valid **JSON Schema Draft 2020-12**.
     - Every physical numeric parameter explicitly declares its SI unit in metadata/description (`m`, `kg`, `rad`, `m/s`, `Pa`, `N`, etc.).
     - Canonical sorted-key JSON output and structured error codes distinguishing `ERR_INVALID_PARAMS`, `ERR_SOLVER_DIVERGED`, `ERR_DFM_BLOCKED`, `ERR_TIMEOUT`, and `ERR_CANCELLED`.
3. **Concurrency, Cancellation, Safety Budgets & Live IDE IPC (`concurrency_test.go`)**
   - Fires 16 concurrent `tools/call` requests (mix of read-only `aircraft_inspect`, `aero_vlm_run`, and `flight_trim`) with `-race` enabled; verifies revision isolation and deterministic cache hits.
   - Sends `notifications/cancelled` / `ctx.Cancel()` mid-sweep; asserts solver aborts cleanly within `< 50 ms` with zero leaked goroutines (`runtime.NumGoroutine()` check).
   - Injects wall-clock & memory cap violations; asserts graceful `ERR_BUDGET_EXCEEDED` without crashing the server.
   - Spins up a mock IDE Unix domain socket (`$XDG_RUNTIME_DIR/aperture/ide-<pid>.sock`) and verifies the full NDJSON JSON-RPC 2.0 proposal flow: `ide.propose_diff` $\to$ ghost preview $\to$ `ide.proposal_decision(accepted)` $\to$ atomic undo checkpoint `new_rev` $\to$ `project_rollback`.
4. **Closed-Loop AI-in-the-Loop Optimization Smoke Test (`ai_e2e_test.go`)**
   - A deterministic scripted mock-LLM agent connects over MCP `stdio` to `aperture-mcp` and executes a complete multi-disciplinary engineering loop on the built-in `pkg/mdao/fixtures` Ref-1 / NACA 2412 wing fixture (`seed = 42`):
     1. `project_create` / load Ref-1 baseline $\to$ `aircraft_inspect`
     2. `aero_vlm_run` + `structures_wingbox_check` (record baseline $L/D$, static margin, wingbox MoS)
     3. `optimize_run` (2-variable aspect-ratio + taper-ratio optimization subject to static margin $\ge 5\%$ and wingbox $\text{MoS} \ge 0.0$)
     4. `render_viewport` (verify valid base64 PNG decoded cleanly) + `blueprint_validate_dfm` + `project_export`
   - **Acceptance:** Strictly improves objective $L/D$ over baseline, satisfies all hard constraints, produces identical `RevisionID` & optimal parameters across runs, and completes in **`< 10 s`** wall-clock on CI.

---

### 3.5 Performance, Memory & Real-Time Latency Budgets (`pkg/vv/perf/...`)

Enforced via Go `testing.B` benchmarks and `benchstat` regression checks (CI fails if latency regresses $> 15\%$ or exceeds hard ceiling):

| Operation / Subsystem | Reference Workload | Hard Latency Ceiling | Memory / Allocation Budget |
| :--- | :--- | :---: | :---: |
| **L1 2D Viscous Airfoil Polar** | NACA 0012, 160 panels, 12 AoA sweep ($-4^\circ\text{..}14^\circ$), $Re = 6\times 10^6$ | **`< 50 ms`** | `< 4 MB/polar` |
| **L2 3D VLM Solve** | 400 panels (wing + H-tail + V-tail), 1 condition + Trefftz drag + derivatives | **`< 100 ms`** | `< 16 MB/solve` |
| **L3 3D Source-Doublet Panel** | 1,500 watertight surface panels, GMRES solve + $C_p$ field | **`< 500 ms`** | `< 64 MB/solve` |
| **Supersonic Area Rule** | 200 axial stations $\times$ 16 roll angles, Eminton-Lord wave drag | **`< 40 ms`** | `< 8 MB/solve` |
| **6-DOF Integration Step** | `AeroDB.Lookup` + WGS-84 gravity + RK4 step + `TelemetryFrame` push | **`< 50 us`** ($>20\text{ kHz}$ single-core) | **`0 B/op`, `0 allocs/op`** |
| **6-DOF Batch Acceleration** | 60 s flight maneuver @ 100 Hz (6,000 steps) headless | **`< 60 ms`** ($>1000\times$ real-time) | `< 1 MB` total |
| **Nonlinear Trim + Linearize** | Ref-3 F-16 6-DOF trim + 12-state `(A,B,C,D)` + eigenmodes | **`< 15 ms`** | `< 2 MB` |
| **Gio Native UI Active Frame** | 3D viewport blit + 2D strip charts + inspector (`FrameMetrics.TotalNs`) | **`< 4.0 ms`** (@ 240 Hz) | `< 64 allocs/frame`; `0` idle redraws |
| **Headless `swrast` PNG Render** | 1280×720 orthographic/isometric $C_p$ scene (pure Go) | **`< 150 ms`** | `< 12 MB/frame` |
| **MCP Closed-Loop MDAO Smoke** | Full 2-var AR + taper optimization + constraints + PNG render | **`< 10 s`** | `< 256 MB` peak RSS |

---

### 3.6 CI/CD Quality Gates, NixOS Flake Checks & Certification Dossier (`aperture-cli vv`)

All CI runs execute inside the pinned Nix devShell (`flake.nix`) guaranteeing identical Go 1.26+, Wayland/Vulkan headers, and font packages across developer machines and CI runners.

#### 3.6.1 Pipeline Tiers
1. **PR Fast Gate (`nix flake check`, target `< 3 min` — Mandatory Merge Blocker):**
   - `go vet ./...`, `staticcheck ./...`, `golangci-lint run`
   - `go test -race ./...` (all unit tests, Part I Code Verification `pkg/vv/verify/...`, MCP compliance & AI E2E smoke `pkg/vv/mcpsuite/...`, Blueprint/DFM gates `MFG-01..05`)
   - Headless visual regression suite (`pkg/vv/visual/...`) via `pkg/render/swrast` & `pkg/plot`
   - Core latency & zero-alloc 6-DOF budget gate (`pkg/vv/perf/...`)
2. **Nightly Full Validation & Fuzz Gate (target `< 25 min`):**
   - `go test -tags=vv_full ./pkg/vv/validate/...` (all Part II wind-tunnel, propulsion, and 4 Reference Aircraft validation suites + Roache 3-grid GCI convergence)
   - `go test -fuzz=. -fuzztime=60s ./pkg/vv/fuzz/...` across all 5 fuzz targets
   - L4 external CFD smoke check (ONERA M6 Euler/RANS via SU2 container)
3. **Release Certification Dossier (`aperture-cli vv report --out vv-dossier/`):**
   - Executes the complete Code Verification + Solution Validation + Visual + MCP + Blueprint/DFM + Performance suites and emits a signed **NASA-STD-7009B V&V Credibility Dossier** (`aperture.vv.report.v1`):
     - `vv-scorecard.json`: machine-readable pass/warn/fail matrix, measured vs reference values, GCI error bars, CAS level per subsystem, and `ProvenanceHash` of every run.
     - `vv-dossier.md` / `vv-dossier.pdf`: publication-ready engineering report embedded directly into every MIL-DTL-31000B TDP release bundle.
