# Aperture Master Plan — 05: 6-DOF Flight Dynamics, Stability, Fly-By-Wire FCS & Mission Analysis

> **Status:** Master Engineering Specification (Phase 0 Architecture)  
> **Module:** `github.com/cinderflaer/aperture` (Go 1.26+)  
> **Packages:** `pkg/flight/...`, `pkg/fcs/...`, `pkg/mission/...`, `pkg/sim/...`  
> **Aligned Contracts:** Architecture (`#11`/`#16`/`#22`), Aerodynamics (`#8`/`#17`), Propulsion/Mass/Structures (`doc 04`), Native UI (`#10`/`#15`), MCP (`#9`), V&V (`#13`/`#24`)

---

## 1. Architectural Overview & Package Hierarchy

Aperture's flight dynamics, control law, and performance engine operates as a deterministic, zero-allocation real-time kernel (100–400 Hz) that simultaneously runs headless batch sweeps at `> 1000x` real-time for Monte Carlo dispersion, mission time-marching, and MDAO optimization.

```text
pkg/
├── flight/
│   ├── eom/          # Rotating WGS-84 6-DOF rigid + flexible modal EOM, quaternion kinematics, integrators
│   ├── trim/         # Multi-dimensional LM/Newton nonlinear trim solver (cruise, climb, turn, sideslip, OEI/Vmc)
│   ├── linear/       # Central-diff & complex-step (A,B,C,D) linearization + dimensional derivative extraction
│   └── hq/           # Eigenmode decomposition, auto-classification, MIL-STD-1797A / FAR 25 / Cooper-Harper audit
├── fcs/
│   ├── graph/        # Modular block-diagram FCSGraph compiler (zero-alloc flat execution tape)
│   ├── laws/         # SAS/CAS, gain-scheduled PID, LQR/LQG (CARE Schur), NDI/INDI, control allocation
│   ├── protect/      # Envelope protections (alpha, Nz, bank/roll-rate, Vmo/Mmo, ARI)
│   └── freq/         # Broken-loop Bode, Nyquist, Nichols & MIL-DTL-9490E gain/phase/delay margins
├── mission/
│   ├── field/        # Takeoff, V1/VR/V2, Balanced Field Length (BFL), OEI climb gradient, landing rollout
│   ├── profile/      # Climb schedules, ceilings, Breguet & time-marching multi-segment missions, payload-range
│   └── em/           # Fighter Energy-Maneuverability: Ps(M,h,Nz) contours, turn-rate doghouse, corner velocity
└── sim/
    ├── runner/       # Real-time paced & headless batch 6-DOF runner, SimIsolationFlags, fault-injection scripts
    ├── telemetry/    # Lock-free SPSC TelemetryRing (UI) + columnar/Parquet/CSV/JSON/MAT recorder & replayer
    └── montecarlo/   # Deterministic parallel dispersion & sensitivity sweep orchestrator
```

### 1.1 Canonical State, Input & Sign Conventions (Locked to `#11` & `#13`)
- **Frames:** Body FRD ($+X$ forward, $+Y$ right, $+Z$ down), Earth NED ($+N, +E, +D$), ECEF / Geodetic LLA on WGS-84.
- **Angles & Rates:** $\alpha = \text{atan2}(w_a, u_a)$ (+nose up), $\beta = \arcsin(v_a / V_a)$ (+wind from right); body angular velocity $\boldsymbol{\omega} = [p, q, r]^T$ (+roll right, +pitch nose up, +yaw nose right).
- **Control Surface Signs (NASA/Roskam/Stevens-Lewis):** $\delta_e > 0$ TE down ($C_{m_{\delta_e}} < 0$), $\delta_a > 0$ right TE down / left TE up ($C_{l_{\delta_a}} < 0$), $\delta_r > 0$ TE left ($C_{n_{\delta_r}} < 0$), $\delta_f > 0$ flap TE down.
- **Canonical 12-State Linearization Ordering:**
  $$\mathbf{x} = \left[\,u,\ v,\ w,\ p,\ q,\ r,\ \phi,\ \theta,\ \psi,\ p_N,\ p_E,\ p_D\,\right]^T$$
  (Internally, 6-DOF integrates unit quaternion $\mathbf{q} = [q_w, q_x, q_y, q_z]^T$ and geodetic $(\text{lat}, \text{lon}, h)$ to avoid polar/pitch singularities; optional flexible modal states $[\eta_1, \dot{\eta}_1, \dots, \eta_{N_m}, \dot{\eta}_{N_m}]$ append cleanly after state 12.)
- **Hot-Path Performance Budget:** `< 50 µs` total per 6-DOF step (comprising `< 12 µs` `AeroDB.Lookup`, `< 1.5 µs` `EngineDeck.Evaluate`, `< 5 µs` `FCSGraph.Step`, `< 4 µs` actuators/gear/EOM, zero heap allocations).

---

## 2. 6-DOF Nonlinear Flight Dynamics Kernel (`pkg/flight/eom`)

### 2.1 Rotating WGS-84 Ellipsoidal Earth Equations of Motion

