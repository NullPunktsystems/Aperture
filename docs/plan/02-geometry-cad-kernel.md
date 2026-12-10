# 02 — Aperture Parametric Geometry & CAD Kernel Specification

**Go Package Root**: `github.com/cinderflaer/aperture/pkg/geom`  
**Coordinate Frame**: Canonical `CAD` frame (`+X` aft / Station `STA`, `+Y` right / Buttline `BL`, `+Z` up / Waterline `WL`), right-handed, strict SI meters (`m`) and radians (`rad`).  
**Status**: Master Engineering Plan (Phase 1 Specification)

---

## 1. Kernel Architecture & Evaluation Pipeline

Aperture implements a **pure-Go, OpenVSP-class parametric aircraft CAD kernel** (`CGO_ENABLED=0`, zero external C++ CAD kernel dependencies like OpenCASCADE) engineered specifically for aerospace vehicle synthesis, automated aerodynamic meshing, volumetric mass/fuel calculations, and real-time interactive manipulation (<20 ms full-aircraft regeneration).

### 1.1 Deterministic Evaluation Pipeline

```mermaid
flowchart LR
    M["Immutable AircraftModel.Geometry<br/>(Parametric Tree)"]
    A["Airfoil & Cross-Section<br/>Evaluators (CST/NACA/Selig)"]
    N["NURBS Lofting &<br/>Kinematic Articulation"]
    I["Internal Layout<br/>(Wingbox, Fuel Tanks, Bays)"]
    VLM["VLM Camber Mesher<br/>(VLMMesh)"]
    PM["Watertight 3D Mesher<br/>(PanelMesh, V-E+F=2)"]
    AR["Mach-Plane Slicer<br/>(AreaDistribution A(x,θ))"]
    RM["GPU/SW Render Buffers<br/>(SoA []float32)"]
    IO["CAD/Aero Exporters<br/>(STEP, glTF, VSP3, AVL)"]

    M --> A --> N
    N --> I
    N --> VLM
    N --> PM
    PM --> AR
    PM --> RM
    N --> IO
    PM --> IO
```

Every component implements a unified `Component` interface returning immutable evaluated geometry (`EvaluatedComponent`), cached by sub-tree content hash so dragging a single parameter (e.g., vertical tail sweep) only re-lofts and re-meshes the modified component and its downstream intersections.

---

## 2. Mathematical Foundations: NURBS, CST & Airfoil Families

### 2.1 NURBS Curves & Surfaces (`pkg/geom/nurbs`)

#### B-Spline Basis Functions (Cox–de Boor Recursion)
For knot vector $U = \{u_0, u_1, \dots, u_m\}$ and degree $p$ ($n = m - p - 1$):
$$
N_{i,0}(u) = \begin{cases} 1 & \text{if } u_i \le u < u_{i+1} \text{ (or } u = u_m \text{ on last non-zero span)} \\ 0 & \text{otherwise} \end{cases}
$$
$$
N_{i,p}(u) = \frac{u - u_i}{u_{i+p} - u_i} N_{i,p-1}(u) + \frac{u_{i+p+1} - u}{u_{i+p+1} - u_{i+1}} N_{i,p-1}(u)
$$
with the convention $0/0 = 0$.

#### Rational NURBS Curve & Surface
Given control points $\mathbf{P}_{i,j} \in \mathbb{R}^3$ and positive weights $w_{i,j} > 0$:
$$
\mathbf{S}(u, v) = \frac{\sum_{i=0}^{n} \sum_{j=0}^{m} N_{i,p}(u)\, N_{j,q}(v)\, w_{i,j}\, \mathbf{P}_{i,j}}{\sum_{i=0}^{n} \sum_{j=0}^{m} N_{i,p}(u)\, N_{j,q}(v)\, w_{i,j}} = \frac{\mathbf{A}(u,v)}{W(u,v)}
$$
Exact analytical first and second partial derivatives are evaluated in homogeneous coordinates $\mathbf{P}^w = (w x, w y, w z, w)$ via the quotient rule:
$$
\mathbf{S}_u = \frac{\mathbf{A}_u - W_u \mathbf{S}}{W}, \qquad \mathbf{S}_v = \frac{\mathbf{A}_v - W_v \mathbf{S}}{W}
$$
Unit outward surface normal: $\hat{\mathbf{n}}(u,v) = \frac{\mathbf{S}_u \times \mathbf{S}_v}{\|\mathbf{S}_u \times \mathbf{S}_v\|_2}$, with L'Hôpital / neighbor-limit handling at degenerate pole singularities (e.g., fuselage nose/tail tips where $\|\mathbf{S}_u \times \mathbf{S}_v\| < 10^{-12}$).

