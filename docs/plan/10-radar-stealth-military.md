# Aperture Engineering Specification 10: Radar, Low-Observable (LO) Stealth RCS, IR Signature & Military Fighter Systems

**Document ID:** `APERTURE-SPEC-10`  
**Status:** Implemented & Verified (`pkg/radar/...`, pure Go stdlib + Aperture core packages)  
**Target Domain:** Industrial 4th / 5th / 6th-Generation Military Fighter Aircraft Design, Low-Observable (LO) Signature Engineering, Airborne AESA Fire-Control Radar, Internal Weapons Bay (IWB) Packaging, and BVR Survivability Analysis.

---

## 1. Executive Scope & Military Systems Architecture

Modern military fighter design is governed by a tightly coupled multidisciplinary trade space where **aerodynamics, propulsion, structures, electromagnetic signature (RCS), infrared signature (IR), internal weapons packaging (IWB), and airborne AESA fire-control radar** cannot be designed in isolation:

- Nose mold-line fineness ratio directly constrains **AESA aperture diameter**, **T/R module count**, and **radome boresight error (BSE)**.
- Planform leading/trailing-edge sweep angles, fuselage chines, and vertical-tail cant angles simultaneously drive **supersonic wave drag**, **lateral-directional stability**, and **monostatic X-band RCS spikes**.
- Engine cycle selection (BPR, OPR, TIT, supercruise vs. afterburner) and 2D serrated thrust-vectoring nozzles govern **MWIR/LWIR tail-on signatures** and **passive IRST detection ranges**.
- Carrying BVR ordnance internally vs. on external wing pylons shifts **frontal X-band RCS by +25 to +55 dB** and **zero-lift drag by $\Delta C_{D0} \approx 0.003\text{--}0.008$**, directly determining whether the fighter achieves **First-Look / First-Shot** dominance.

### 1.1 Package DAG & Headless Isolation

All military radar, stealth, IR, IWB, and BVR engagement solvers live under `pkg/radar/...` as strictly acyclic, headless, pure-Go packages (zero `gioui.org` or `internal/...` imports, enforced by `internal/archcheck/dag_test.go`):

```mermaid
flowchart TD
    RAM["pkg/radar/ram\nMultilayer TMM & Radome"]
    RCS["pkg/radar/rcs\nPO + SBR + PTD + LO Audit"]
    IR["pkg/radar/ir\nPlanck MWIR/LWIR + IRST"]
    AESA["pkg/radar/aesa\nArray + Radar Range + RWR/LPI"]
    IWB["pkg/radar/iwb\nOrdnance + 3D Bay Fit + Trades"]
    ENG["pkg/radar/engagement\nBVR First-Look & Burn-Through"]
    BR["pkg/radar/bridge\n5th-Gen Ref + End-to-End Pipeline"]

    MESH["pkg/geom/mesh + component"]
    MODEL["pkg/model"]
    ATMO["pkg/atmo"]
    PROP["pkg/prop"]

    RCS --> RAM
    RCS --> MESH
    RCS --> MODEL
    IR --> ATMO
    AESA --> ATMO
    AESA --> MODEL
    IWB --> MODEL
    ENG --> AESA
    ENG --> RCS
    ENG --> IR
    BR --> RAM
    BR --> RCS
    BR --> IR
    BR --> AESA
    BR --> IWB
    BR --> ENG
    BR --> MESH
    BR --> ATMO
    BR --> PROP
```

---

## 2. Frequency-Dependent Multilayer RAM & Radome Engine (`pkg/radar/ram`)

### 2.1 IEEE Radar Band Registry