Uses exact WGS-84 geodetic constants ($a = 6{,}378{,}137.0\text{ m}$, $f = 1/298.257223563$, $e^2 = 2f - f^2$, $\Omega_E = 7.292115\times 10^{-5}\text{ rad/s}$, $GM = 3.986004418\times 10^{14}\text{ m}^3/\text{s}^2$) and Somigliana + $J_2$ altitude-dependent normal gravity $g(\phi_{\text{lat}}, h)$.

#### Force & Translational Dynamics (Body FRD)
Let $\mathbf{V}_b = [u, v, w]^T$ be Earth-relative velocity expressed in Body FRD, $\boldsymbol{\omega}_{b/i} = [p, q, r]^T$ be inertial body angular rate, and $\boldsymbol{\omega}_E = \mathbf{C}_{n\to b} [\Omega_E \cos\lambda,\ 0,\ -\Omega_E \sin\lambda]^T$ be Earth's rotation vector in Body FRD:
$$\dot{\mathbf{V}}_b = \frac{1}{m}\left(\mathbf{F}_{\text{aero}} + \mathbf{F}_{\text{prop}} + \mathbf{F}_{\text{gear}}\right) + \mathbf{g}_b(\lambda, h) - \boldsymbol{\omega}_{b/i} \times \mathbf{V}_b - \boldsymbol{\omega}_E \times \mathbf{V}_b$$
where $\mathbf{g}_b = \mathbf{C}_{n\to b}[0, 0, g(\lambda, h)]^T$ already absorbs Earth's steady centrifugal term per WGS-84 geodetic gravity, leaving exact Coriolis deflection $-2\boldsymbol{\omega}_E \times \mathbf{V}_b$ (split cleanly between $\boldsymbol{\omega}_{b/i} = \boldsymbol{\omega}_{b/e} + \boldsymbol{\omega}_E$).

- **Aerodynamic Force & Moment Transfer to Dynamic CG:**
  `AeroDB.Lookup` returns coefficients about fixed `MomentRef` ($\mathbf{r}_{\text{mrc}}$). 6-DOF transfers moments to instantaneous $\mathbf{r}_{cg}$:
  $$\mathbf{M}_{\text{aero},cg} = \mathbf{M}_{\text{aero,mrc}} + (\mathbf{r}_{\text{mrc,body}} - \mathbf{0}) \times \mathbf{F}_{\text{aero}}$$

#### Moment & Rotational Dynamics (Full 3x3 Inertia Tensor)
$$\dot{\boldsymbol{\omega}}_{b/i} = \mathbf{I}^{-1} \left[ \mathbf{M}_{\text{aero},cg} + \mathbf{M}_{\text{prop}} + \mathbf{M}_{\text{gear}} - \boldsymbol{\omega}_{b/i} \times \left(\mathbf{I}\boldsymbol{\omega}_{b/i} + \mathbf{h}_{\text{rot}}\right) - \dot{\mathbf{I}}\boldsymbol{\omega}_{b/i} \right]$$
All six inertia components ($I_{xx}, I_{yy}, I_{zz}, I_{xy}, I_{xz}, I_{yz}$) are retained to capture inertial roll-pitch-yaw cross-coupling in supersonic fighters and asymmetric store carriage.

#### Unit-Quaternion Attitude Kinematics (Zero Gimbal Lock)
Attitude of Body FRD relative to local NED is propagated via Hamilton unit quaternion $\mathbf{q} = [q_w, q_x, q_y, q_z]^T$ using body-relative-to-NED rate $\boldsymbol{\omega}_{b/n} = \boldsymbol{\omega}_{b/i} - \mathbf{C}_{n\to b}(\boldsymbol{\omega}_{e/i}^{\text{NED}} + \boldsymbol{\omega}_{n/e}^{\text{NED}})$:
$$\dot{\mathbf{q}} = \frac{1}{2}\begin{bmatrix} 0 & -p_{b/n} & -q_{b/n} & -r_{b/n} \\ p_{b/n} & 0 & r_{b/n} & -q_{b/n} \\ q_{b/n} & -r_{b/n} & 0 & p_{b/n} \\ r_{b/n} & q_{b/n} & -p_{b/n} & 0 \end{bmatrix}\mathbf{q} + k_q\left(1 - \|\mathbf{q}\|^2\right)\mathbf{q}$$
Followed by exact renormalization $\mathbf{q} \leftarrow \mathbf{q}/\|\mathbf{q}\|$ after every step, guaranteeing $|\|\mathbf{q}\| - 1| < 10^{-14}$ across vertical climbs, loops, and post-stall Herbst maneuvers.

#### Geodetic Navigation Kinematics
$$\dot{\lambda} = \frac{V_N}{R_M(\lambda) + h}, \qquad \dot{\mu} = \frac{V_E}{(R_N(\lambda) + h)\cos\lambda}, \qquad \dot{h} = -V_D$$
where $R_M = \frac{a(1-e^2)}{(1 - e^2\sin^2\lambda)^{3/2}}$ and $R_N = \frac{a}{\sqrt{1 - e^2\sin^2\lambda}}$ (with automatic flat-Earth NED fallback when `SimIsolationFlags.FlatEarth == true`).

