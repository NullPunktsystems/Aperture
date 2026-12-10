# Aperture Master Plan — 04: Propulsion, Mass Properties, Structures & Aircraft Subsystems

> **Status:** Master Engineering Specification (Phase 0 Architecture)  
> **Module:** `github.com/cinderflaer/aperture` (Go 1.26+)  
> **Packages:** `pkg/prop/...`, `pkg/mass/...`, `pkg/structures/...`, `pkg/systems/...`  
> **Aligned Contracts:** Architecture (`#11`/`#16`/`#22`), Aerodynamics (`#8`/`#17`), Native UI (`#10`/`#15`), MCP (`#9`), V&V (`#13`), Manufacturing/TDP (`#23`/`#24`)

---

## 1. Architectural Overview & Cross-Package Contracts

All propulsion, mass/inertia, structural loads, aeroelastic screening, and aircraft subsystem engines in Aperture adhere to four non-negotiable invariants:

1. **SI Units Everywhere:** All internal computation uses strict SI (`m`, `kg`, `s`, `rad`, `K`, `Pa`, `N`, `N·m`, `W`, `J`, `kg/s`). Display conversions (`lbf`, `kt`, `ft`, `slug·ft²`, `lbm/(hr·lbf)`, `psi`) occur exclusively at UI (`internal/ui`), CLI (`cmd/aperture-cli`), and MCP (`pkg/mcp`) serialization boundaries via `pkg/units`.
2. **Canonical Coordinate Frames (per `pkg/coord`):**
   - **CAD Frame (`CAD`):** $+X$ aft (Fuselage Station / FS), $+Y$ right (Buttline / BL), $+Z$ up (Waterline / WL). All component geometry, fuel tank meshes, engine nozzle/inlet coordinates, and mass items are stored in `CAD`.
   - **Body Frame (`Body` FRD):** $+X$ forward, $+Y$ right, $+Z$ down, origin at instantaneous aircraft CG $\mathbf{r}_{cg}$:
     $$X_b = X_{\text{ref}} - X_{\text{cad}}, \qquad Y_b = Y_{\text{cad}} - Y_{\text{ref}}, \qquad Z_b = Z_{\text{ref}} - Z_{\text{cad}}$$
3. **Hot-Path vs. Cold-Path Separation:**
   - **Cold Path (Design & Analysis):** Brayton cycle deck generation, BEMT propeller sweeps, Class I/II weight estimation, V-n envelope generation, spanload integration, wingbox sizing, and $p$-$k$ flutter screening. Accepts `context.Context` and `...RunOption` (progress callbacks, cancellation, deterministic `Seed uint64`) and attaches a content-addressed `Provenance` record.
   - **Hot Path (6-DOF Real-Time / Batch Simulation):** Zero-allocation pointer-out evaluation (`Evaluate(in *Query, out *State)`) meeting the `< 50 µs` total 6-DOF step budget.
4. **Zero Global Mutable State & Determinism:** All solvers, lookup tables, and subsystem integrators own their state explicitly; identical `(RevisionID, Config, AtmoConfig, Seed)` yields bit-reproducible outputs across Linux/macOS/Windows.

### 1.1 Package Hierarchy

```text
pkg/
├── prop/
│   ├── thermo/       # Real-gas variable-gamma(T, f) NASA 7-coeff thermodynamics
│   ├── inlet/        # Subsonic, MIL-E-5008B, oblique+normal shock supersonic inlets
│   ├── nozzle/       # Convergent, C-D variable-area, 2D/3D thrust vectoring (TVC)
│   ├── brayton/      # 1D station 0..9 on-design & off-design cycle solver (TJ/TF/TP)
│   ├── bemt/         # Piston engine + Ning-formulation BEMT propeller solver
│   ├── electric/     # 2-RC Thevenin battery, PMSM motor/inverter, hybrid-electric
│   ├── rocket/       # Liquid bipropellant & solid grain rocket propulsion
│   └── deck/         # Precomputed (M, h, PLA) installed tables + spool dynamics
├── mass/
│   ├── weight/       # Class I/II regressions (Raymer/Roskam/Torenbeek/Nicolai) + user items
│   ├── inertia/      # Parallel-axis composite mass, 3D CG, full 3x3 inertia tensor
│   └── fuel/         # Multi-tank wetted-volume CG, burn sequencing, slosh, CG envelope
├── structures/
│   ├── loads/        # FAR 23/25 & MIL-A-8861 V-n envelope, gusts, V(y)/M(y)/T(y) integration
│   ├── wingbox/      # Multi-cell wingbox/fuselage beam sizing, CLT composites, buckling, MoS
│   ├── fasteners/    # Rivet/Hi-Lok/NAS shear/bearing sizing, 2D/4D edge-distance, grip stack-up
│   └── aeroelastic/  # Static divergence q_D, control reversal q_R, 2-DOF & modal p-k flutter
└── systems/          # Actuators (lag/rate/blowdown), hyd/elec/fuel/ECS budgets, landing gear
```

---

## 2. Propulsion Cycle-Deck Engine (`pkg/prop`)

### 2.1 Variable-$\gamma(T, f)$ Real-Gas Thermodynamics (`pkg/prop/thermo`)

Constant-$\gamma$ ideal gas assumptions produce 5–12% thrust and TSFC errors in high-OPR civil turbofans and afterburning fighter engines ($T_{t4} \approx 1600\text{–}2100\text{ K}$, $T_{t7} \approx 2000\text{–}2300\text{ K}$). Aperture uses NASA Glenn 7-coefficient polynomial fits (McBride et al., NASA TP-2002-211556) for dry air and stoichiometric hydrocarbon/hydrogen combustion products across $200\text{ K} \le T \le 3000\text{ K}$ (two temperature bands: $[200, 1000]\text{ K}$ and $[1000, 3000]\text{ K}$).

For a gas mixture with fuel-air mass ratio $f = \dot{m}_f / \dot{m}_a$:
$$c_p(T, f) = \frac{c_{p,\text{air}}(T) + f \cdot c_{p,\text{prod}}(T)}{1 + f}, \qquad h(T, f) = \frac{h_{\text{air}}(T) + f \cdot h_{\text{prod}}(T)}{1 + f}$$
$$s^\circ(T, f) = \frac{s^\circ_{\text{air}}(T) + f \cdot s^\circ_{\text{prod}}(T)}{1 + f}, \qquad R(f) = \frac{R_{\text{air}} + f \cdot R_{\text{prod}}}{1 + f}, \qquad \gamma(T, f) = \frac{c_p(T, f)}{c_p(T, f) - R(f)}$$

#### Exact Isentropic & Polytropic Transformations
- **Isentropic compression/expansion** from $(T_1, P_1)$ to $P_2$:
  $$s^\circ(T_{2s}, f) = s^\circ(T_1, f) + R(f) \ln\left(\frac{P_2}{P_1}\right)$$
  Solved to $|T_{2s}^{(k+1)} - T_{2s}^{(k)}| < 10^{-8}\text{ K}$ via 3–5 Newton iterations using $\frac{ds^\circ}{dT} = \frac{c_p(T,f)}{T}$.
- **Actual enthalpy via component efficiency:**
  - Compressor/Fan: $h_2 = h_1 + \frac{h(T_{2s}, f) - h_1}{\eta_c}$ (or polytropic $e_c$ integrated via $\Delta s^\circ = \frac{R}{e_c}\ln\pi_c$).
  - Turbine: $h_2 = h_1 - \eta_t\left(h_1 - h(T_{2s}, f)\right)$ (or polytropic $e_t$ via $\Delta s^\circ = e_t R \ln\pi_t$).
  - Temperature $T_2$ inverted from $h(T_2, f) = h_2$ via Newton iteration with $\frac{dh}{dT} = c_p(T,f)$.