| IEEE Band | Frequency Range | Center Frequency $f_c$ | Center Wavelength $\lambda_c$ | Primary Military Role |
| :--- | :--- | :--- | :--- | :--- |
| `VHF` | 30 – 300 MHz | 150 MHz | 2.00 m | Long-range counter-stealth early warning (Rayleigh/Mie resonance) |
| `UHF` | 300 – 1000 MHz | 450 MHz | 0.666 m | Carrier AEW (E-2D) & long-range ground surveillance |
| `L` | 1 – 2 GHz | 1.3 GHz | 0.231 m | Long-range 3D air-defense search & IFF |
| `S` | 2 – 4 GHz | 3.0 GHz | 0.100 m | Naval SPY-1/6 AEGIS, AWACS, strategic SAM acquisition |
| `C` | 4 – 8 GHz | 5.6 GHz | 0.0535 m | Medium-range SAM target tracking & weather |
| `X` | 8 – 12 GHz | 10.0 GHz | 0.0300 m | Airborne fighter AESA fire-control & SAM engagement (primary LO band) |
| `Ku` | 12 – 18 GHz | 15.0 GHz | 0.0200 m | High-resolution SAR, active radar missile seekers |
| `Ka` | 26.5 – 40 GHz | 35.0 GHz | 0.00857 m | Millimeter-wave terminal seekers & anti-armor radar |

### 2.2 Dispersive Complex Material Model

Under the time-harmonic convention $e^{+j\omega t}$ (passive lossy media satisfy $\operatorname{Im}(\varepsilon_r) \le 0$ and $\operatorname{Im}(\mu_r) \le 0$), each layer material evaluates frequency-dependent complex permittivity and permeability via Debye relaxation, bulk conductivity $\sigma$, and Snoek magnetic ferrite dispersion:

$$\varepsilon_r(f) = \varepsilon_\infty + \frac{\varepsilon_s - \varepsilon_\infty}{1 + j (f / f_{\text{rel},e})} - j \operatorname{Re}(\varepsilon_r)\tan\delta_e - j \frac{\sigma}{\omega \varepsilon_0}$$

$$\mu_r(f) = \mu_\infty + \frac{\mu_s - \mu_\infty}{1 + j (f / f_{\text{rel},m})} - j \operatorname{Re}(\mu_r)\tan\delta_m$$

### 2.3 Exact 2×2 Oblique-Incidence Transfer-Matrix Method (TMM)

For a plane wave incident from free space ($\eta_0 = \mu_0 c_0 \approx 376.7303\,\Omega$) at angle $\theta_i$ from surface normal onto an $N$-layer stratified stack:

- Free-space normal impedances: $Z_{0,\text{TE}} = \eta_0 / \cos\theta_i$, $Z_{0,\text{TM}} = \eta_0 \cos\theta_i$.
- In layer $m$ of thickness $d_m$, complex normal refractive index $n_{z,m} = \sqrt{\varepsilon_{r,m}\mu_{r,m} - \sin^2\theta_i}$ (branch chosen with $\operatorname{Re} \ge 0, \operatorname{Im} \le 0$), phase thickness $\phi_m = k_0 n_{z,m} d_m$, and layer wave impedances:
  $$Z_{\text{TE},m} = \frac{\eta_0 \mu_{r,m}}{n_{z,m}}, \qquad Z_{\text{TM},m} = \frac{\eta_0 n_{z,m}}{\varepsilon_{r,m}}$$
- Each dielectric/magnetic layer contributes an exact $2\times 2$ ABCD transmission matrix:
  $$\mathbf{M}_m = \begin{bmatrix} \cos\phi_m & j Z_m \sin\phi_m \\ \frac{j}{Z_m} \sin\phi_m & \cos\phi_m \end{bmatrix}$$
- Each thin resistive sheet ($R_s$ in $\Omega/\square$ — Salisbury screen, Jaumann layer, or ITO canopy film) contributes a shunt admittance matrix:
  $$\mathbf{M}_{\text{sheet}} = \begin{bmatrix} 1 & 0 \\ 1/R_s & 1 \end{bmatrix}$$
- Cascading $\mathbf{M} = \prod_{m=1}^{N} \mathbf{M}_m$:
  - **PEC Backing (`BackingPEC`)**: Short-circuit termination $E_t = 0 \implies Z_{\text{in}} = B/D$, yielding $R_{\text{TE}} = \frac{B - D Z_{0,\text{TE}}}{B + D Z_{0,\text{TE}}}$ and $R_{\text{TM}} = -\frac{B - D Z_{0,\text{TM}}}{B + D Z_{0,\text{TM}}}$ (IEEE Fresnel sign convention: $R_{\text{TE}} = -1, R_{\text{TM}} = +1$ on bare PEC).
  - **Free-Space Backing (`BackingFreeSpace` — Radome/Canopy)**: Terminated in $Z_0$, yielding exact complex reflection $R$, complex transmission $T$, insertion loss $\text{IL} = -10\log_{10}(\frac{1}{2}(|T_{\text{TE}}|^2 + |T_{\text{TM}}|^2))$, insertion phase delay $\text{IPD} = -k_0 d_{\text{tot}}\cos\theta_i - \arg(T)$, and boresight error estimate:
    $$\text{BSE}(\theta) \approx \frac{1}{k_0 D_{\text{ap}}} \left|\frac{\partial\,\text{IPD}}{\partial\theta}\right|$$