#### Exact Wind, Shear & Stochastic Turbulence Coupling
Air-relative velocity and angular rate are computed from `pkg/atmo` steady wind + shear + Dryden/von Karman turbulence:
$$\mathbf{V}_{a,b} = \mathbf{V}_b - \mathbf{C}_{n\to b}\mathbf{V}_{\text{wind,NED}}, \qquad \boldsymbol{\omega}_{a,b} = \boldsymbol{\omega}_{b/i} - \boldsymbol{\omega}_{\text{gust},b}$$
$$\alpha = \text{atan2}(w_a, u_a), \qquad \beta = \arcsin\left(\text{clamp}\left(\frac{v_a}{V_a}, -1, 1\right)\right), \qquad \dot{\alpha} = \frac{u_a \dot{w}_a - w_a \dot{u}_a}{u_a^2 + w_a^2}$$

#### Optional Flexible Structural Modal Coupling
When enabled, appends $N_m \in [1, 6]$ generalized bending/torsion modes imported from `pkg/structures/aeroelastic`:
$$\ddot{\eta}_k + 2\zeta_k \omega_k \dot{\eta}_k + \omega_k^2 \eta_k = \frac{1}{M_{g,k}}\left(Q_{k,\text{aero}}(\mathbf{x}, \mathbf{u}, \boldsymbol{\eta}, \dot{\boldsymbol{\eta}}) + Q_{k,\text{inert}}\right)$$
Flexible twist/bending feeds back into incremental aerodynamic forces and into IMU sensor-station accelerations/rates ($\mathbf{a}_{\text{IMU}}, \boldsymbol{\omega}_{\text{IMU}}$) to test structural-coupling notch filters in `pkg/fcs`.

### 2.2 Pluggable Deterministic Integrators & V&V Isolation Flags

| Integrator | Order | Step Mode | Primary Use Case |
| :--- | :--- | :--- | :--- |
| `RK4` | 4th | Fixed $\Delta t$ (e.g. $2.5\text{–}10\text{ ms}$) | Real-time 100–400 Hz IDE, deterministic V&V, HIL/telemetry |
| `DOPRI54` | 5(4) | Adaptive (`RTol=1e-8, ATol=1e-10`) | Stiff landing gear contact, high-accuracy batch & trajectory V&V |
| `Symplectic` | 2nd/4th | Fixed $\Delta t$ | Long-horizon energy & angular-momentum conservation truth tests |

**V&V Isolation Flags (`#13`):** `SimIsolationFlags{DisableAero, DisablePropulsion, DisableGravity, DisableEarthRotation, FlatEarth, FixedMass}` allow `pkg/vv` to verify exact torque-free rigid-body conservation ($\Delta E/E < 10^{-10}$, $\Delta \|\mathbf{L}\|/\|\mathbf{L}\| < 10^{-10}$), exact Coriolis deflection, and exact analytical Lanchester phugoid periods without ad-hoc test harnesses.

---

## 3. Nonlinear Trim, Linearization & Flying Qualities (`pkg/flight/trim`, `linear`, `hq`)

### 3.1 Nonlinear Multi-Dimensional Trim Solver (`pkg/flight/trim`)

Solves for the steady-state trim vector $\mathbf{z}^*$ minimizing the weighted residual $\|\mathbf{W}\mathbf{f}_{\text{trim}}(\mathbf{z})\|_2^2$ via **damped Levenberg-Marquardt** with box constraints (actuator/throttle bounds) and automatic multistart fallback:

| Trim Mode | Free Variables $\mathbf{z}$ | Enforced Residual Equations $\mathbf{f}_{\text{trim}} = \mathbf{0}$ |
| :--- | :--- | :--- |
| `TrimLevelCruise` | $[\alpha, \beta, \delta_e, \delta_a, \delta_r, \text{PLA}]$ | $[\dot{u}, \dot{v}, \dot{w}, \dot{p}, \dot{q}, \dot{r}] = \mathbf{0}$ with $\theta = \alpha, \phi = 0, \beta = 0$ |
| `TrimClimbDescent` | $[\alpha, \delta_e, \text{PLA}]$ (or $[\alpha, \delta_e, \gamma]$ at fixed PLA) | Longitudinal force/moment balance + kinematic $\sin\gamma = \cos\alpha\sin\theta - \sin\alpha\cos\theta$ |
| `TrimSteadyTurn` | $[\alpha, \theta, \phi, \delta_e, \delta_a, \delta_r, \text{PLA}]$ | Coordinated turn ($\beta = 0$, $\dot{\psi} = \frac{g\tan\phi}{V}$ or target $n_z = 1/\cos\phi$) with $[p,q,r] = \dot{\psi}[-\sin\theta, \sin\phi\cos\theta, \cos\phi\cos\theta]$ |
| `TrimSteadySideslip` | $[\alpha, \phi, \delta_e, \delta_a, \delta_r, \text{PLA}]$ | Specified $\beta \ne 0$, zero turn rate $\dot{\psi} = 0$ (de-crabbed crosswind approach) |
| `TrimOEI` / `SolveVmc` | $[\alpha, \beta, \phi, \delta_e, \delta_a, \delta_r]$ | Critical engine failed (`PLA_crit = 0`, windmilling drag), remaining engines at max takeoff thrust, $|\phi| \le 5^\circ$ (FAR 25.149); outer bisection finds minimum airspeed $V_{MC}$ where $|\delta_r| = \delta_{r,\max}$ or $|\delta_a| = \delta_{a,\max}$ |