- **Stagnation-Static Relations:** Given $(T_t, P_t, M, f)$, solve $h(T_s, f) + \frac{1}{2} M^2 \gamma(T_s, f) R(f) T_s = h(T_t, f)$ and $P_s = P_t \exp\left(\frac{s^\circ(T_s, f) - s^\circ(T_t, f)}{R(f)}\right)$.
- **Supported Fuels:** `JetA` ($h_{PR} = 42.8\text{ MJ/kg}$, $f_{\text{st}} = 0.0680$), `JP8`, `AvGas100LL` ($43.5\text{ MJ/kg}$), `LH2` ($120.0\text{ MJ/kg}$), `LCH4` ($50.0\text{ MJ/kg}$), `RP1` ($43.0\text{ MJ/kg}$), and user-defined fuels.

### 2.2 Station-by-Station 1D Brayton Cycle Solver (`pkg/prop/brayton`)

Aperture adopts canonical SAE ARP755A station numbering so every engine run exposes an inspectable station table for both UI schematics and V&V checkpoints (`#13`):

| Station | Description | Applies To |
| :--- | :--- | :--- |
| `0` | Freestream ambient ($T_0, P_0, M_0$) | All air-breathing |
| `1` | Inlet highlight / capture plane | All air-breathing |
| `2` | Fan / LPC face | All turbine engines |
| `2.5` | LPC exit / HPC inlet | Two-spool turbofan/turbojet |
| `3` | HPC exit / Combustor inlet | All turbine engines |
| `4` | Combustor exit / HPT nozzle guide vane inlet | All turbine engines |
| `4.1` | HPT rotor inlet (after NGV cooling mix) | Cooled turbines |
| `4.5` | HPT exit / LPT inlet | Two-spool |
| `5` | LPT exit / Power turbine exit | All turbine engines |
| `13` | Fan bypass duct exit | Turbofans |
| `6` | Core/bypass mixer exit / Afterburner inlet | Mixed-flow / AB engines |
| `7` | Afterburner exit / Core nozzle inlet | All turbine engines |
| `8` | Core nozzle throat | All turbine engines |
| `9` | Core nozzle exit plane | All turbine engines |
| `16` / `19` | Bypass nozzle inlet / exit plane | Separate-flow high-BPR turbofan |

#### Supported Gas-Turbine Architectures
1. **Pure Turbojet (`ArchTurbojet`):** Single-spool or twin-spool, optional afterburner (J85 / Olympus class).
2. **Low-Bypass Mixed-Flow Afterburning Fighter Turbofan (`ArchMixedTurbofanAB`):** F100 / F110 / F119 / EJ200 class.
   - Fan splits total airflow $\dot{m}_0 = \dot{m}_c (1 + B)$ with bypass ratio $B$.
   - Customer bleed $\beta_b = \dot{m}_{\text{bleed}} / \dot{m}_c$ and HPT cooling bleed $\beta_{c1}, \beta_{c2}$ extracted at Station 3.
   - Shaft power extraction $P_{\text{TO}}$ (hydraulic/electrical/ECS accessories) deducted from HP shaft work balance:
     $$\dot{m}_c (1 - \beta_b - \beta_{c1} - \beta_{c2})(h_{t3} - h_{t2.5}) + \frac{P_{\text{TO}}}{\eta_{mH}} = \eta_{mH} \dot{m}_{4.1} (h_{t4.1} - h_{t4.5})$$
   - **Constant-Area Ideal/Lossy Mixer (Station 5 + Station 13 $\to$ Station 6):** Enforces static pressure match $p_5 = p_{13}$ (setting bypass Mach $M_{13}$ given core Mach $M_5$), mass conservation $\dot{m}_6 = \dot{m}_5 + \dot{m}_{13}$, energy conservation $\dot{m}_6 h_{t6} = \dot{m}_5 h_{t5} + \dot{m}_{13} h_{t13}$, and impulse conservation $I_6 = I_5 + I_{13}$ with mixer pressure loss $\pi_{M,\text{fric}}$.
   - **Afterburner (Station 6 $\to$ 7):** Combusts remaining oxygen up to $T_{t7,\max}$ (limited by stoichiometric ceiling $f_{\text{total}} \le f_{\text{st}}$), with dry pressure loss $\pi_{ab,\text{dry}}$ and Rayleigh thermal choking loss $\pi_{ab,\text{wet}}$.
3. **High-Bypass Separate-Flow Civil Turbofan (`ArchSeparateTurbofan`):** CFM56 / LEAP / GE90 / GTF class.
   - Independent core nozzle (`7 -> 8 -> 9`) and bypass fan nozzle (`13 -> 16 -> 19`).
   - Total gross thrust $F_g = F_{g,\text{core}} + F_{g,\text{bypass}}$; net uninstalled thrust $F_n = F_g - \dot{m}_0 V_0$.
   - Optional geared fan transmission efficiency $\eta_{\text{gear}}$ for GTF architectures.
4. **Turboprop / Turboshaft (`ArchTurboprop`, `ArchTurboshaft`):** PT6 / T56 / TP400 class.
   - Free power turbine extracts work $W_{\text{shaft}} = \eta_g \dot{m}_{4.5}(h_{t4.5} - h_{t5})$ driving either a coupled BEMT propeller (`pkg/prop/bemt`) or rotor shaft, plus residual core jet thrust $F_{\text{jet}}$.

#### Off-Design Cycle Matching
To evaluate arbitrary $(M_0, h, \text{PLA})$ off the design point, `pkg/prop/brayton` implements a multi-variable damped Newton-Raphson solver over the engine state vector $\mathbf{z}$:
- For a two-spool mixed-flow turbofan: $\mathbf{z} = [N_L, N_H, \beta_{\text{fan}}, \beta_{\text{hpc}}, B, T_{t4}]^T$ (or fixed $T_{t4}$ / PLA schedule).
- **Component Maps:** Scaled generic industrial compressor/fan/turbine maps parameterized by auxiliary $\beta$-lines and corrected speed $N_c = N / \sqrt{T_t / T_{\text{ref}}}$ yielding corrected mass flow $\dot{m}_c(\beta, N_c)$, pressure ratio $\pi(\beta, N_c)$, and adiabatic efficiency $\eta(\beta, N_c)$, automatically scaled to pass exactly through the user's on-design point.
- **Residual Vector $\mathbf{r}(\mathbf{z}) = \mathbf{0}$:**
  1. HPT flow compatibility: $\dot{m}_{c,4.1,\text{cycle}} - \dot{m}_{c,4.1,\text{map}} = 0$
  2. LPT flow compatibility: $\dot{m}_{c,4.5,\text{cycle}} - \dot{m}_{c,4.5,\text{map}} = 0$
  3. HP shaft power balance: $W_{\text{HPT}} \eta_{mH} - W_{\text{HPC}} - P_{\text{TO}} = 0$
  4. LP shaft power balance: $W_{\text{LPT}} \eta_{mL} - W_{\text{fan}} = 0$
  5. Mixer static pressure match ($p_5 - p_{13} = 0$) or bypass nozzle flow match
  6. Core nozzle throat area compatibility ($A_{8,\text{req}} - A_{8,\text{sched}} = 0$)
- **Limiter Control Logic (FADEC):** Automatic clamping on $N_{L,\max}$, $N_{H,\max}$, $T_{t4,\max}$, $T_{t3,\max}$, $P_{t3,\max}$ (structural case limit at low altitude/high Mach), and compressor surge margin $SM \ge SM_{\min}$.