### 2.4 Built-In Industrial Material Presets

1. `PEC()` — Bare metallic airframe skin (`0 dB` reflection).
2. `SalisburyScreen(f0, epsR)` — Exact quarter-wave resistive sheet ($R_s = \eta_0$, $d = \lambda_0 / (4\sqrt{\varepsilon_r})$) producing $>40\,\text{dB}$ reflection null at $f_0$.
3. `JaumannAbsorber(fc, nLayers)` — Exponentially tapered multi-layer resistive sheets for broadband S–Ku absorption.
4. `CarbonylIronRAM(thicknessM)` — Thin elastomeric ferrite/carbonyl-iron tactical coating.
5. `BroadbandStealthRAM()` — 3-layer graded 5th-gen fighter RAS/RAM stack (`4.0 mm` total: low-$\varepsilon$ topcoat + tapered carbon sheet + syntactic spacer + NiZn ferrite base).
6. `ITOGoldCanopy()` — `15 Ohm/sq` Indium-Tin-Oxide / vapor-deposited gold canopy film (`>15 dB` cavity shielding).
7. `QuartzRadome(f0)` — Half-wave monolithic Astroquartz-II / cyanate-ester nose radome (`<0.5 dB` X-band insertion loss).

---

## 3. 3D Electromagnetic RCS & LO Stealth Solver (`pkg/radar/rcs`)

`pkg/radar/rcs` operates directly on Aperture's watertight `pkg/geom/mesh.PanelMesh` in canonical CAD coordinates (`+X` aft, `+Y` starboard, `+Z` up). Look direction from target toward radar is:
$$\hat{k}_i(\phi, \theta) = \big(-\cos\theta\cos\phi,\; \cos\theta\sin\phi,\; \sin\theta\big)$$
so $\phi = 0^\circ$ is nose-on, $\phi = 90^\circ$ is starboard beam, and $\phi = 180^\circ$ is tail-on.

### 3.1 Physical Optics (PO) — Exact Gordon (1975) Facet Integral

For every lit triangle ($\hat{n}\cdot\hat{k}_i > 0$, self-shadowing verified via BVH raycast), the surface integral over the planar triangle with wave vector $\mathbf{w} = k_0(\hat{k}_i + \hat{k}_s)$ is evaluated in closed form without quadrature error:

$$I = \iint_T e^{j\mathbf{w}\cdot\mathbf{r}}\,dS = \frac{1}{j|\mathbf{w}_\perp|^2} \sum_{m=0}^{2} (\hat{n} \times \mathbf{w}_\perp)\cdot\mathbf{a}_m \, \operatorname{sinc}\!\left(\frac{\mathbf{w}\cdot\mathbf{a}_m}{2}\right) e^{j\mathbf{w}\cdot\mathbf{c}_m}$$

with exact Taylor limit $I = A e^{j\mathbf{w}\cdot\mathbf{r}_c}$ as $|\mathbf{w}_\perp|^2 A \to 0$. The facet complex scattering amplitude is:

$$S_{\text{PO},i} = \frac{j k_0}{\sqrt{\pi}} (\hat{n}_i \cdot \hat{k}_i) \, R_{\text{pol}}(\hat{e}_i, \hat{e}_r, \theta_i, f) \, I_i$$

where $R_{\text{pol}} = -R_{\text{TE}}(\theta_i)(\hat{e}_i\cdot\hat{e}_{\text{TE}})(\hat{e}_r\cdot\hat{e}_{\text{TE}}) + R_{\text{TM}}(\theta_i)(\hat{e}_i\cdot\hat{e}_{\text{TM}})(\hat{e}_r\cdot\hat{e}_{\text{TM}})$ reduces identically to $\hat{e}_i\cdot\hat{e}_r$ on bare PEC for all $\theta_i$ and supports `HH`, `VV`, and `HV` polarizations plus bistatic $(\hat{k}_i, \hat{k}_s)$ scattering.