Returns `TrimResult` + `TrimDiagnostics{Converged, Iterations, ResidualNorm, CondEst, ElapsedNs, SaturatedControls}`.

### 3.2 Jacobian Linearization (`pkg/flight/linear`)

Computes the continuous-time LTI state-space matrices $(\mathbf{A}, \mathbf{B}, \mathbf{C}, \mathbf{D})$ at any trimmed or instantaneous state $(\mathbf{x}_0, \mathbf{u}_0)$:
$$\delta\dot{\mathbf{x}} = \mathbf{A}\,\delta\mathbf{x} + \mathbf{B}\,\delta\mathbf{u}, \qquad \delta\mathbf{y} = \mathbf{C}\,\delta\mathbf{x} + \mathbf{D}\,\delta\mathbf{u}$$
- **Differentiation Backends:**
  1. **Adaptive Central Difference ($\mathcal{O}(h^2)$) / Richardson Extrapolation ($\mathcal{O}(h^4)$):** Default for full table-driven `AeroDB` + `EngineDeck` models, with per-state optimal step sizes ($h_V = 10^{-3} V$, $h_{\text{angle}} = 10^{-4}\text{ rad}$, $h_{\text{rate}} = 10^{-4}\text{ rad/s}$).
  2. **Complex-Step Differentiation:** $\frac{\partial f}{\partial x_j} = \frac{\text{Im}[f(x + i h e_j)]}{h}$ ($h = 10^{-30}$) for analytic polynomial/surrogate aero models, achieving machine-precision ($\sim 10^{-15}$) Jacobians with zero subtractive cancellation.
- **Automatic Decoupling & Stability Derivatives:** Extracts the full 12-state coupled model, the 4-state longitudinal subsystem $[u, w, q, \theta]$, the 4-state lateral-directional subsystem $[v, p, r, \phi]$, and the complete table of dimensional & nondimensional stability and control derivatives ($X_u, Z_w, M_\alpha, M_q, M_{\dot{\alpha}}, Y_\beta, L_\beta, N_\beta, L_p, L_r, N_p, N_r, C_{m_\alpha}, \text{Static Margin } K_n = -\frac{C_{m_\alpha}}{C_{L_\alpha}}$, Maneuver Point, Neutral Point $x_{np}$).

### 3.3 Eigenmode Decomposition & MIL-STD-1797A / FAR 25 Flying Qualities (`pkg/flight/hq`)

1. **Eigen-Analysis:** Pure-Go real Francis QR/Schur eigensolver computes all eigenvalues $\lambda_k = \sigma_k \pm j\omega_{d,k}$, right/left eigenvectors $\mathbf{v}_k, \mathbf{w}_k$, and dimensionless **participation factors** $P_{ik} = |w_{ik} v_{ik}| / \sum_m |w_{mk} v_{mk}|$.
2. **Automatic Mode Classification:**
   - **Short Period:** Longitudinal complex pair (or two real roots for RSS fighters!) dominated by $(w/\alpha, q)$, high $\omega_n$.
   - **Phugoid:** Longitudinal complex pair dominated by $(u, \theta)$, low $\omega_n \approx \sqrt{2}g/V$.
   - **Dutch Roll:** Lateral-directional complex pair dominated by $(v/\beta, r, p)$.
   - **Roll Subsidence:** Fast real lateral root dominated by $p$ ($\tau_R = -1/\sigma$).
   - **Spiral:** Slow real lateral root dominated by $(\phi, r)$ ($T_2 = \ln 2 / \sigma$ if unstable).