**Core NURBS Operations Implemented in Pure Go**:
- `FindSpan(u)` binary search + non-vanishing basis evaluation (`BasisFuns` & `DersBasisFuns`, Piegl & Tiller Algorithms A2.1–A2.3) with zero heap allocations using stack-allocated scratch arrays for $p \le 7$.
- Global curve/surface interpolation and **skinned lofting** through ordered cross-sections with centripetal parameterization ($d_k^{1/2}$ to prevent overshoot on cranked wings or sharp fuselage transitions).
- Knot insertion (Boehm's algorithm) & degree elevation for exact compatibility before lofting heterogeneous sections.
- Newton-Raphson closest-point projection & ray-surface intersection (seeded by BVH over control-net / tessellated AABBs).

### 2.2 Class-Shape Transformation (CST) (`pkg/geom/airfoil`, `pkg/geom/nurbs`)

Kulfan's CST provides a compact, smooth, MDAO-friendly parametric representation for both 2D airfoils and 3D body cross-sections:
$$
\zeta(\psi) = C_{N_1}^{N_2}(\psi)\, S(\psi) + \psi\, \Delta\zeta_{\text{TE}}, \qquad \psi = \frac{x}{c} \in [0, 1]
$$
where the **Class Function** is $C_{N_1}^{N_2}(\psi) = \psi^{N_1}(1-\psi)^{N_2}$ and the **Shape Function** is a degree-$n$ Bernstein polynomial:
$$
S(\psi) = \sum_{i=0}^{n} A_i\, K_{i,n}\, \psi^i (1-\psi)^{n-i}, \qquad K_{i,n} = \binom{n}{i}
$$

| Geometry Class | $N_1$ | $N_2$ | Physical Property |
| :--- | :---: | :---: | :--- |
| Subsonic / Transonic Airfoil (round LE, sharp TE) | $0.5$ | $1.0$ | $R_{\text{LE}}/c = \frac{1}{2} A_0^2$, finite TE boat-tail angle $\tan\beta_{\text{TE}} = A_n + \Delta\zeta_{\text{TE}}$ |
| Supersonic Biconvex / Diamond Airfoil | $1.0$ | $1.0$ | Sharp leading & trailing edges |
| Sears-Haack / Elliptic Body Profile | $0.5$ | $0.5$ | Smooth rounded nose & tail closure |
| Cone / Ogive Nose | $1.0$ | $0.5$ | Sharp nose tip, tangent aft junction |
| Superelliptic Fuselage Cross-Section | $N_1 \in (0, 1]$ | $N_2 \in (0, 1]$ | Continuous transition from circular to chined/stealth diamond |

CST fitting (`FitCST(points, order)`) solves a tiny $(n+1)\times(n+1)$ least-squares normal system (typically $n = 6\text{–}10$) to convert any tabulated Selig `.dat` airfoil into differentiable CST weights for smooth spanwise blending and MDAO shape optimization.

### 2.3 Airfoil Library (`pkg/geom/airfoil`)

All airfoils normalize to chord $c = 1$ with canonical point ordering: **TE-upper ($x=1$) $\to$ LE ($x=0$) $\to$ TE-lower ($x=1$)**, cosine-clustered near LE and TE ($\psi_k = \frac{1}{2}(1 - \cos\theta_k)$) for panel-method accuracy:

1. **NACA 4-Digit** (`NACA4(m, p, t, closedTE)`): Exact thickness distribution
   $$
   y_t(x) = 5t\left(0.2969\sqrt{x} - 0.1260x - 0.3516x^2 + 0.2843x^3 - a_4 x^4\right)
   $$
   with $a_4 = 0.1015$ (open TE) or $a_4 = 0.1036$ (closed sharp TE), applied normal to the two-segment parabolic camber line $y_c(x)$.
2. **NACA 5-Digit** (`NACA5(clDesign, p, reflex, t)`): Exact standard ($210\text{–}250$) and reflex ($221\text{–}251$) cubic camber lines.
3. **NACA 6-Series** (`NACA6(series, aMean, clDesign, t)`): Analytical $a$-meanline camber + Abbot & von Doenhoff 63/64/65/66 thickness distributions (embedded tables + cubic spline interpolation).
4. **Supercritical Airfoils** (`SC2`): Embedded NASA SC(2) family (e.g., `SC(2)-0714`, `SC(2)-0610`) with optional CST re-parameterization.
5. **Supersonic Airfoils**:
   - **Biconvex** (`Biconvex(t, camber)`): Parabolic or circular-arc upper/lower surfaces with exact LE/TE half-angles $\theta_{\text{LE}} = \arctan(2 t)$.
   - **Double-Wedge / Diamond** (`Diamond(t, xMaxThick)`): Exact piecewise-linear facets with explicit corner vertices preserved in both 2D and 3D meshes.
6. **Selig & Lednicer `.dat` Importer/Exporter**: Auto-detects format, normalizes chord to $[0,1]$, enforces canonical CCW winding, computes exact `ThicknessRatio`, `MaxThickX`, `CamberRatio`, `MaxCamberX`, `LERadius`, and `TEGap`.

---

## 3. Aircraft Component Taxonomy (`pkg/geom/component`)

Every aircraft is a hierarchical tree of parametric components anchored in `CAD` coordinates via parent-child rigid `Transform`s (supporting symmetry mirroring across the $Y=0$ buttline plane).

### 3.1 Multi-Section Lifting Surfaces (`WingComponent`)
- **Structure**: Ordered slice of `WingSection` stations ($k = 0 \dots N_{\text{sec}}$) defining spanwise panels (`WingSegment`).
- **Parameters per Segment**: Span $b_k$ (projected or true), root/tip chords $(c_k, c_{k+1})$ or taper ratio $\lambda_k = c_{k+1}/c_k$, sweep $\Lambda_k$ (referenced at arbitrary chord fraction $x_{\text{sweep}}/c$, default $0.25$ or LE $0.0$), dihedral $\Gamma_k$, geometric twist $\theta_k$ (about twist axis $x_{\text{twist}}/c$), and airfoil specification (per-section `AirfoilSpec` blended linearly or via CST weights).
- **Advanced Planforms**:
  - **Cranked / Double-Delta & LERX**: Multi-segment root-to-tip sweeps with optional $C^1$ planform filleting at crank stations and smooth strake-to-wing blending.
  - **Winglets**: Blended, canted, or raked tip segments parameterized by cant angle, toe-out angle, height, and smooth transition arc radius $R_{\text{blend}}$.
  - **Closure**: Rounded, flat, or pinched wingtip caps to guarantee watertightness.
- **Exact Analytical Reference Metrics**:
  For each trapezoidal segment $k$ with span $\Delta y_k$, root chord $c_0$, tip chord $c_1$, taper $\lambda = c_1/c_0$, and root LE position $\mathbf{r}_{0}$:
  $$
  S_k = \frac{c_0 + c_1}{2} \Delta y_k, \qquad \bar{c}_k = \frac{2}{3} c_0 \frac{1 + \lambda + \lambda^2}{1 + \lambda}, \qquad y_{\text{mac},k} = y_0 + \frac{\Delta y_k}{3} \frac{1 + 2\lambda}{1 + \lambda}
  $$
  Total wing area $S = \sum S_k$ (doubled if symmetric), aspect ratio $AR = b^2 / S$, and global MAC $\bar{c} = \frac{1}{S}\sum S_k \bar{c}_k$.

### 3.2 Lofted Fuselages & Canopies (`FuselageComponent`)
- **Spine Curve**: 2D/3D NURBS centerline $(x(s), 0, z_{\text{camber}}(s))$ from nose ($s=0$) to tail ($s=1$).
- **Cross-Section Types (`FuseXSec`)**:
  - `XSecPoint`: Degenerate tip (sharp cone/ogive or blunt tangent cap).
  - `XSecEllipse` / `XSecSuperEllipse`: $|y/a|^m + |z/b|^n = 1$ with independent upper/lower exponents $(m_u, n_u, m_l, n_l)$ and chine angle for stealth/fighter chined forebodies.
  - `XSecCST`: Full 3D CST cross-section.
  - `XSecNURBS`: Arbitrary closed spline loop (e.g., imported from OpenVSP or CAD).
- **Canopy & Fairings**: Secondary lofted `CanopyComponent` Boolean-unioned onto the fuselage upper deck with parameterized windshield slope, bubble height, and aft spine blend.

### 3.3 Propulsion Geometry (`InletComponent`, `NozzleComponent`, `NacelleComponent`)
- **Inlets & S-Ducts**: External cowl lip + internal wetted S-duct loft parameterized by throat area $A_{\text{th}}$, compressor face area $A_2$, duct length $L_d$, vertical/lateral S-offset $(\Delta y, \Delta z)$, and type (`Pitot`, `CaretSupersonic`, `TwoDRamp`, `DSI`). Computes capture area $A_0$ and diffuser area ratio for `pkg/prop`.
- **Nozzles**: Axisymmetric convergent-divergent (`ConDi`) with variable throat/exit diameters $(D_8, D_9)$, boattail angle $\beta_{\text{bt}}$, and 2D rectangular pitch/yaw thrust-vectoring nozzles with articulated upper/lower flaps.
- **Nacelles**: Flow-through annular lofted bodies (outer cowl + inner duct + centerbody/plug) with pylon fairings.

### 3.4 Empennage, Canards, V-Tails, Pylons & External Stores
- **Tailplanes & Canards**: Specialized `WingComponent` roles (`RoleHStab`, `RoleVStab`, `RoleCanard`, `RoleVTail`) enabling automatic tail-volume coefficient computation ($V_H = \frac{l_H S_H}{\bar{c} S}$, $V_V = \frac{l_V S_V}{b S}$) and effective V-tail horizontal/vertical projections ($S_{H,\text{eff}} = S_V \cos^2\Gamma_V$, $S_{V,\text{eff}} = S_V \sin^2\Gamma_V$).
- **Pylons & External Stores**: Airfoil-section pylons attached to wing/fuselage hardpoints carrying lofted axisymmetric/finned `StoreComponent` bodies (drop tanks, missiles, sensor pods) with toggleable `Jettisonable` flags affecting both `pkg/mass` and `pkg/aero` store drag.

---

## 4. Control Surfaces & Kinematic Articulation (`pkg/geom/control`)

### 4.1 Supported Control Surface Types
`Aileron`, `Elevator`, `Elevon`, `Flaperon`, `Rudder`, `Ruddervator`, `AllMovingStabilator`, `AllMovingCanard`, `PlainFlap`, `SplitFlap`, `SlottedFlap`, `FowlerFlap`, `LeadingEdgeSlat`, `KrugerFlap`, `Spoiler`, `Speedbrake`, `TVCVane`.

### 4.2 Hinge-Line Kinematics
Each `ControlSurface` is attached to a parent `WingComponent` (or `FuselageComponent` for fuselage speedbrakes) and defined parametrically:
- Span bounds $(\eta_{\text{in}}, \eta_{\text{out}}) \in [0, 1]^2$.
- Chordwise hinge fraction at inboard/outboard edges $(x_{h,\text{in}}/c, x_{h,\text{out}}/c)$ and thickness offset $z_h/t$.
- Hinge axis unit vector $\hat{\mathbf{h}} = \frac{\mathbf{H}_{\text{out}} - \mathbf{H}_{\text{in}}}{\|\mathbf{H}_{\text{out}} - \mathbf{H}_{\text{in}}\|_2}$ oriented so positive deflection $\delta > 0$ obeys the canonical sign convention from `01-system-architecture.md` (TE down / LE down / rudder TE left).
- Deflection limits $[\delta_{\min}, \delta_{\max}]$ and optional Fowler track translation polynomial $\Delta \mathbf{p}(\delta) = \mathbf{t}_1 \delta + \mathbf{t}_2 \delta^2$ (chord extension + vertical slot gap).

For any surface point $\mathbf{p}$ belonging to the deflected flap/control region, articulated position is computed via Rodrigues' rotation formula:
$$
\mathbf{p}'(\delta) = \mathbf{H}_{\text{in}} + \mathbf{r}\cos\delta + (\hat{\mathbf{h}} \times \mathbf{r})\sin\delta + \hat{\mathbf{h}}(\hat{\mathbf{h}}\cdot\mathbf{r})(1-\cos\delta) + \Delta\mathbf{p}(\delta), \qquad \mathbf{r} = \mathbf{p} - \mathbf{H}_{\text{in}}
$$
- **VLM Mode**: Rotates panel normal vectors $\hat{\mathbf{n}}$ (linearized thin-surface boundary condition) or physically articulates trailing/leading-edge panel vertices (nonlinear large-deflection mode for high-lift flaps/slats).
- **3D Surface Mesh Mode**: Cleanly splits the parent surface along the hinge and side-edge iso-lines so the articulated control surface renders and exports watertight without self-intersecting sliver triangles.

---

## 5. Internal Layout Geometry (`pkg/geom/layout`)

### 5.1 Wingbox Spars & Ribs
- Defined per `WingComponent` by front/rear spar fractional chord lines ($x_{\text{fs}}/c(\eta)$, $x_{\text{rs}}/c(\eta)$) and rib station array $\eta_{\text{rib}} \in [0, 1]$.
- Evaluator slices the upper and lower lofted wing skins at each span station $y$ to output exact `WingboxSection{Y, Chord, FrontSparX, RearSparX, FrontSparH, RearSparH, BoxWidth, BoxArea, CentroidCAD}` directly consumed by `pkg/structures` for bending/torsion stress and weight estimation.

### 5.2 Fuel Tank Volumes & Attitude-Dependent Wetted-Volume CG
- Each `FuelTank` is defined as either:
  1. A **wing integral tank** bounded by `(WingID, EtaIn, EtaOut, FrontSparFrac, RearSparFrac)` with an internal structural-volume allowance factor (`UsableVolumeFactor`, e.g. $0.85$), or
  2. A **fuselage / external tank** bounded by longitudinal stations $(X_{\text{fwd}}, X_{\text{aft}})$ clipped against the parent lofted shell minus clearance offsets.
- **Exact Volume, Centroid & Inertia via Divergence Theorem**:
  For a watertight triangulated tank cavity with oriented triangles $(\mathbf{v}_0, \mathbf{v}_1, \mathbf{v}_2)$:
  $$
  V = \frac{1}{6}\sum_f \mathbf{v}_0 \cdot (\mathbf{v}_1 \times \mathbf{v}_2), \qquad \mathbf{r}_{\text{CG}} = \frac{1}{24 V} \sum_f (\mathbf{v}_0 \cdot (\mathbf{v}_1 \times \mathbf{v}_2))(\mathbf{v}_0 + \mathbf{v}_1 + \mathbf{v}_2)
  $$
  and exact second-moment tetrahedron integration yields the $3\times 3$ fuel inertia tensor $\mathbf{I}_{\text{fuel}}$.
- **Partial-Fill Free-Surface Solver**: Given fill fraction $f \in [0,1]$ and aircraft attitude gravity-up vector $\hat{\mathbf{u}}_{\text{cad}}$, the solver finds the liquid free-surface plane $\hat{\mathbf{u}}_{\text{cad}} \cdot \mathbf{x} = d^*$ via safeguarded Newton–bisection on the clipped sub-mesh volume $V(d) = f V_{\text{total}}$ to tolerance $10^{-6} V_{\text{total}}$, returning exact `FuelCG(f, pitch, roll)` and `FuelInertia(f, pitch, roll)` for `pkg/mass`.

### 5.3 Internal Bays (Cockpit, Avionics, Landing Gear)
- Parametric bounding volumes (`CockpitBay` with Eye Reference Point `ERP` and over-nose/over-side sightline cone verification; `AvionicsBay` / nose radome antenna diameter clearance; `LandingGearBay` stowed wheel/strut envelope) checked for geometric containment inside the fuselage/wing loft with boolean interference warnings.

---

## 6. Automated Meshing Pipelines (`pkg/geom/mesh`)

### 6.1 Camber-Surface VLM Panelizer (`BuildVLMMesh`)
- Extracts the exact mean camber surface $\mathbf{S}_{\text{camber}}(u, v) = \frac{1}{2}(\mathbf{S}_{\text{upper}}(u,v) + \mathbf{S}_{\text{lower}}(u,v))$ for every lifting component (`Wing`, `HStab`, `VStab`, `Canard`, `VTail`, `Winglet`).
- **Mandatory Feature Alignment**: Spanwise stations MUST explicitly include every `WingSection` break and every `ControlSurface` inboard/outboard edge; chordwise stations MUST explicitly include every control-surface hinge line.
- **Spacing**: Configurable `Uniform`, `Cosine`, `HalfSine`, or `FullSine` clustering (default: cosine chordwise, half-sine spanwise at tips).
- **Panel Geometry**: Each `VLMPanel` stores corners `P0..P3` (LE-inboard, LE-outboard, TE-outboard, TE-inboard), quarter-chord bound vortex segment `BoundA`, `BoundB`, three-quarter-chord collocation point `Collocation`, unit normal `Normal`, area `Area`, `ControlSurfaceID`, `HingeLine`, `AirfoilID`, `SpanStation`, and `WakeTEIdx` (linking trailing-edge panels to wake shedding lines).

### 6.2 Watertight 3D Surface Mesher (`BuildPanelMesh`)
- Tessellates every NURBS component into structured quadrilateral/triangular shells with outward CCW face winding.
- **Component Intersection & Watertight Stitching**:
  - For aerodynamic 3D panel methods (`pkg/aero/l3`), STEP/STL export, and Mach-plane slicing, intersecting shells (e.g., wing–fuselage junction) undergo BVH-accelerated triangle–triangle intersection, curve-of-intersection loop extraction, constrained Delaunay re-triangulation of intersected faces, and exact inside/outside ray-parity trimming to yield a single **watertight, 2-manifold closed surface**.
  - **Kutta Trailing-Edge Tagging**: Sharp trailing edges of lifting surfaces are explicitly indexed in `PanelMesh.TEEdges []Edge` (storing upper-panel index, lower-panel index, and wake-shedding unit bisector vector) for the Level-3 source-doublet panel solver.
  - **Topological Verification Invariants**:
    - `IsWatertight() bool`: Every undirected edge appears in exactly 2 faces with opposite half-edge orientations (zero boundary edges, zero non-manifold edges).
    - `EulerCharacteristic() int`: Computes $\chi = V - E + F$; every closed genus-0 component shell (and un-ducted closed aircraft) MUST satisfy $\chi = 2$.
- **Zero-Copy Render Buffer Generation**: Converts `PanelMesh` directly into flat `[]float32` SoA arrays (`Positions`, `Normals`, `Indices`, `PanelID`, `ComponentID`) matching `pkg/render/scene`.

### 6.3 Mach-Plane Supersonic Area-Rule Slicer (`ComputeAreaDistribution`)
For Eminton-Lord / Sears-Haack supersonic wave-drag integration at Mach $M > 1$ ($\beta = \sqrt{M^2 - 1}$):
- For each roll angle $\theta_k \in [0, 2\pi)$ (default $N_\theta = 16$ or $36$, exploiting symmetry $\theta \in [0, \pi]$ for symmetric aircraft) and axial station $x_j \in [X_{\min}, X_{\max}]$ (default $N_x = 100\text{–}200$ cosine/uniform stations):
  - Define the oblique Mach cutting plane:
    $$
    \Pi(x_j, \theta_k):\quad (x - x_j) - \beta\,(y \cos\theta_k + z \sin\theta_k) = 0
    $$
  - Intersect $\Pi(x_j, \theta_k)$ against the watertight `PanelMesh` using a 1D interval-tree / BVH acceleration structure, collecting oriented intersection line segments and chaining them into closed 2D polygon loops projected onto the $y$-$z$ plane (normal to freestream $+X_{\text{cad}}$).
  - Compute exact projected cross-sectional area via Green's theorem:
    $$
    A(x_j, \theta_k) = \frac{1}{2}\left|\sum_{\text{loops}}\sum_{e} (y_e z_{e+1} - y_{e+1} z_e)\right|
    $$
  - Inlet capture streamtube area $A_{\text{capture}}$ is optionally subtracted from flow-through nacelles/inlets so only net external displacement volume contributes to wave drag.

---

## 7. Industrial CAD & Aero Interchange I/O (`pkg/geom/io`)

| Format | Direction | Scope & Fidelity |
| :--- | :---: | :--- |
| **STEP AP214 / AP242** (`.stp`, `.step`) | Export & Import | Pure-Go ISO 10303-21 STEP writer/reader supporting `B_SPLINE_SURFACE_WITH_KNOTS`, `RATIONAL_B_SPLINE_SURFACE`, `ADVANCED_FACE`, `CLOSED_SHELL`, `MANIFOLD_SOLID_BREP` in SI meters/millimeters. |
| **STL** (Binary & ASCII) | Export & Import | Watertight triangle mesh export with verified outward normals; import as custom `MeshComponent`. |
| **OBJ** | Export & Import | Multi-object quad/tri mesh preserving component groups (`g wing_main`, `g fuselage`). |
| **glTF 2.0 / GLB** | Export | PBR-ready hierarchical scene with component nodes, normals, and optional custom vertex attributes (`_CP`, `_CF`) for external visualization. |
| **OpenVSP `.vsp3`** | Import & Export | XML parser/writer mapping `WING`, `FUSELAGE`, `POD`, `DUCT`, `PROP` XSec curves & transforms to/from `AircraftModel.Geometry`. |
| **AVL `.avl`** | Export & Import | Lifting surface sections, airfoils, control-surface hinge lines, and reference geometry for direct cross-validation against Mark Drela's AVL. |
| **JSBSim XML** | Export | Exports metrics (`wingarea`, `wingspan`, `chord`, `eyepoint`, `vrp`, `aerorp`), mass/inertia, and control surface ranges. |
| **Selig / Lednicer `.dat`** | Import & Export | Airfoil coordinate files with automatic format detection and normalization. |

---

## 8. Concrete Go Types, Tolerances & Verification Invariants

### 8.1 Core Public Structs & Interfaces (`pkg/geom`)

```go
package geom

import "github.com/cinderflaer/aperture/pkg/math3d"

// Canonical numerical tolerances for geometric operations (SI meters / radians).
const (
    TolGeomDist   = 1e-9  // Vertex welding & coincidence tolerance (1 nm)
    TolKnot       = 1e-12 // NURBS knot equality tolerance
    TolNewton     = 1e-11 // Surface projection / free-surface Newton convergence
    TolArea       = 1e-12 // Degenerate panel/triangle area threshold (m^2)
    TolWatertight = 1e-7  // Edge-matching tolerance for stitched 3D shells
)

type AirfoilSection struct {
    ID             string
    Points         []math3d.Vec2 // Canonical TE-upper -> LE -> TE-lower, x in [0,1]
    UpperCST       []float64     // Optional Kulfan CST weights
    LowerCST       []float64
    Chord          float64       // Dimensional chord (m)
    ThicknessRatio float64       // max(t/c)
    CamberRatio    float64       // max(camber/c)
    TEGap          float64       // Normalized trailing-edge gap
}

type VLMPanel struct {
    ID               uint32
    SurfaceID        uint32
    P0, P1, P2, P3   math3d.Vec3 // LE-in, LE-out, TE-out, TE-in (CAD frame, m)
    BoundA, BoundB   math3d.Vec3 // Quarter-chord bound vortex endpoints (CAD frame, m)
    Collocation      math3d.Vec3 // Three-quarter-chord control point (CAD frame, m)
    Normal           math3d.Vec3 // Unit outward/upward normal
    Area             float64     // Panel area (m^2)
    Chord            float64     // Local panel chord (m)
    SpanStation      float64     // Normalized span eta in [0,1]
    AirfoilID        string
    ControlSurfaceID string      // Empty if fixed surface
    HingeLine        [2]math3d.Vec3
    WakeTEIdx        int32       // >= 0 if trailing-edge panel, -1 otherwise
}

type VLMMesh struct {
    Surfaces []VLMSurface
    Panels   []VLMPanel
}

type Edge struct {
    V0, V1      uint32
    FaceUpper   uint32
    FaceLower   uint32
    WakeBisect  math3d.Vec3
}

type PanelMesh struct {
    Vertices    []math3d.Vec3 // CAD frame (m)
    Faces       [][4]uint32   // Quad (V3 != V2) or Tri (V3 == V2), CCW outward winding
    FaceIsTri   []bool
    Normals     []math3d.Vec3 // Per-face unit outward normal
    Areas       []float64     // Per-face area (m^2)
    TEEdges     []Edge        // Sharp trailing edges for Kutta wake shedding
    ComponentID []uint32      // Per-face component ID
    SurfaceID   []uint32      // Per-face logical surface ID
}

// V&V topological & geometric inspection hooks required by pkg/vv.
func (m *PanelMesh) IsWatertight() bool       { /* ... */ return false }
func (m *PanelMesh) EulerCharacteristic() int { /* ... */ return 0 }
func (m *PanelMesh) WetArea() float64         { /* ... */ return 0 }
func (m *PanelMesh) Volume() float64          { /* ... */ return 0 }

type AreaDistribution struct {
    Mach       float64     // Freestream Mach >= 1.0 (Mach=1.0 gives normal cross-sections)
    RollAngles []float64   // theta in [0, 2*pi) (rad)
    XStations  []float64   // Axial stations in CAD frame (m)
    Areas      [][]float64 // Areas[rollIdx][xIdx] = A(x, theta) (m^2)
    MaxArea    float64     // max A(x) (m^2)
    Length     float64     // Effective axial length (m)
    Volume     float64     // Integrated volume (m^3)
}

// Exact Trimmed NURBS B-Rep & Manufacturing PMI Hooks (consumed directly by pkg/blueprint).
type EdgeCurve struct {
    ID       string
    Curve3D  *NURBSCurve // Exact 3D intersection or boundary curve (CAD frame, m)
    PCurveUV *NURBSCurve // Corresponding 2D parameter-space trim curve in (u,v)
    Sense    bool        // True if oriented along natural parameterization
}

type TrimLoop struct {
    Outer bool        // True for outer boundary loop (CCW in UV), false for hole/cutout (CW)
    Edges []EdgeCurve
}

type BRepFace struct {
    ID          string
    ComponentID string
    Surface     *NURBSSurface // Exact rational NURBS OML/IML or structural face (never faceted)
    Loops       []TrimLoop    // Closed trim loops defining exact face boundaries & cutouts
    OutwardSign int8          // +1 or -1 relative to Su x Sv
    DatumTag    string        // Optional ASME Y14.5 datum label ("A", "B", "C")
    ProfileTol  float64       // Surface profile tolerance band (m), e.g. 0.0005 m (0.5 mm)
    SurfaceRa   float64       // Surface roughness requirement Ra (m), e.g. 1.6e-6 m
    MinGauge    float64       // Local skin/web gauge for DFM validation (m)
}

type BRepSolid struct {
    PartNumber   string
    ComponentID  string
    MaterialSpec string     // e.g. "AMS-4045 (7075-T6)", "BMS 8-276 CFRP"
    Faces        []BRepFace // Closed manifold shell of trimmed NURBS faces
    BBox         math3d.BBox3
}

// ClashResult reports exact geometric interference between internal/external solids for DFM gating.
type ClashResult struct {
    PartA, PartB    string
    PenetrationM    float64     // Maximum overlap depth (m)
    LocationCAD     math3d.Vec3 // Centroid of overlap region (CAD frame, m)
    ClearanceMinM   float64     // Minimum separation distance if non-clashing (m)
}
```

### 8.2 Mandatory Verification Invariants (`pkg/vv` Truth Tests)

Every implementation milestone in `pkg/geom` MUST pass these exact analytical truth tests:
1. **Canonical Primitives**: Sphere ($R=1\;\text{m}$), cylinder, cone, and rectangular/trapezoidal wings match analytical surface area $S_{\text{wet}}$, volume $V$, centroid, and inertia tensor within relative error $< 10^{-4}$.
2. **Watertight Topology**: Every closed lofted component and Boolean-stitched wing-fuselage-tail assembly satisfies `IsWatertight() == true` and `EulerCharacteristic() == 2` per closed shell.
3. **Sears-Haack Body Exact Area Distribution**: A lofted Sears-Haack body of length $L$ and maximum radius $R_{\max}$ reproduces the exact analytical cross-sectional area $A(x) = \pi R_{\max}^2 \left[4\frac{x}{L}\left(1 - \frac{x}{L}\right)\right]^{3/2}$ at $M=1$ within $< 10^{-3}$ relative $L_2$ error.
4. **Wing MAC & Reference Metrics**: Multi-section cranked and swept wings reproduce analytical $S_{\text{ref}}$, $AR$, $\bar{c}$ (MAC), and $(X_{\text{mac}}, Y_{\text{mac}}, Z_{\text{mac}})$ within $< 10^{-10}$.
5. **Fuel Free-Surface Conservation**: For any attitude $(\theta, \phi)$ and fill fraction $f \in [0.05, 0.95]$, the clipped liquid sub-volume matches $f V_{\text{total}}$ within $< 10^{-5}$ and produces monotonic CG travel.
6. **STEP / glTF / AVL Round-Trip**: Exported STEP NURBS surfaces re-evaluate within $< 10^{-6}\;\text{m}$ Hausdorff distance of the internal Aperture NURBS surfaces; AVL export matches VLM panel count and hinge lines 1:1.