### 3.2 Shooting-and-Bouncing Rays (SBR) Multi-Bounce Raytracer

Single-bounce PO cannot capture **90° dihedral/trihedral corner reflectors** (vertical tails, wing-fuselage junctions, intake lips, external pylons). `solveSBR`:
1. Projects the BVH root bounding box onto an orthonormal aperture plane perpendicular to $\hat{k}_i$ and launches a uniform grid of ray tubes of area $\Delta A_{\text{tube}}$.
2. Traces each ray up to `SBRMaxBounces` (2–4 bounces) through the median-split AABB BVH, updating the complex 3D electric field vector $\mathbf{E} \in \mathbb{C}^3$ via local TE/TM RAM Fresnel reflection at every hit.
3. For every multi-bounce ray ($b \ge 2$) with unobstructed exit visibility toward $\hat{k}_s$, integrates the PO exit-ray contribution coherently with exact optical path phase $\Delta\Phi = k_0(r_{\text{ref}} - L_{\text{path}} + \hat{k}_s\cdot\mathbf{r}_b)$ and accumulates per-facet hot-spot energy onto `FacetHotspotDBSM []float32`.

### 3.3 Physical Theory of Diffraction (PTD / Ufimtsev)

`extractSharpEdges` automatically identifies all dihedral creases exceeding $25^\circ$ (leading/trailing edges, chines, control-surface seams) and evaluates Ufimtsev fringe-wave diffraction scaled by edge length, obliquity $\sin\beta$, wedge angle parameter $n = \Omega/\pi$, polarization projection, and edge RAM treatment (`EdgeRAMFactor`).

### 3.4 Automated Low-Observable (LO) Stealth Audit (`AuditStealth`)

`AuditStealth` produces an actionable engineering checklist:
1. **Planform Sweep Parallelism Histogram**: Clusters all wing/stabilator/tail LE & TE sweep angles into $\pm 3.5^\circ$ spike bins and computes `PlanformAlignmentScore` (`0..100`, 5th-gen target $\ge 85$ with $\le 2$ spike families).
2. **Canted-Tail Corner Reflector Check**: Flags vertical fins canted $< 12^\circ$ from vertical (`IsCornerRisk = true`).
3. **S-Duct Intake Compressor-Face LOS Raycast**: Casts a frontal ray grid toward the compressor face to compute `ObscuredFraction` and estimate exposed cavity dBsm.
4. **IWB Door-Open vs. Closed RCS Spike Delta**: Quantifies the transient dBsm spike during weapon bay door cycling.

---

## 4. Infrared (IR) & Thermal Signature Engine (`pkg/radar/ir`)

- **Planck Blackbody Radiance**: $L_\lambda(\lambda, T) = \frac{2 h c^2}{\lambda^5 (e^{hc/(\lambda k_B T)} - 1)}$ integrated via 32-panel composite Simpson quadrature over **MWIR** ($3\text{--}5\,\mu\text{m}$) and **LWIR** ($8\text{--}14\,\mu\text{m}$).
- **Atmospheric Transmittance**: Beer-Lambert extinction $\tau(\lambda, R, h, \text{RH}) = e^{-\alpha(h, \text{RH}) R}$ coupled directly to `pkg/atmo.ISA1976.SampleMoist` ($\text{H}_2\text{O}$ vapor pressure via Arden Buck + $\text{CO}_2$/aerosol density scaling).
- **Aerodynamic Skin Heating (Eckert Recovery Temperature)**: $T_{\text{skin}} = T_\infty \left(1 + r \frac{\gamma - 1}{2} M^2\right)$ with turbulent recovery factor $r \approx 0.89$.
- **Nozzle & Plume Aspect Masking**: Models axisymmetric unshielded nozzles vs. 2D serrated/shielded stealth nozzles (`NozzleStealth2D` — cooled liner + rapid cold-bypass plume mixing + narrow rear visibility cone).
- **Passive IRST Detection Range**: Solves $I(\text{aspect}) \cdot \tau(R) / R^2 = \text{NEI} \cdot \text{SNR}_{\min}$ via bracketed bisection.