3. **Automated Flying Qualities Compliance (`HQReport`):**
   - Evaluates **MIL-STD-1797A / MIL-F-8785C** across Aircraft Class (`I` light, `II` medium, `III` heavy transport, `IV` high-maneuverability fighter) and Flight Phase Category (`Cat A` combat/precision, `Cat B` cruise/climb, `Cat C` takeoff/landing):
     - **Short Period:** Control Anticipation Parameter $\text{CAP} = \frac{\omega_{n,\text{sp}}^2}{(n/\alpha)}$ where $n/\alpha \approx \frac{\bar{q} S C_{L_\alpha}}{W}$, damping $\zeta_{\text{sp}}$, and MIL-STD-1797A Level 1 / Level 2 / Level 3 boundaries.
     - **High-Order FBW Aircraft (LOES + Bandwidth):** Fits a Low-Order Equivalent System $\frac{q(s)}{\delta_{\text{stick}}(s)} = \frac{K_\theta (s + 1/T_{\theta 2}) e^{-\tau_\theta s}}{s^2 + 2\zeta_{\text{sp}}\omega_{\text{sp}} s + \omega_{\text{sp}}^2}$ minimizing weighted Bode magnitude/phase mismatch, plus exact **Bandwidth ($\omega_{\text{BW}}$) & Phase Delay ($\tau_p$)** and **Gibson Dropback** criteria.
     - **Phugoid:** $\zeta_p \ge 0.04$ (Level 1), $\ge 0$ (Level 2), $T_2 \ge 55\text{ s}$ (Level 3).
     - **Dutch Roll:** $\zeta_d, \omega_{nd}, \zeta_d \omega_{nd}$ thresholds per Class/Category.
     - **Roll & Spiral:** $\tau_R \le 1.0\text{–}1.4\text{ s}$ (Level 1), Spiral $T_2 \ge 12\text{–}20\text{ s}$ (Level 1).
     - **FAR Part 25:** Static longitudinal stability ($dF_s/dV$), phugoid/short-period positive damping, Dutch roll damping, and spiral divergence checks.
   - Maps all metrics to an overall **Cooper-Harper Rating (CHR) Level 1 (1–3), Level 2 (4–6), Level 3 (7–9), or Uncontrollable (10)** with actionable engineering diagnostics (e.g., *"Dutch Roll $\zeta_d = 0.04 < 0.08$ (Level 2): increase vertical tail volume $V_v$ or add yaw damper $K_r$"*).

---

## 4. Fly-By-Wire (FBW) Control Law IDE & FCS (`pkg/fcs`)

### 4.1 Modular Block-Diagram Engine (`pkg/fcs/graph`)

`FCSGraph` is a typed, serializable control-law DAG/feedback-graph shared directly with `internal/ui` (interactive Simulink-style block editor) and `pkg/mcp` (`fcs_configure_laws`):

- **Supported Primitive Blocks:** `InputPort`, `OutputPort`, `Constant`, `Sum`, `Product`, `Gain`, `GainSchedule1D` (vs $\bar{q}$, $M$, or $\alpha$), `GainSchedule2D` (vs $(M, \bar{q})$), `Integrator` (trapezoidal/RK4 with clamping & back-calculation anti-windup), `Derivative` (filtered $\frac{s}{\tau s + 1}$), `FirstOrderLag`, `Washout` ($\frac{s}{s + \omega_w}$), `LeadLag`, `NotchFilter` ($\frac{s^2 + 2\zeta_z \omega_n s + \omega_n^2}{s^2 + 2\zeta_p \omega_n s + \omega_n^2}$), `StateSpace` (arbitrary $A,B,C,D$), `RateLimiter`, `Saturation`, `Deadband`, `Switch`, `ControlAllocator`.
- **Zero-Alloc Compilation:** `Compile(graph *FCSGraph) (*CompiledFCS, error)` validates algebraic loops (rejecting feedthrough cycles without a unit-delay/integrator), topologically sorts nodes, packs parameters into contiguous float64 slices, and executes `Step(in *SensorBus, cmd *PilotBus, out *ActuatorCmds, dt float64)` in `< 5 µs` with zero heap allocations.

### 4.2 Control Law Architectures (`pkg/fcs/laws`)

1. **Classical SAS & CAS:** Pitch/roll/yaw rate dampers with washout filters (preserving steady turn coordination), $C^*$ / $N_z$-command longitudinal CAS, $p$-command roll CAS, and $\beta$-command / Aileron-Rudder Interconnect (ARI) lateral CAS.
2. **Gain-Scheduled PID:** Automated schedule generation across $(M, h)$ grid points targeting constant closed-loop $\omega_n, \zeta$ across the flight envelope.
3. **Optimal LQR / LQG Synthesis:** Pure-Go **Continuous Algebraic Riccati Equation (CARE)** solver using Hamiltonian Schur decomposition:
   $$A^T P + P A - P B R^{-1} B^T P + Q = 0, \qquad K = R^{-1} B^T P$$
   plus dual Kalman-filter observer synthesis ($L = P_f C^T R_v^{-1}$) and integral-action LQI tracking augmentation.
4. **Nonlinear Dynamic Inversion (NDI) & Incremental NDI (INDI):**
   - Designed specifically for relaxed-static-stability (RSS) fighters (e.g., F-16 with negative static margin) and post-stall thrust-vectoring aircraft.
   - **Inner Rate Loop (NDI):** Computes desired angular acceleration $\dot{\boldsymbol{\omega}}_{\text{des}} = \mathbf{K}_\omega (\boldsymbol{\omega}_{\text{cmd}} - \boldsymbol{\omega})$ and inverts the rotational dynamics:
     $$\mathbf{u}_{\text{cmd}} = \mathbf{B}_{\text{eff}}(\mathbf{x})^+ \left[ \mathbf{I}\dot{\boldsymbol{\omega}}_{\text{des}} + \boldsymbol{\omega} \times \mathbf{I}\boldsymbol{\omega} - \mathbf{M}_{\text{bare}}(\mathbf{x}) \right]$$
   - **INDI Variant:** Uses measured/filtered angular acceleration $\dot{\boldsymbol{\omega}}_0$ and current surface positions $\mathbf{u}_0$ to compute incremental surface commands $\Delta \mathbf{u} = \mathbf{B}_{\text{eff}}^+ \mathbf{I}(\dot{\boldsymbol{\omega}}_{\text{des}} - \dot{\boldsymbol{\omega}}_0)$, eliminating sensitivity to bare-airframe $C_m(\alpha)$ modeling errors.
   - **Weighted Control Allocation:** Supports Moore-Penrose weighted pseudo-inverse, daisy-chaining (aerodynamic surfaces first, TVC engaged at low $\bar{q}$ / high $\alpha$), and active-set QP allocation respecting position & rate limits.