### 2.3 Supersonic Inlet Pressure Recovery & Installation Drag (`pkg/prop/inlet`)

Total pressure recovery $\pi_d = P_{t2} / P_{t0} = \pi_{d,\max} \cdot \eta_r(M_0)$ supports four selectable physical models:

1. **Subsonic Pitot / Fixed Diffuser (`InletSubsonic`):** $\eta_r = 1.0$ for $M_0 \le 1.0$, normal shock $\pi_{ns}(M_0)$ for $M_0 > 1.0$.
2. **MIL-E-5008B Standard Schedule (`InletMIL5008B`):**
   $$\eta_r(M_0) = \begin{cases} 1.0 & M_0 \le 1.0 \\ 1.0 - 0.075(M_0 - 1)^{1.35} & 1.0 < M_0 \le 5.0 \\ \dfrac{800}{M_0^4 + 935} & M_0 > 5.0 \end{cases}$$
3. **Explicit Multi-Shock Oblique + Normal Shock Inlet (`InletMultiShock`):** User-configured $N_r \in \{1, 2, 3\}$ compression ramps (fixed or Mach-scheduled variable geometry) solving exact $\theta\text{-}\beta\text{-}M$ oblique shocks followed by a terminal normal shock:
   $$\eta_r = \left(\prod_{k=1}^{N_r} \pi_{\text{obl}}(M_{k-1}, \beta_k)\right) \cdot \pi_{\text{ns}}(M_{N_r})$$
   with optional Oswatitsch equal-normal-Mach optimal ramp angle scheduling.
4. **Diverterless Supersonic Inlet (`InletDSI`):** Empirical bump-compression recovery curve calibrated for $M_0 \in [0, 2.2]$.

**Installation Penalties:**
- **Spillage / Additive Drag:** $D_{\text{spill}} = K_{\text{spill}} \left[\dot{m}_0 (V_1 - V_0) + (p_1 - p_0)A_1\right]$ whenever capture mass-flow ratio $A_0 / A_1 < 1$.
- **Boundary-Layer Bleed & Bypass Drag:** $D_{\text{bleed}} = \dot{m}_{\text{bleed}} V_0 (1 - \eta_{\text{exit}})$.
- **Installed Net Thrust:** $F_{\text{inst}} = F_n - D_{\text{spill}} - D_{\text{bleed}} - D_{\text{noz,aft}}$.

### 2.4 Nozzle Performance & 2D/3D Thrust Vectoring (`pkg/prop/nozzle`)

- **Convergent Nozzle:** Computes nozzle pressure ratio $\text{NPR} = P_{t7}/P_0$ vs. critical $\text{NPR}_{\text{crit}} = \left(\frac{\gamma+1}{2}\right)^{\frac{\gamma}{\gamma-1}}$ (using exact real-gas $T_s(M=1)$). Choked at $M_8 = 1$ with $P_8 = P_{t7}/\text{NPR}_{\text{crit}}$; unchoked with $P_8 = P_0$.
- **Convergent-Divergent (C-D) Variable-Area Nozzle:** Scheduled area ratio $A_9 / A_8$ (either ideal matched expansion $P_9 = P_0$ within mechanical $[A_{9,\min}, A_{9,\max}]$ bounds, or fixed schedule). Handles over-expansion (normal shock inside divergent section when $P_9/P_0 < 0.35$ via Summerfield separation criterion) and under-expansion cleanly.
- **Gross Thrust:** $F_g = C_{fg}\left[\dot{m}_9 V_9 + (P_9 - P_0)A_9\right]$ where $C_{fg} \in [0.95, 0.99]$ captures angularity and friction losses.
- **2D Pitch & 3D Yaw-Pitch Thrust Vectoring (TVC):**
  - Commanded pitch deflection $\delta_{tv,p} \in [-\delta_{p,\max}, +\delta_{p,\max}]$ (positive deflects jet down $\to$ nose-up pitch moment) and yaw deflection $\delta_{tv,y} \in [-\delta_{y,\max}, +\delta_{y,\max}]$ (positive deflects jet left $\to$ nose-right yaw moment), passed through a second-order rate-limited actuator (`pkg/flight/systems`).
  - Effective thrust vector in Body FRD (accounting for static engine cant/toe angles $\iota_p, \iota_y$ and vector turning efficiency $\eta_{tv}$):
    $$\mathbf{F}_{T,\text{body}} = F_{\text{inst}} \cdot \eta_{tv}(\delta_{\text{eff}}) \begin{bmatrix} \cos\theta_T \cos\psi_T \\ \cos\theta_T \sin\psi_T \\ -\sin\theta_T \end{bmatrix}$$
  - **Propulsive Moment about CG:**
    $$\mathbf{M}_{T,\text{body}} = (\mathbf{r}_{\text{noz,body}} - \mathbf{0}) \times \mathbf{F}_{T,\text{body}} - \boldsymbol{\omega}_{\text{body}} \times \left(\sum_{s \in \text{spools}} I_s \Omega_s \hat{\mathbf{e}}_s\right)$$
    where the second term captures exact gyroscopic precession torque of rotating spools/propellers.

### 2.5 Piston Engine & BEMT Propeller (`pkg/prop/bemt`)

- **Piston Engine:** Sea-level rated power $P_{\text{SL}}$, rated RPM, Gagg-Farrar naturally aspirated altitude lapse $P_{\text{avail}}(h) = P_{\text{SL}} \frac{\sigma - 0.117}{1 - 0.117}$, or turbocharged flat-rating up to critical altitude $h_{\text{crit}}$. Fuel flow $\dot{m}_f = \text{BSFC}(\text{MAP}, \text{RPM}) \cdot P_{\text{shaft}}$.
- **Blade Element Momentum Theory (BEMT) Propeller:**
  - Discretizes blade into $N_r \in [16, 40]$ radial stations $r_i \in [R_{\text{hub}}, R]$ with chord $c(r)$, twist $\beta(r)$, and 2D airfoil section IDs queried from `pkg/aero/l1` (with Mach/Reynolds compressibility & post-stall Viterna blending).
  - Solves inflow angle $\phi(r)$ using **Ning's (2014) single-variable residual $R(\phi) = 0$** with Prandtl tip-loss and hub-loss factor $F = F_{\text{tip}} F_{\text{hub}}$:
    $$F_{\text{tip}} = \frac{2}{\pi}\arccos\left(e^{-f_{\text{tip}}}\right), \quad f_{\text{tip}} = \frac{B_{\text{blades}}}{2}\frac{R - r}{r \sin\phi}$$
    Guaranteed bracketed Brent convergence in $< 15$ iterations with zero divergence even at static ($V_0 = 0$) or windmill/brake states.
  - Supports **Fixed-Pitch** (solves equilibrium RPM where $Q_{\text{prop}}(\Omega) = Q_{\text{eng}}(\Omega, \text{PLA})$) and **Constant-Speed Governor** (solves collective pitch $\Delta\beta$ to hold target RPM within $[\beta_{\min}, \beta_{\max}]$).
  - Outputs thrust $T$, torque $Q$, power $P$, efficiency $\eta_p = TV_0/P$, advance ratio $J = V_0/(nD)$, $C_T$, $C_P$, slipstream induced velocity $V_{\text{slip}}$ (for wing/tail wash), and P-factor asymmetric thrust offset at nonzero $\alpha, \beta$.

### 2.6 Electric, Battery & Hybrid-Electric Powertrain (`pkg/prop/electric`)