---

## 5. Airborne Fire-Control AESA Radar Designer (`pkg/radar/aesa`)

- **Nose Radome CAD Fit (`FitNoseAperture`)**: Queries `AircraftModel.Geometry.Fuselages[0]` at the nose radar bulkhead station to size the maximum inscribed elliptical AESA aperture $(W_{\text{ap}}, H_{\text{ap}})$ with wall/gimbal clearance.
- **T/R Lattice & Power-Aperture Product (`Derive`)**: Enforces grating-lobe-free triangular ($d \le \frac{2}{\sqrt{3}}\frac{\lambda}{1+\sin\theta_{\max}}$) or rectangular spacing, computes T/R module count $N_{\text{TR}}$, GaN/GaAs peak & average RF power, Taylor-tapered Tx/Rx gains, azimuth/elevation beamwidths, and $P_{\text{avg}} A_e$.
- **Exact Radar Range Equation**:
  $$R_{\max} = \left[\frac{P_{\text{avg}} G_t G_r \lambda^2 \sigma T_{\text{int}}}{(4\pi)^3 k_B T_s L_{\text{sys}} L_{\text{scan}}(\theta) L_{\text{Swerling}} L_{\text{clutter}} L_{\text{atmo}}(R) \text{SNR}_{\min}}\right]^{1/4}$$
  with two-way electronic scan loss $\cos^{2.6}\theta$, Swerling 0–4 fluctuation loss, operating mode dwell gain (`Search`/`TWS`/`STT`/`SAR`/`GMTI`), look-down ground clutter & Doppler notch penalties, and iterative two-way ITU-R P.676/P.838 gas + rain attenuation.
- **RWR / ESM Intercept Range (`RWRInterceptRangeM`)**: Quantifies LPI spread-spectrum waveform stealth (`LPIProcessGainDB`) vs. conventional pulse-Doppler emitters.

---

## 6. Internal Weapons Bay (IWB) & Military Stores Packaging (`pkg/radar/iwb`)

- **Canonical Ordnance Library**: `AIM-120D`, `AIM-260`, `AIM-9X`, `Meteor`, `GBU-39` (SDB), `GBU-31` (2000-lb JDAM), `AGM-158` (JASSM-ER).
- **3D Volumetric & Mold-Line Validation (`ValidateLoadout`)**: Checks ordnance length, clipped fin span, ejection-rail clearance, tandem/side-by-side lane packing, structural payload limit, and bay containment within `FuselageSpec` cross-sections at forward/mid/aft X stations.
- **Mass & Signature Trades**: Computes exact 3D aircraft CG shift on ordnance release and quantifies the external-pylon drag ($\Delta C_{D0}$) and X-band frontal RCS ($\Delta\sigma_{\text{dBsm}}$) penalty eliminated by internal carriage.

---

## 7. BVR First-Look / First-Shot & Survivability Analyzer (`pkg/radar/engagement`)

Evaluates ownship (`AESA` + `360° RCS` + `MWIR/LWIR IR` + `Self-Screen ECM`) against a configurable threat library:
1. **4th-Gen Air Superiority Fighter** (Su-35/F-15 class, $4\,\text{m}^2$ frontal RCS, X-band radar + MWIR IRST)
2. **5th-Gen LO Stealth Fighter** (J-20/F-35 class, $0.002\,\text{m}^2$ frontal RCS, GaN LPI AESA + LWIR IRST)
3. **Strategic Long-Range SAM** (S-400/Patriot class high-power X/S-band engagement radar)
4. **AWACS S/VHF-Band** (long-range airborne early warning with counter-stealth low-frequency RCS scaling)

Outputs `OwnDetectThreatKm`, `ThreatEffectiveKm` ($\max(\text{Radar}, \text{IRST})$), `FirstLookDeltaKm`, `AdvantageRatio`, `OwnFirstLook`/`OwnFirstShot` flags, `OwnRWRInterceptedKm`, and **ECM Burn-Through Range**:
$$R_{\text{BT}} = \sqrt{\frac{P_{\text{avg}} G_t \sigma B_j}{4\pi \,\text{ERP}_j B_r L_{\text{radar}} (S/J)_{\text{req}}}}$$