### 4.3 Envelope Protections (`pkg/fcs/protect`)
- **$\alpha$-Limiter:** Blends $N_z$-command into $\alpha$-command above $\alpha_{\text{blend}}$ with hard ceiling $\alpha_{\max}(M)$ (e.g., $25^\circ$ on F-16).
- **$N_z$-Limiter:** Enforces symmetric $[n_{\min}, n_{\max}]$ and rolling-pullout asymmetric limits ($\frac{2}{3}n_{\max}$) pulled automatically from `pkg/structures` V-n envelope.
- **Roll-Rate / Bank Protection & Overspeed Protection:** Limits $p_{\max}(M, \alpha)$ to prevent inertial roll-coupling departure; applies pitch-up bias above $V_{MO}/M_{MO}$.

### 4.4 Frequency-Domain Stability Margins (`pkg/fcs/freq`)
Linearizes the coupled open-loop system (Airframe + Actuators + Sensors + FCS) and breaks each control loop (pitch, roll, yaw, thrust) at the actuator input to compute $L(j\omega) = -C(j\omega I - A)^{-1} B$ over a log-spaced frequency grid $\omega \in [10^{-2}, 10^3]\text{ rad/s}$:
- Outputs `BodeSweep` (magnitude dB, phase deg), **Nyquist** contour, and **Nichols** chart data for `internal/ui` and `pkg/plot`.
- Automatically extracts **Gain Margin (dB)**, **Phase Margin (deg)**, **Delay Margin ($\tau_m = \text{PM}/\omega_{gc}$)**, and checks **MIL-DTL-9490E / SAE AS94900** compliance ($\text{GM} \ge 6\text{ dB}$, $\text{PM} \ge 45^\circ$ for nominal flight; $\ge 3\text{ dB} / 30^\circ$ for degraded modes).

---

## 5. Mission, Performance & Combat Maneuverability (`pkg/mission`)

### 5.1 Takeoff, Balanced Field Length & Landing (`pkg/mission/field`)
- **Takeoff Simulation:** Time-marches ground roll with `pkg/systems` tire friction & oleo struts, rotates at $V_R$ to $\alpha_{\text{rot}}$, lifts off at $V_{\text{LOF}}$, and climbs to screen height ($10.7\text{ m}$ FAR 25 / $15.2\text{ m}$ FAR 23/MIL) at $V_2 \ge 1.13 V_{S1g}$.
- **Balanced Field Length (BFL) & $V_1$:** Iteratively finds decision speed $V_1$ where **Accelerate-Stop Distance** (critical engine fails at $V_1$, 2-second recognition delay, max antiskid braking + spoilers) equals **Accelerate-Go Distance** (critical engine fails at $V_1$, continued takeoff to $10.7\text{ m}$ screen height on remaining engines). Verifies FAR 25.121 second-segment OEI climb gradient ($\ge 2.4\%$ twin, $2.7\%$ tri, $3.0\%$ quad).
- **Landing Distance:** $3^\circ$ approach at $V_{\text{ref}} = 1.23 V_{S0}$ over $15.2\text{ m}$ threshold, flare, touchdown, and antiskid + thrust-reverser rollout across dry/wet/icy runway surfaces.

### 5.2 Climb Schedules, Ceilings & Multi-Segment Missions (`pkg/mission/profile`)
- **Climb & Ceiling:** Computes optimal $V_Y$ (max rate of climb), $V_X$ (max climb angle), and **Rutowski minimum-time-to-climb** energy-height ($h_e = h + V^2/2g$) trajectory maximizing $P_s(M, h)$ along constant-$h_e$ contours; locates service ceiling ($\text{ROC} = 0.508\text{ m/s}$ civil / $2.54\text{ m/s}$ combat) and absolute ceiling ($\text{ROC} = 0$).
- **Multi-Segment Mission Analyzer:** Supports both rapid **Breguet** sizing and **high-fidelity time-marching trimmed missions** (evaluating `TrimLevelCruise`/`TrimClimbDescent` + `EngineDeck` fuel burn + dynamic CG/mass updates at every step) across arbitrary segment sequences (`Warmup`, `Takeoff`, `Climb`, `Cruise`, `Supercruise`, `Dash`, `CombatTurn`, `Loiter`, `PayloadDrop`, `Descent`, `Divert`, `Reserve`, `Landing`).
- **Payload-Range Diagram:** Automatically computes the 3 corner points (Point A: Max Payload + fuel to MTOW; Point B: Max Fuel + reduced payload to MTOW; Point C: Zero Payload Ferry Range) plus fuel-burn & time profiles.