- **Battery Pack (2-RC Thevenin Model):**
  $$V_{\text{term}} = V_{\text{OC}}(\text{SoC}, T) - I R_0(\text{SoC}, T) - V_{c1} - V_{c2}, \qquad \dot{V}_{ck} = -\frac{V_{ck}}{R_k C_k} + \frac{I}{C_k}$$
  State of charge $\dot{\text{SoC}} = -\frac{I}{3600 \cdot Q_{\text{Ah}}}$, pack thermal balance $C_{\text{th}}\dot{T} = I^2 R_0 + \sum \frac{V_{ck}^2}{R_k} - h_{\text{cool}} A(T - T_{\text{amb}})$, and automatic C-rate / under-voltage / over-temp power derating.
- **Motor & Inverter:** PMSM/BLDC torque-speed envelope limited by max phase current (constant torque) and bus voltage / field weakening (constant power), 2D efficiency map $\eta_{\text{inv}}(\tau, \omega) \cdot \eta_{\text{mot}}(\tau, \omega)$.
- **Hybrid-Electric Modes:** Series (turbogenerator + battery bus $\to$ distributed electric propulsors) and Parallel (mechanical power split $\lambda_P = P_{\text{elec}} / P_{\text{total}}$) with programmable mission-segment power management.

### 2.7 Liquid & Solid Rocket Propulsion (`pkg/prop/rocket`)

- **Thermochemical / Performance Model:** Chamber pressure $p_c$, expansion ratio $\epsilon = A_e/A_t$, characteristic velocity $c^*$, vacuum thrust coefficient $C_{F,\text{vac}}$, and altitude-compensated thrust:
  $$F(h) = \dot{m}_p c^* C_{F,\text{vac}} - P_0(h) A_e, \qquad I_{sp}(h) = \frac{F(h)}{\dot{m}_p g_0}$$
- **Liquid Bipropellant:** Continuous throttling $\text{PLA} \in [\text{PLA}_{\min}, 1.0]$, oxidizer/fuel mixture ratio $O/F$, gimbaled thrust vectoring.
- **Solid Motor:** Saint-Robert burn rate $r_b = a p_c^n$, thrust-time / burning-surface area curve $A_b(w)$, non-throttleable ignition with propellant grain mass depletion.

### 2.8 Spool Dynamics & Precomputed Installed Engine Deck (`pkg/prop/deck`)

- **Nonlinear Spool Lag:** Commanded PLA $\to$ target steady-state thrust $F_{\text{cmd}}(M, h, \text{PLA})$ and spool speed $N_{\text{cmd}}$ via asymmetric first-order (or 2-state core/AB) lag:
  $$\dot{N} = \frac{N_{\text{cmd}} - N}{\tau(M, h, N, \text{dir})}, \qquad \tau = \tau_{\text{SL}} \cdot \frac{\sqrt{\theta_2}}{\delta_2} \cdot \begin{cases} 1.0 & N_{\text{cmd}} \ge N \text{ (accel)} \\ \kappa_{\text{dec}} & N_{\text{cmd}} < N \text{ (decel)} \end{cases}$$
  Afterburner staging includes configurable light-off delay ($0.3\text{–}0.8\text{ s}$) and smooth zone ramping.
- **Precomputed Engine Deck (`EngineDeck`):** 3D tensor over `(Mach, Altitude, PLA)` stored in `aperture.enginedeck.v1` columnar binary format (shared with `pkg/storage`) with monotone Fritsch-Carlson cubic interpolation. Hot-path `Evaluate(in *PropQuery, out *PropState)` performs zero heap allocations in `< 1.5 µs`.

---

## 3. Mass Properties, Fuel & CG Envelope Engine (`pkg/mass`)

### 3.1 Class I & Class II Weight Estimation (`pkg/mass/weight`)

- **Class I Iterative Sizing Solver:** Given payload $W_{\text{pay}}$, crew $W_{\text{crew}}$, mission segment fuel fractions $W_{i}/W_{i-1}$ (from `pkg/flight/mission`), and empty-weight regression $W_e / W_0 = A W_0^C K_{\text{vs}}$ (Raymer Table 3.1 for fighter, jet transport, GA, UAV), iterates $W_0$ to convergence ($|\Delta W_0|/W_0 < 10^{-6}$).
- **Class II Component-Level Regressions:** Automatically populates component mass breakdown directly from `AircraftModel` geometry (`pkg/geom`), V-n ultimate load factor $N_z$, and propulsion dry mass, with selectable correlation sets:
  - **Fighter / Supersonic (Raymer Ch. 15 / Nicolai):** Wing (accounting for sweep $\Lambda$, $t/c$, taper $\lambda$, control surface area, composite factor $K_{\text{comp}}$), horizontal tail/stabilator, vertical tail, fuselage (length, depth, width, pressurized/non-pressurized), main & nose gear, engine mounts, firewall, engine section, air induction, tailpipe, starter, fuel system (self-sealing / integral tanks), flight controls, hydraulics, electrical, avionics, ECS, ejection seats, furnishings.
  - **Civil Transport / GA (Raymer / Roskam / Torenbeek):** Wing (with flap/slat & spoiler terms), empennage, pressurized fuselage, nacelles, pylons, APU, anti-ice, passenger furnishings, cargo handling, trapped fuel/oil.
- **Override Hierarchy:** Every component supports `Mode: Estimated | Scaled(factor) | Fixed(mass, cg, inertia)` so engineers can start with Class II regressions and progressively replace subsystems with exact CAD/vendor CAD weights.

### 3.2 Dynamic 3D CG & Full 3x3 Inertia Tensor (`pkg/mass/inertia`)

Every `MassItem` carries mass $m_i$, position $\mathbf{r}_i$ in `CAD`, orientation $R_i$ (`CAD -> local`), and local symmetric inertia tensor $\mathbf{I}_{i,\text{loc}}$. At any instant $t$:

1. **Total Mass & CG (in `CAD`):**
   $$m_{\text{tot}} = \sum_i m_i, \qquad \mathbf{r}_{cg,\text{cad}} = \frac{1}{m_{\text{tot}}} \sum_i m_i \mathbf{r}_i$$
2. **Parallel-Axis Theorem in Body FRD:** Convert each item's displacement to Body FRD $\mathbf{d}_i = \mathbf{T}_{\text{cad}\to\text{body}}(\mathbf{r}_i - \mathbf{r}_{cg,\text{cad}})$ and rotate its local inertia tensor $\mathbf{I}_{i,\text{body}} = R_{i,b} \mathbf{I}_{i,\text{loc}} R_{i,b}^T$:
   $$\mathbf{I}_{\text{tot}} = \sum_i \left( \mathbf{I}_{i,\text{body}} + m_i \left[ (\mathbf{d}_i \cdot \mathbf{d}_i)\mathbf{I}_3 - \mathbf{d}_i \mathbf{d}_i^T \right] \right) = \begin{bmatrix} I_{xx} & -I_{xy} & -I_{xz} \\ -I_{xy} & I_{yy} & -I_{yz} \\ -I_{xz} & -I_{yz} & I_{zz} \end{bmatrix}$$
   Note the exact off-diagonal products of inertia $I_{xy}, I_{xz}, I_{yz}$ — critical for high-AoA fighter inertial coupling (roll-pitch-yaw cross-coupling) and asymmetric store carriage/jettison.
3. **Dynamic Configuration Events:**
   - **Landing Gear Retraction:** Interpolates gear bogie/strut CG and inertia along kinematic retraction angle $\gamma_{\text{gear}} \in [0, 1]$.
   - **Store / Ordnance Jettison & Payload Release:** Removes item $k$ instantaneously on trigger, recomputing $m, \mathbf{r}_{cg}, \mathbf{I}_{\text{tot}}$ and $\mathbf{I}_{\text{tot}}^{-1}$ without interrupting the 6-DOF integrator.