---

## 8. Mode 7 Gio Native IDE: Stealth & Radar Studio UI Specification

Mode 7 (`Stealth & Radar Studio`) integrates into `internal/ui` alongside Modes 1–6 (using `pkg/render` + `pkg/plot`, zero external UI dependencies):

1. **Central 3D Viewport (RCS Hot-Spot Overlay)**:
   - Binds `SweepResult.FacetHotspotDBSM` (`[]float32`, length `len(PanelMesh.Faces)`) as a per-face scalar colormap (`-60 dBsm` deep indigo $\to$ `-20 dBsm` cyan $\to$ `0 dBsm` amber $\to$ `+20 dBsm` crimson).
   - Interactive toggles: **Planform Alignment Rays**, **SBR Multi-Bounce Ray Paths** (highlight dihedral/cavity bounces), **S-Duct LOS Check Cone**, and **IWB Bay Cutaway / Door Open-Closed Slider**.
2. **Left Inspector Dock**:
   - Band selector (`VHF`..`Ka`), polarization (`HH`/`VV`/`HV`), RAM stack editor (per-component material assignment), AESA radome fit & GaN/GaAs T/R module designer, IWB loadout rack picker, and Flight Condition (Alt / Mach / PLA dry vs. AB).
3. **Right Analysis & Telemetry Dock**:
   - **360° Polar RCS Plot** (dBsm concentric rings, frontal $\pm 30^\circ$ sector badge, PO vs. SBR vs. PTD layer toggles).
   - **RAM Reflectance vs. Frequency & Incidence** curve (TE/TM dB) + Radome Insertion Loss / Boresight Error readout.
   - **AESA Detection Range vs. Target RCS** ($10^{-4}..10^2\,\text{m}^2$) + LPI RWR Intercept Range indicator.
   - **BVR Engagement Ring Diagram** showing ownship detection ring, threat radar/IRST ring, weapon engagement zone (WEZ), and ECM burn-through ring.
   - **LO Stealth Audit Checklist** with click-to-focus on offending components (uncanted fins, exposed inlets, misaligned trailing edges).

---

## 9. MCP Tool Schemas (`stealth_*`, `radar_*`, `iwb_*`, `bvr_*`)

To enable AI-assisted military fighter MDAO via `pkg/mcp`, Aperture exposes deterministic JSON-RPC tools:

| MCP Tool Name | Inputs (JSON Schema Summary) | Key Outputs |
| :--- | :--- | :--- |
| `stealth_eval_rcs` | `revision_id`, `freq_hz`, `pol`, `el_deg`, `step_deg`, `ram_preset`, `enable_sbr`, `enable_ptd` | `frontal/beam/rear/all_aspect` budgets (`m2`, `dbsm`), 360° polar array, top-10 hot-spot faces |
| `stealth_audit_lo` | `revision_id`, `freq_hz`, `iwb_aperture_m2` | `planform_alignment_score`, `edge_histogram`, `tail_cant_checks`, `intake_los_checks`, `iwb_door_spike_delta_db`, `findings[]` |
| `stealth_eval_ram` | `stack_spec` (layers, backing), `freq_min_hz`, `freq_max_hz`, `theta_deg` | `reflect_te_db`, `reflect_tm_db`, `insert_loss_db`, `phase_delay_rad`, `boresight_error_mrad` |
| `stealth_eval_ir` | `revision_id`, `alt_m`, `mach`, `pla`, `band` (`MWIR`/`LWIR`) | `skin_temp_k`, `nose_on`/`beam`/`tail_on` radiant intensity (`W/sr`) & `irst_detect_range_m` |
| `radar_design_aesa` | `revision_id`, `freq_hz`, `tech` (`GaN`/`GaAs`), `duty_cycle`, `lpi_mode`, `target_rcs_list[]` | `radome_fit`, `num_tr_modules`, `power_aperture_w_m2`, `range_vs_rcs[]`, `rwr_intercept_range_m` |
| `iwb_validate_loadout` | `revision_id`, `bay_spec`, `loadout[]`, `clean_frontal_rcs_m2` | `fits_in_bay`, `fits_in_fuselage`, `release_cg_shift_cad_m`, `external_delta_cd0`, `external_rcs_penalty_db` |
| `bvr_eval_engagement` | `revision_id`, `eval_config`, `threats[]` | Per-threat `own_detect_km`, `threat_effective_km`, `first_look_delta_km`, `advantage_ratio`, `ecm_burn_through_km` |