### 5.3 Fighter Energy-Maneuverability (E-M) Analyzer (`pkg/mission/em`)
- **Specific Excess Power $P_s$ Contours:** Evaluates trimmed drag $D(M, h, n_z)$ and installed thrust $T(M, h, \text{PLA})$ over a dense $(M, h)$ grid at $n_z \in \{1, 3, 5, 7, 9\}$ for both Military and Max Afterburner power:
  $$P_s(M, h, n_z) = \frac{\left(T_{\text{inst}}(M, h, \text{PLA}) - D_{\text{trim}}(M, h, n_z)\right) V}{m g}$$
  Outputs the exact 1-g flight envelope ($P_s = 0$ contour), $P_s$ contour grids, level acceleration time (e.g., $M\ 0.8 \to M\ 1.6$ at $11\text{ km}$), and supercruise envelope ($P_s \ge 0$ at $M > 1.0$, Mil power).
- **Turn-Rate Doghouse Plot:** At specified altitude $h$ and combat weight $m$, sweeps Mach $M$ to compute:
  - **Instantaneous Turn Rate:** $\dot{\psi}_{\text{inst}} = \frac{g\sqrt{n_{\text{inst}}^2 - 1}}{V}$ where $n_{\text{inst}} = \min\left(n_{\max,\text{struct}},\ \frac{\bar{q} S C_{L,\max}(M)}{m g}\right)$.
  - **Sustained Turn Rate:** Solves $P_s(M, h, n_{\text{sust}}) = 0$ for $n_{\text{sust}}$ (capped by $n_{\text{inst}}$), yielding $\dot{\psi}_{\text{sust}} = \frac{g\sqrt{n_{\text{sust}}^2 - 1}}{V}$.
  - **Turn Radius** $R = V/\dot{\psi}$ isolines and exact **Corner Velocity** $V_{\text{corner}}$ (peak $\dot{\psi}_{\text{inst}}$ where aerodynamic $C_{L,\max}$ limit intersects structural $n_{\max}$ limit).

---

## 6. Simulation Runner, Monte Carlo & Telemetry (`pkg/sim`)

- **Lock-Free SPSC Telemetry Ring (`pkg/sim/telemetry`):** Zero-lock single-producer / single-consumer ring buffer (`TelemetryRing`) streaming `TelemetryFrame` snapshots from the 6-DOF goroutine to `internal/ui` without ever blocking Gio's `FrameEvent` (`< 4 ms` frame budget).
- **Flight Test Recorder & Replayer:** Records every channel at full simulation rate into `aperture.telemetry.v1` columnar binary, with lossless exporters to **Apache Parquet**, **CSV**, **canonical JSON**, and **MATLAB `.mat`** (`#24`). Supports deterministic timeline scrubbing and 3D attitude/surface replay in the IDE.
- **Monte Carlo & Fault-Injection Suite (`pkg/sim/montecarlo`, `pkg/sim/runner`):**
  - Parallel goroutine worker pool cloning `PropulsionModel`, `AeroDB` (immutable/read-only), `FCS`, and `MassModel` per trial with deterministic per-trial seeds (`SplitMix64(baseSeed, trialIdx)`).
  - Samples parameter dispersions (aero $\Delta C_{m_\alpha}, \Delta C_D$, CG shift $\Delta x_{cg}$, thrust scale, wind/turbulence, actuator lag) via Sobol/LHS and evaluates automated pass/fail flight-test assertions (departure, max $N_z$, overshoot, runway excursion).
  - Scripted maneuver & fault-injection DSL: `Step`, `Doublet`, `3-2-1-1`, `FrequencySweep`, `WindUpTurn`, `EngineFailure(t, idx)`, `ActuatorJam(t, slot, angle)`, `StoreJettison(t, storeID)`.

---

## 7. Key Go Interfaces, Data Structures & V&V Checkpoints