### 3.3 Fuel System, Burn Sequencing, Slosh & CG Envelope (`pkg/mass/fuel`)

- **Wetted-Volume Tank Integration:** Consumes closed tank meshes from `pkg/geom`. Precomputes a 1D lookup table per tank of `(fill_fraction -> volume, mass, cg_cad, inertia_local)` via exact signed-tetrahedron mesh slicing against horizontal fluid planes (plus pitch/roll tilt sensitivity $\partial \mathbf{r}_{\text{fuel}} / \partial \theta$, $\partial \mathbf{r}_{\text{fuel}} / \partial \phi$ for quasi-static fuel shift).
- **Burn Sequencing & Active CG Trim Transfer:** Supports prioritized tank groups (e.g., external drop tanks $\to$ outer wings $\to$ center wing $\to$ fuselage collector) and closed-loop fuel transfer between forward/aft trim tanks to track target $\% \text{MAC}(M)$ (essential for supersonic aircraft where aerodynamic center shifts aft from $\sim 25\%$ to $\sim 50\%$ MAC).
- **Optional Fuel Slosh Mode:** 1-DOF equivalent mechanical pendulum per partially filled tank (Dodge / NASA SP-106) coupled to lateral/longitudinal body accelerations.
- **Automated CG Envelope ("Potato Plot"):** Evaluates all loading permutations (OEW, payload combinations, full/burn-sequence fuel, gear up/down, symmetric/asymmetric ordnance) against forward/aft $\% \text{MAC}$ stability & controllability limits and outputs a structured `CGEnvelopeReport` for UI plotting and certification checks.

---

## 4. Structural Loads & Aeroelastic Screening (`pkg/structures`)

### 4.1 Automated V-n Maneuver & Gust Load Envelope (`pkg/structures/loads`)

Generates regulatory flight-load envelopes per **FAR Part 23**, **FAR Part 25**, and **MIL-A-8861 / MIL-STD-8861A**:

- **Maneuver Load Factors:**
  - FAR 23: Normal ($+3.8 / -1.52$, or $2.1 + \frac{24000}{W_{\text{lbf}} + 10000}$), Utility ($+4.4 / -1.76$), Acrobatic ($+6.0 / -3.0$).
  - FAR 25: $n_{\max} = \text{clamp}\left(2.1 + \frac{24000}{W_{\text{lbf}} + 10000},\ 2.5,\ 3.8\right)$, $n_{\min} = -1.0$ up to $V_C$ tapering linearly to $0.0$ at $V_D$.
  - MIL-A-8861 Fighter/Attack: User-specified design limit (e.g., $+9.0 / -3.0$ for F-16 class, $+7.33 / -3.0$ for legacy fighters), ultimate factor $\text{FS} = 1.50$.
- **Design Speeds (EAS):**
  - Clean stall $V_{S1} = \sqrt{\frac{2 W}{\rho_0 S C_{L,\max}}}$, maneuvering speed $V_A = V_{S1}\sqrt{n_{\max}}$, cruise $V_C$, dive $V_D \ge 1.25 V_C$ (or $M_D = M_C + 0.05\text{–}0.07$), rough-air $V_B$.
- **Pratt Discrete Gust Envelope:**
  $$\mu_g = \frac{2 (W/S)}{\rho \bar{c} C_{L_\alpha} g}, \qquad K_g = \frac{0.88 \mu_g}{5.3 + \mu_g}, \qquad \Delta n_{\text{gust}} = \pm \frac{K_g U_{de} V_{\text{EAS}} C_{L_\alpha} \rho_0}{2 (W/S)}$$
  using altitude-scheduled $U_{de}$ ($20.1\text{ m/s}$ at $V_B$, $15.2\text{ m/s}$ at $V_C$, $7.6\text{ m/s}$ at $V_D$ at sea level per FAR 25.341, interpolated to $15{,}240\text{ m}$).
- **FAR 25.341 Tuned $(1-\cos)$ Discrete Gust:** Sweeps gust gradient distance $H \in [9.14, 106.7]\text{ m}$ ($30\text{–}350\text{ ft}$) to capture dynamic overshoot for flexible wings.
- **Critical Corner Extraction:** Automatically identifies bounding load cases (`PHAA` at $V_A, n_{\max}$; `PLAA` at $V_D, n_{\max}$; `NHAA`; `NLAA`; `GustPosVC`; `GustNegVC`; `RollPullout` at $\frac{2}{3}n_{\max}$ + max roll acceleration $\dot{p}$) and feeds them directly into spanwise load integration.

### 4.2 Spanwise Aerodynamic + Inertial Load Integration (`pkg/structures/loads`)

For each lifting surface (wing, H-tail, V-tail, canard) discretized at $N_s$ span stations $y_i \in [y_{\text{root}}, b/2]$:
1. Queries `AeroDB.Spanload(ctx, SpanloadQuery{Mach, Alpha, Beta, Controls, ...})` from `pkg/aero` for local aerodynamic force per unit span $l(y) = dL/dy$, $d(y) = dD/dy$, and quarter-chord pitching moment $m_{c/4}(y) = dM_{c/4}/dy$.
2. Computes distributed inertial relief from wing structural mass $\mu_{\text{str}}(y)$, local fuel mass $\mu_{\text{fuel}}(y)$, and discrete point loads $P_k$ (nacelles, stores, gear) at $y_k$:
   $$w_z(y) = l(y)\cos\alpha + d(y)\sin\alpha - n_z g\left(\mu_{\text{str}}(y) + \mu_{\text{fuel}}(y)\right) - \dot{p}\, y \left(\mu_{\text{str}}(y) + \mu_{\text{fuel}}(y)\right)$$
3. Integrates from tip ($y = b/2$) to root ($y = y_{\text{root}}$) along the structural elastic axis $x_{ea}(y)$ (default $35\text{–}40\%$ local chord, user-configurable):
   - **Shear Force:** $V(y) = \int_y^{b/2} w_z(\eta)\,d\eta + \sum_{y_k > y} P_{z,k}$
   - **Bending Moment:** $M(y) = \int_y^{b/2} V(\eta)\,d\eta$
   - **Torsion about Elastic Axis:**
     $$T(y) = \int_y^{b/2} \left[ m_{c/4}(\eta) + l(\eta)\left(x_{ea}(\eta) - x_{c/4}(\eta)\right) - n_z g \mu(\eta)\left(x_{ea}(\eta) - x_{cg,\text{sec}}(\eta)\right) \right] d\eta + \sum_{y_k > y} T_k$$
   Accounts for sweep angle $\Lambda_{ea}$ by projecting onto the structural box axis ($M_{\text{box}} = M/\cos\Lambda_{ea}$, coupled torsion-bending transfer at wing root carry-through).

### 4.3 Preliminary Wingbox, Fuselage & Fastener Sizing (`pkg/structures/wingbox`, `pkg/structures/fasteners`)

Each spanwise station defines an idealized single-cell or two-cell torsion box from `pkg/geom` internal spars/ribs: front spar $x_{fs}(y)$, rear spar $x_{rs}(y)$, box width $w_b(y)$, airfoil height $h_b(y)$, upper/lower skin thicknesses $t_u, t_l$, stringer areas $A_{st}$, spar web thicknesses $t_{w,f}, t_{w,r}$, and rib spacing $L_{\text{rib}}$.