---

## 10. Manufacturing TDP & Radome/RAM Engineering Callouts

When generating Technical Data Packages (`pkg/blueprint`), military LO fighters append the following mandatory ASME Y14.5 / MIL-STD-31000 PMI callouts:

1. **RAM Coating Thickness & Areal Weight Tolerance**: $\pm 0.15\,\text{mm}$ thickness tolerance across mold-line zones (prevents quarter-wave phase detuning at X-band); conductivity/resistivity coupon verification per lot.
2. **Sawtooth / Serrated Panel Seam Callouts**: All access doors, landing-gear doors, and IWB door edges must align within $\pm 1.5^\circ$ of primary planform sweep angles; step-and-gap tolerance $\le 0.25\,\text{mm}$ with conductive RAM gap-filler tape.
3. **Nose Radome Electrical Acceptance**: Monolithic Astroquartz-II / cyanate-ester wall thickness tolerance $\pm 0.08\,\text{mm}$; X-band one-way insertion loss $\le 0.5\,\text{dB}$ across $\pm 60^\circ$ scan; boresight error slope $\le 0.05\,\text{mrad/deg}$.
4. **ITO/Gold Canopy Continuity**: Sheet resistance $15 \pm 3\,\Omega/\square$ with continuous perimeter RF grounding gasket to forward fuselage bulkhead.

---

## 11. Analytical & Military V&V Verification Matrix

All benchmarks below are automated in `go test -v -race -count=1 ./pkg/radar/...`:

| Benchmark ID | Test Case | Analytical / Engineering Target | Verified Aperture Result | Status |
| :--- | :--- | :--- | :--- | :--- |
| `VV-RAD-01` | PEC $1\,\text{m}^2$ Flat Square Plate broadside @ 10 GHz | $\sigma_{\max} = 4\pi A^2/\lambda^2 = 13981.973\,\text{m}^2$ ($<1\%$ error) | `13981.9730 m²` (`0.0000%` error) | **PASS** |
| `VV-RAD-02` | PEC Sphere ($r = 0.5\,\text{m}$, $kr = 31.4 \gg 10$) | $\sigma \to \pi r^2 = 0.78540\,\text{m}^2$ ($<5\%$ error) | `0.78415 m²` (`0.16%` error) | **PASS** |
| `VV-RAD-03` | 90° PEC Dihedral Corner Reflector ($a = 0.5\,\text{m}$, 10 GHz) | SBR multi-bounce $\sigma \approx 8\pi a^4/\lambda^2 = 32.42\,\text{dBsm}$, $>20\,\text{dB}$ over PO | `32.40 dBsm` (`+37.69 dB` over PO) | **PASS** |
| `VV-RAD-04` | Salisbury Screen Quarter-Wave Null @ 10 GHz | $>20\,\text{dB}$ reflection null at $f_0$, $0\,\text{dB}$ at $2f_0$ | `<-40 dB` at $f_0$, `0.00 dB` at $2f_0$ | **PASS** |
| `VV-RAD-05` | Closed-Form Free-Space Radar Range Equation | Relative error $< 10^{-10}$ | `0.000e+00` (`174.318820 km`) | **PASS** |
| `VV-RAD-06` | Planck Blackbody Integral @ 1000 K | Match Stefan-Boltzmann $\sigma T^4$ ($<1\%$) | `0.014%` error | **PASS** |
| `VV-RAD-07` | Comparative Fighter: 5th-Gen Stealth (`Ref-5`) vs. 4th-Gen `Ref-3` (F-16) | $>20\,\text{dB}$ frontal X-band RCS reduction + decisive BVR First-Look | **`57.52 dB`** RCS reduction, **`+208.3 km` (`3.65x`)** First-Look advantage vs. `-56.3 km` for F-16 | **PASS** |