```go
package flight

import (
    "context"
    "github.com/cinderflaer/aperture/pkg/math3d"
    "github.com/cinderflaer/aperture/pkg/model"
)

// SimIsolationFlags allows pkg/vv to isolate physics terms for exact truth tests (#13).
type SimIsolationFlags struct {
    DisableAero          bool `json:"disable_aero"`
    DisablePropulsion    bool `json:"disable_propulsion"`
    DisableGravity       bool `json:"disable_gravity"`
    DisableEarthRotation bool `json:"disable_earth_rotation"`
    FlatEarth            bool `json:"flat_earth"`
    FixedMass            bool `json:"fixed_mass"`
}

// State6DOF is the canonical rigid + optional flexible 6-DOF state vector.
type State6DOF struct {
    TimeS     float64     // Simulation time [s]
    LatRad    float64     // Geodetic latitude [rad] (or pN in FlatEarth)
    LonRad    float64     // Geodetic longitude [rad] (or pE in FlatEarth)
    AltM      float64     // Geodetic altitude [m] (or -pD in FlatEarth)
    VelBody   math3d.Vec3 // [u, v, w] Earth-relative velocity in Body FRD [m/s]
    OmegaBody math3d.Vec3 // [p, q, r] Inertial angular rate in Body FRD [rad/s]
    Quat      math3d.Quat // Unit quaternion [W, X, Y, Z] Body -> NED
    ModalQ    []float64   // Optional flexible modal coordinates eta_k
    ModalQDot []float64   // Optional flexible modal velocities etaDot_k
}

// LinearModel holds the linearized LTI matrices and full stability/control derivative tables.
type LinearModel struct {
    StateNames  []string          `json:"state_names"`  // Canonical 12-state ordering
    InputNames  []string          `json:"input_names"`
    OutputNames []string          `json:"output_names"`
    A, B, C, D  [][]float64       `json:"-"`            // Row-major dense matrices (exported in full JSON/MAT)
    Derivatives map[string]float64 `json:"derivatives"` // Dimensional & nondim (CLa, Cma, Cnb, Mq, Lp, ...)
    StaticMargin float64          `json:"static_margin"`
    NeutralPoint float64          `json:"neutral_point_mac"`
    Provenance  model.Provenance  `json:"provenance"`
}

// TelemetryFrame is the fixed-size, zero-pointer struct pushed through TelemetryRing to internal/ui (#10).
type TelemetryFrame struct {
    TimeS     float64
    Quat      math3d.Quat
    PosLLA    math3d.Vec3 // [lat_rad, lon_rad, alt_m]
    VelNED    math3d.Vec3 // [vN, vE, vD] m/s
    Vtas, Vcas, Mach float64
    Alpha, Beta      float64 // [rad]
    Nx, Ny, Nz       float64 // Body load factors [g]
    P, Q, R          float64 // [rad/s]
    Controls  [16]float64    // Canonical ControlSlot deflections [rad]
    ThrustN   float64
    FuelFlow  float64        // [kg/s]
    MassKg    float64
    CGPctMAC  float64
    Flags     uint32         // Stall/buffet/limiter/gear-WOW/warning bitmask
}
```

### 7.1 Maximum Engineering Data Depth (`#24`)
Every analysis in `pkg/flight`, `pkg/fcs`, `pkg/mission`, and `pkg/sim` persists full raw datasets:
- Complete `(A, B, C, D)` matrices, eigenvectors, participation matrices, and full dimensional/nondimensional stability & control derivative tables across the entire `(M, h, alpha, beta)` flight envelope.
- Full Bode/Nyquist/Nichols frequency-response arrays, LOES fit residuals, and MIL-STD-1797A / FAR 25 / MIL-DTL-9490E compliance dossiers.
- Full time-marching mission logs, complete `Ps(M, h, Nz)` 3D grids, doghouse curves, and per-trial Monte Carlo telemetry + statistics — all exportable to columnar binary/Parquet, CSV, JSON, and MATLAB `.mat`.

### 7.2 V&V Checkpoints (Aligned with `pkg/vv` & `#7`)
1. **Analytical 6-DOF Truth Tests:**
   - Torque-free asymmetric rigid body (Poinsot polhode): kinetic energy $T$ and $\|\mathbf{L}\|$ conserved within `< 10^{-10}` over 100 s (`Symplectic` / `DOPRI54`).
   - Quaternion norm drift $|\|\mathbf{q}\| - 1| < 10^{-14}$ through vertical $\theta = \pm 90^\circ$ loops.
   - WGS-84 gravity & Coriolis east-deflection of a free-falling body matches analytical $\Delta E = \frac{1}{3}\Omega_E g t^3 \cos\lambda$ within `< 10^{-5}`.
   - Analytical Lanchester phugoid period $T_p = \frac{\pi \sqrt{2} V}{g}$ matches linearized phugoid eigenvalue within `< 1%` in zero-drag incompressible limit.
2. **Full-Aircraft Reference Benchmarks (`pkg/refdata`):**
   - **Ref-1 (Cessna 172 / Navion — Roskam/Nelson):** Trim, Short Period, Phugoid, Dutch Roll, Roll, Spiral eigenvalues within `< 3%`.
   - **Ref-2 (Boeing 747-100 — Heffley / NASA CR-2144):** Full longitudinal & lateral-directional eigenmodes at $M=0.80, h=40{,}000\text{ ft}$ within `< 2%`.
   - **Ref-3 (F-16 — NASA TP-1538 Nguyen et al.):** Relaxed static stability open-loop unstable pitch root, closed-loop FBW/NDI MIL-STD-1797A Level 1 stabilization, high-$\alpha$ limiter, and $P_s$ / turn-rate doghouse envelope match within `< 5%`.
   - **Ref-4 (HALE UAV):** Coupled flexible first-bending mode interaction and low-speed gust response.
3. **Real-Time & Batch Performance Gates:** Single 6-DOF step `< 50 µs` (0 heap allocs/step); 100-second headless cruise batch `< 100 ms` (`> 1000x` real-time); nonlinear trim `< 15 ms`; full 12-state linearization + eigenmodes + MIL-STD-1797A audit `< 25 ms`.