- **Normal Bending Stress:** $\sigma_{x}(z) = \frac{M_{\text{box}} z}{I_{yy,\text{box}}}$, where $I_{yy,\text{box}}$ includes skins and lumped stringer booms.
- **Shear & Bredt-Batho Torsion Flow:**
  $$q_{\text{total}} = \frac{V_{\text{box}} Q}{I_{yy,\text{box}}} + \frac{T_{\text{box}}}{2 A_{\text{cell}}}, \qquad \tau_{\text{web}} = \frac{q_{\text{web}}}{t_w}$$
  For multi-cell boxes, enforces equal twist rate $\theta' = \frac{1}{2A_j G}\oint_j \frac{q}{t}\,ds$ across cells to solve cell shear flows cleanly.
- **Material & Failure Criteria:**
  - **Built-in Material Library:** `Al2024-T3`, `Al7075-T6`, `AlLi2199`, `Ti-6Al-4V`, `CFRP-IM7-8552-QI`, `CFRP-AS4-3501-6`, plus custom isotropic/orthotropic laminates.
  - **Isotropic Metals:** von Mises yield (limit load, $\text{FS} = 1.0$) & ultimate ($\text{FS} = 1.5$), plus Farrar/Euler-Johnson skin-stringer compression buckling $\sigma_{cr} = k_c \frac{\pi^2 E}{12(1-\nu^2)}(t/b)^2$ and Kuhn diagonal-tension spar web shear buckling.
  - **CFRP Composites:** Classical Laminate Theory (CLT) $[A, B, D]$ stiffness matrices from ply schedule `[0/±45/90]_s`, computing ply-level strains and **Tsai-Wu** + **Max-Strain** First-Ply Failure (FPF) indices.
- **Margin of Safety:** $\text{MoS} = \frac{\text{Allowable}}{\text{FS} \cdot \text{Applied}} - 1$ computed per station and per failure mode (tension, compression, shear, buckling, FPF). Also supports automated minimum-gauge sizing mode that iterates $(t_u, t_l, t_w)$ until $\text{MoS} \ge 0$ everywhere and feeds the sized structural mass back into `pkg/mass/weight`.
- **Fuselage Beam Screening:** Equivalent circular/elliptical thin-walled shell under tail loads + inertial bending + cabin differential pressure $\Delta p$ (hoop $\sigma_h = \Delta p R / t$, longitudinal $\sigma_l = \Delta p R / (2t) + M z / I$), outputting per-station frame/bulkhead flange & web gauges, longeron areas, and skin thicknesses.
- **Fastener & Joint Sizing (`pkg/structures/fasteners`, consumed by `pkg/blueprint`):**
  - Sizes skin-to-spar, skin-to-rib, and splice-joint hardware (`AN`, `MS`, `NAS`, `Hi-Lok`, `CherryMAX`) from local shear flow $q$ and bearing load $P_b = q \cdot p_{\text{pitch}}$.
  - Computes fastener diameter $D$, pitch $p \in [4D, 6D]$, minimum edge distance $e \ge 2.0D$, double-shear / single-shear & bearing Margins of Safety ($\text{MoS}_{\text{shear}}, \text{MoS}_{\text{bearing}}, \text{MoS}_{\text{tearout}}$), exact stack-up grip length $L_{\text{grip}} = \sum t_k$, and installation torque.
- **Manufacturing Blueprint & TDP Structural Sizing Export (`StructuralSizingResult`):**
  - Exports a deterministic, shop-floor-ready structural sizing dataset directly to `pkg/blueprint/{sheets,bom,dfm}` (`#23`/`#24`/`#25`): per-station `Spars`, `Ribs` (web thickness, flange width, flanged lightening-hole diameter/pitch), `Bulkheads`, `Skins`, `Stringers`, `FastenerJoints` (shear/bearing loads, stack-up grip thickness, 2D/4D edge distance, MoS), `CompositeLaminates` (ply-by-ply angle, AMS/MIL spec, drop-off station $y_{\text{drop}}$, ramp ratio $\le 1:20$ check, core chamfer zones), and full per-member MoS dossier.

### 4.4 Aeroelastic Screening (`pkg/structures/aeroelastic`)

1. **Static Torsional Divergence ($q_D, V_D$):**
   - Computes torsional stiffness $GJ(y) = \frac{4 A_{\text{cell}}^2 G}{\oint ds/t}$ along the elastic axis.
   - Assembles a 1D finite-element torsional beam stiffness matrix $\mathbf{K}_\theta$ and aerodynamic pitching-moment matrix $\mathbf{A}_\theta$ (with elastic-axis-to-aerodynamic-center offset $e(y) = x_{ea}(y) - x_{ac}(y)$) and solves the generalized eigenvalue problem $\mathbf{K}_\theta \boldsymbol{\theta} = q_D \mathbf{A}_\theta \boldsymbol{\theta}$ for the lowest positive $q_D$ (and flags forward-swept wings where bending-torsion wash-in lowers $q_D$).
2. **Control Surface Reversal ($q_R, V_R$):**
   - Solves for the dynamic pressure $q_R$ where elastic wing twist $\Delta\theta(y)$ induced by aileron pitching moment $C_{m_{\delta_a}} < 0$ cancels the rigid rolling moment $C_{l_{\delta_a}}$:
     $$q_R = -\frac{C_{l_{\delta_a}}}{C_{m_{\delta_a}}} \cdot \frac{K_{\theta,\text{eff}}}{S_w \bar{c}\, C_{l_\alpha}}$$
     (generalized via the 1D beam FEM twist influence matrix).
3. **2-DOF Typical Section & Modal $p$-$k$ Flutter Solver:**
   - **Generalized Beam Modes:** Solves the free-vibration generalized eigenvalue problem $\mathbf{K}\boldsymbol{\phi}_k = \omega_k^2 \mathbf{M}\boldsymbol{\phi}_k$ for the first $N_m \in [2, 8]$ coupled bending-torsion modes (using Euler-Bernoulli $EI(y)$ + Saint-Venant $GJ(y)$ beam elements with mass/CG offset $x_\alpha(y)$ and rotary inertia $I_\theta(y)$).
   - **Unsteady Aerodynamics:** Strip-theory Theodorsen unsteady lift and moment using the exact Theodorsen circulation function $C(k) = \frac{H_1^{(2)}(k)}{H_1^{(2)}(k) + i H_0^{(2)}(k)}$ (evaluated in pure Go via Bessel $J_0, J_1, Y_0, Y_1$ routines) with Prandtl-Glauert / transonic Mach correction factor.
   - **$p$-$k$ Method Iteration:** At each airspeed $V$ and altitude $h$, iterates reduced frequency $k = \frac{\omega b_{\text{ref}}}{V}$ to solve the complex quadratic eigenvalue problem:
     $$\left[ \left(\frac{V}{b_{\text{ref}}}\right)^2 p^2 \mathbf{M}_g + \mathbf{K}_g - q \mathbf{Q}(k, M) \right] \mathbf{q}_g = \mathbf{0}$$
     tracking each mode's frequency $\omega_j(V)$ and artificial damping $g_j(V) = 2 \gamma_j(V)$ via MAC (Modal Assurance Criterion) eigenvector pairing. Identifies exact flutter boundary $V_F$ where $g_j(V_F) = 0$ and checks the **15% FAR 25.629 / MIL-A-8870 flutter margin** ($V_F \ge 1.15 V_D$).
   - **Output to 6-DOF:** Exports generalized modal matrices $(\mathbf{M}_g, \mathbf{C}_g, \mathbf{K}_g)$ and mode shapes $\boldsymbol{\phi}_k(y)$ so `pkg/flight/eom` can optionally couple the first 1–2 flexible bending/torsion modes into 6-DOF flight dynamics.

---

## 5. Aircraft Subsystems & Ground Contact (`pkg/systems`)

### 5.1 Flight Control Actuators

Every control surface (`ControlSlot` 0..15) is driven by a dedicated `ActuatorModel` supporting:
- **Second-Order Dynamics:** $\ddot{\delta} + 2\zeta_a \omega_a \dot{\delta} + \omega_a^2 (\delta - \delta_{\text{cmd}}) = 0$ (or first-order $\dot{\delta} = (\delta_{\text{cmd}} - \delta)/\tau_a$ for trim/low-order runs).
- **Rate & Position Saturation:** $|\dot{\delta}| \le \dot{\delta}_{\max}(P_{\text{hyd}})$ and $\delta_{\min} \le \delta \le \delta_{\max}$, with anti-windup clamping.
- **Aerodynamic Hinge-Moment Blowdown:** Consumes `AeroCoeffs.HingeMoments[slot]` ($C_h$) from `pkg/aero`:
  $$H_{\text{aero}} = q S_c \bar{c}_c C_h, \qquad H_{\max} = \eta_{\text{act}} P_{\text{hyd}} A_{\text{piston}} r_{\text{arm}}$$
  When $|H_{\text{aero}}| > H_{\max}$, the actuator stalls and blows back toward the zero-hinge-moment equilibrium angle.
- **Fault Injection:** Supports `FaultJam(angle)`, `FaultFloat` ($H_{\text{act}} = 0$), `FaultHardover(dir)`, and `FaultDegradedRate(scale)` for MIL-STD-1797 / FAR 25 failure-mode testing.

### 5.2 Hydraulic, Electrical, Fuel & ECS Load Budgets

- **Power & Bleed Coupling:** Aggregates steady + peak electrical load $P_{\text{elec}}$ (avionics, radar, EMA actuators, pumps), hydraulic power $P_{\text{hyd}} = \sum P_j Q_j$, and ECS/anti-ice bleed mass flow $\dot{m}_{\text{bleed}}$, feeding them directly into `PropQuery` (`ShaftPowerW`, `BleedFlowKgS`) so accessory loads accurately affect engine thrust and TSFC.
- **Bus Redundancy & Cascading Failures:** Multi-bus topology (e.g., dual/triple hydraulic systems `HydA/HydB/HydC`, left/right IDGs + RAT/battery). Losing an engine drops its generator/pump; actuators on the lost hydraulic bus either switch to backup or degrade rate/hinge-moment authority.

### 5.3 Landing Gear & Ground Contact Dynamics

Multi-strut tricycle or taildragger landing gear model integrated in the 6-DOF hot loop:
- **Strut Kinematics:** Computes strut compression $s = \max(0, L_0 - h_{\text{contact}})$ and compression velocity $\dot{s}$ from Body FRD gear attachment point $\mathbf{r}_{g}$, Earth attitude quaternion $\mathbf{q}$, and runway elevation/normal.
- **Oleo-Pneumatic Spring-Damper + Tire:**
  $$F_{\text{strut}} = P_0 A_p \left(1 - \frac{s}{s_{\max}}\right)^{-\gamma_{\text{gas}}} + c_{\text{comp/reb}} \dot{s} |\dot{s}| + F_{\text{stop}}(s)$$
  coupled in series (or effective combined compliance) with vertical tire stiffness $k_{\text{tire}}$.
- **Runway Friction, Wheel Spin-Up & Antiskid:**
  - Tire slip ratio $\lambda = \frac{V_x - \omega_w R_w}{\max(V_x, 0.5)}$, wheel rotational inertia $I_w \dot{\omega}_w = F_x R_w - \tau_{\text{brake}}$.
  - Burckhardt/Pacejka runway friction $\mu(\lambda, \text{surface})$ supporting `DryAsphalt` ($\mu_{\max} \approx 0.80$), `WetAsphalt` ($0.45$), `CompactSnow` ($0.20$), and `Ice` ($0.08$).
  - Antiskid modulator regulates brake torque $\tau_{\text{brake}}$ to hold $\lambda \le \lambda_{\text{opt}} \approx 0.15$.
  - Lateral tire cornering force $F_y = -\mu_y(\alpha_{\text{slip}}) F_z$ with nosewheel steering angle $\delta_{\text{nws}}$ (scheduled by ground speed: high-gain tiller at taxi speeds, reduced-gain rudder-pedal authority at takeoff/landing speeds) and shimmy damping.

---

## 6. Key Go Interfaces, Data Structures & V&V Hooks

```go
package prop

import (
    "context"
    "github.com/cinderflaer/aperture/pkg/atmo"
    "github.com/cinderflaer/aperture/pkg/math3d"
    "github.com/cinderflaer/aperture/pkg/model"
)

// StationState exposes 1D thermodynamic state at SAE ARP755A stations (0..9, 13, 16, 19)
// for UI cycle schematics and V&V checkpoints against Mattingly / NASA EngineSim.
type StationState struct {
    StationID string  `json:"station_id"` // e.g. "0", "2", "2.5", "3", "4", "4.5", "5", "6", "7", "8", "9"
    Name      string  `json:"name"`
    Tt        float64 `json:"tt_k"`       // Total temperature [K]
    Pt        float64 `json:"pt_pa"`      // Total pressure [Pa]
    Ts        float64 `json:"ts_k"`       // Static temperature [K]
    Ps        float64 `json:"ps_pa"`      // Static pressure [Pa]
    Mach      float64 `json:"mach"`
    MassFlow  float64 `json:"mass_flow_kg_s"`
    FuelAir   float64 `json:"fuel_air_ratio"`
    Gamma     float64 `json:"gamma"`
    Cp        float64 `json:"cp_j_kg_k"`
    Area      float64 `json:"area_m2"`
}

// PropQuery is passed by pointer on the 6-DOF hot path (zero heap allocation).
type PropQuery struct {
    Mach        float64
    AltGeom     float64
    Atmo        atmo.AtmoState
    PLA         float64 // Power Lever Angle in [0, 1] (or [0, 2] with AB: 1.0=Mil, 2.0=MaxAB)
    TVPitchRad  float64 // Commanded 2D/3D pitch vectoring [rad]
    TVYawRad    float64 // Commanded 3D yaw vectoring [rad]
    BleedKgS    float64 // ECS/anti-ice customer bleed extraction [kg/s]
    ShaftPowerW float64 // Accessory gearbox shaft extraction [W]
    OmegaBody   math3d.Vec3 // For gyroscopic spool torque
    Dt          float64 // Timestep [s] for spool/battery state update (0 = steady-state)
}

// PropState is populated in-place on the 6-DOF hot path (zero heap allocation).
type PropState struct {
    ForceBody    math3d.Vec3 // Installed net thrust vector in Body FRD [N]
    MomentBody   math3d.Vec3 // Thrust + gyroscopic moment about aircraft CG in Body FRD [N*m]
    NetThrustN   float64     // Scalar installed net thrust [N]
    GrossThrustN float64     // Scalar gross nozzle thrust [N]
    FuelFlowKgS  float64     // Total fuel burn rate [kg/s]
    TSFC         float64     // [kg/(N*s)]
    PowerW       float64     // Shaft or electrical power [W]
    N1Pct        float64     // LP spool / prop RPM [% rated]
    N2Pct        float64     // HP spool [% rated]
    ABActive     bool
    BatterySoC   float64     // [0..1] for electric/hybrid
    Flags        uint32      // Surge/temp-limit/flameout/derate flags
}

// PropulsionModel is the runtime interface consumed by 6-DOF, trim, and mission solvers.
type PropulsionModel interface {
    Evaluate(in *PropQuery, out *PropState) error
    Reset(steady *PropQuery) error
    Clone() PropulsionModel // Deep copy for parallel Monte Carlo / mission workers
}

// CycleSolver is the cold-path design/deck-generation interface.
type CycleSolver interface {
    SolvePoint(ctx context.Context, cfg *CycleConfig, M, alt, pla float64) (*CyclePointResult, error)
    GenerateDeck(ctx context.Context, cfg *CycleConfig, grid DeckGrid, opts ...model.RunOption) (*EngineDeck, error)
}
```

```go
package mass

import (
    "github.com/cinderflaer/aperture/pkg/math3d"
)

// InertiaState is the instantaneous rigid-body mass property snapshot in Body FRD.
type InertiaState struct {
    MassKg    float64     // Total aircraft mass [kg]
    CGCAD     math3d.Vec3 // Instantaneous CG in CAD frame [m]
    CGPctMAC  float64     // Longitudinal CG [% MAC]
    I         math3d.Mat3 // Full 3x3 inertia tensor about CG in Body FRD [kg*m^2]
    IInv      math3d.Mat3 // Pre-inverted inertia tensor for O(1) 6-DOF Euler eqs
    FuelKg    float64     // Remaining usable fuel [kg]
    PayloadKg float64
}

// Package structures — V-n envelope, spanwise loads, wingbox/fastener sizing & flutter.
package structures

// VnEnvelope holds FAR 23/25 or MIL-A-8861 maneuver + gust load envelope data.
type VnEnvelope struct {
    Standard            string             `json:"standard"` // "FAR23", "FAR25", "MIL-A-8861"
    MassKg              float64            `json:"mass_kg"`
    AltGeomM            float64            `json:"alt_geom_m"`
    VS1, VA, VB, VC, VD float64            `json:"-"` // Characteristic EAS [m/s]
    NMax, NMin          float64            `json:"n_max"`
    UltimateFS          float64            `json:"ultimate_fs"` // 1.5
    ManeuverPos         [][2]float64       `json:"maneuver_pos"` // [V_eas, n]
    ManeuverNeg         [][2]float64       `json:"maneuver_neg"`
    GustPos             [][2]float64       `json:"gust_pos"`
    GustNeg             [][2]float64       `json:"gust_neg"`
    Corners             []CriticalLoadCase `json:"corners"`
    Provenance          model.Provenance   `json:"provenance"`
}

// SpanLoadDiag holds tip-to-root integrated structural loads, deflections & wingbox margins.
type SpanLoadDiag struct {
    SurfaceID     string    `json:"surface_id"`
    Y             []float64 `json:"y_m"`            // Spanwise stations [m]
    ShearN        []float64 `json:"shear_n"`        // V(y) [N]
    BendNm        []float64 `json:"bend_nm"`        // M(y) [N*m]
    TorsionNm     []float64 `json:"torsion_nm"`     // T(y) about elastic axis [N*m]
    DeflectionM   []float64 `json:"deflection_m"`   // Static elastic bending w(y) [m]
    TwistRad      []float64 `json:"twist_rad"`      // Static elastic twist theta(y) [rad]
    MoSBend       []float64 `json:"mos_bend"`
    MoSShear      []float64 `json:"mos_shear"`
    MoSBuckle     []float64 `json:"mos_buckle"`
    MinMoS        float64   `json:"min_mos"`
}

// StructuralSizingResult is the authoritative structural-to-manufacturing contract
// consumed directly by pkg/blueprint/{sheets,bom,dfm} (#25).
type StructuralSizingResult struct {
    RevisionID         model.RevisionID    `json:"revision_id"`
    CriticalCases      []CriticalLoadCase  `json:"critical_cases"`
    Spars              []SparSizing        `json:"spars"`               // Per-station web/cap gauges, AMS spec, MoS
    Ribs               []RibSizing         `json:"ribs"`                // Station y, web/flange gauge, lightening holes, MoS
    Bulkheads          []BulkheadSizing    `json:"bulkheads"`           // FS station, frame/web gauge, cabin dP MoS
    Skins              []SkinPanelSizing   `json:"skins"`               // Upper/lower gauge, buckling MoS
    Stringers          []StringerSizing    `json:"stringers"`           // Pitch, area, crippling MoS
    FastenerJoints     []FastenerJoint     `json:"fastener_joints"`     // Spec (NAS/Hi-Lok), shear/bearing loads, stack-up grip, 2D/4D edge, MoS
    CompositeLaminates []CompositeLaminate `json:"composite_laminates"` // Ply stacks, drop-offs (<=1:20), core zones, FPF MoS
    FlutterTable       []FlutterPoint      `json:"flutter_table"`       // Full V-g-omega sweep per mode
    MinOverallMoS      float64             `json:"min_overall_mos"`
    FlutterMarginPct   float64             `json:"flutter_margin_pct"`
    Provenance         model.Provenance    `json:"provenance"`
}
```

### 6.1 Maximum Engineering Data Depth & Multi-Format Exports (`#24`)
Every propulsion, mass, structures, and aeroelastic solver persists full raw engineering datasets (never truncated summaries):
- **Propulsion:** Full station-by-station `(0..9, 13, 16, 19)` thermodynamic tables across the entire `(M, h, PLA)` grid, compressor/turbine map operating lines & surge margins, inlet shock angles & spillage drag breakdown, and BEMT radial blade distributions `(r/R, alpha, phi, Cl, Cd, dT/dr, dQ/dr)`.
- **Mass & Structures:** Full item-by-item mass/CG/inertia breakdown, CG travel curves, complete V-n corner tables, full spanwise `V(y), M(y), T(y), w(y), theta(y)` and per-member MoS tables, `StructuralSizingResult` for `pkg/blueprint`, and complete $V\text{-}g\text{-}\omega$ flutter root-locus tables.
- **Export Formats (via `pkg/storage`):** Columnar binary/Parquet, CSV, canonical JSON, and MATLAB `.mat` v5/v7.3 matrices.

### 6.2 V&V Checkpoints (Aligned with `pkg/vv`)
- **Thermodynamics:** NASA Glenn polynomial $c_p(T), h(T), \gamma(T)$ verified within `< 0.05%` of NIST/JANAF tables across $250\text{–}2500\text{ K}$.
- **Brayton Cycle:** Mattingly *Elements of Propulsion* textbook turbojet, F100-class mixed-flow afterburning turbofan (Mil & Max AB), and CFM56-class high-BPR turbofan station-by-station $(T_t, P_t, F_n, \text{TSFC})$ within `< 1.5%` (constant-$\gamma$ verification mode `< 0.01%`).
- **Supersonic Inlet:** Exact oblique-shock $\theta\text{-}\beta\text{-}M$ recovery & MIL-E-5008B schedule verified to `< 10^{-6}`.
- **BEMT Propeller:** Verified against NACA TN-212 / UIUC wind-tunnel propeller $C_T(J), C_P(J), \eta_p(J)$ curves within `< 3%`.
- **Mass & Inertia:** Analytical parallel-axis conservation test for composite primitives (box + cylinder + point masses) exact to `< 10^{-12}`.
- **Structures & Aeroelastics:** Cantilevered uniform beam $V(y), M(y), T(y)$ and bending/torsion natural frequencies $\omega_1, \omega_2$ exact to `< 0.1%`; Goland wing benchmark flutter speed $V_F = 137.2\text{ m/s}$, $\omega_F = 70.7\text{ rad/s}$ within `< 2%`.
