# Aperture Master Plan — 09: Production Blueprints, CAD + PMI & Technical Data Package (TDP) Engine (`pkg/blueprint`)

- **Document ID:** `APERTURE-PLAN-09`
- **Status:** Canonical Engineering Specification (Pre-Implementation Baseline)
- **Owner:** Manufacturing Blueprint, Production CAD & TDP Lead (`lead-mfg`)
- **Go Module:** `github.com/cinderflaer/aperture` (Go 1.26+, pure Go core, zero CGo required for CAD/PDF/DXF/TDP generation)
- **Canonical Coordinate Frame:** `CAD` frame (`+X` aft = Fuselage Station `FS`/`STA`, `+Y` right = Buttock Line `BL`, `+Z` up = Waterline `WL`; right-handed). Internal computations strictly SI (`m`, `kg`, `s`, `rad`, `Pa`, `N`, `N·m`, `K`); drawing presentation supports single or dual dimensioning (`mm` primary / `in` secondary or `in` / `mm`).
- **Provenance Contract:** Every drawing sheet, CAD file, BOM, CMM point cloud, DFM audit, and TDP archive carries `RevisionID` (`"rev:" + hex(sha256(canonical(AircraftModel)))`) and `ProvenanceHash` (`sha256(canonical(RevisionID, SolverID, SolverVersion, SolverConfig, AtmoConfig, Seed))`).

---

## 0. Executive Objective & Normative Standards

Aperture is an industrial-grade aerospace engineering IDE and simulator. Its manufacturing output layer (`pkg/blueprint/...`) is designed to bridge parametric geometry (`pkg/geom`), structural sizing (`pkg/mass`), aerodynamics (`pkg/aero`), and flight dynamics (`pkg/flight`) directly to **shop-floor production with zero manual CAD/drafting cleanup**.

Every exported Technical Data Package (TDP) conforms to the following normative standards:

| Domain | Normative Standard | Scope in `pkg/blueprint` |
|---|---|---|
| Dimensioning & Tolerancing | **ASME Y14.5-2018** / **ISO 1101:2017** | Datum Reference Frames (DRFs), Feature Control Frames (FCFs), MMC/LMC/RFS modifiers, profile/position/orientation/form tolerances |
| Engineering Drawing Practices | **ASME Y14.100**, **ASME Y14.2**, **ASME Y14.24**, **ISO 128** | Sheet formats, title/revision blocks, line-weight hierarchy, projection symbols, section/detail views, drawing numbering |
| Digital Product Definition (MBD/PMI) | **ASME Y14.41-2019**, **ISO 16792** | Semantic PMI embedded in 3D B-Rep STEP AP242 models |
| Exact 3D B-Rep Exchange | **ISO 10303-242 Ed.3 (STEP AP242)**, **ISO 10303-21** | Exact trimmed NURBS B-Rep solids/surfaces, product assembly tree, semantic PMI, material specs |
| Archival Vector Drawings | **ISO 19005-1 (PDF/A-1b)** | Self-contained archival PDFs with embedded fonts, sRGB ICC OutputIntent, XMP metadata, deterministic binary output |
| 2D CAD / CNC Flat Patterns | **AutoCAD DXF AC1032 (R2018)** | Strict aerospace layer taxonomy, closed 1:1 NURBS/polyline cutting contours, bend lines, tooling holes |
| Surface Finish & Texture | **ASME B46.1**, **ISO 1302** | `Ra`/`Rz` roughness symbols, lay direction, machining allowance |
| Technical Data Package | **MIL-DTL-31000B** | Level-3 Production TDP structure, indented BOM, manifest, QA/DFM records, cryptographic integrity |
| Quality & CMM Inspection | **QIF 3.0 (ISO 23952)**, **DMIS 5.3** | Nominal `(X,Y,Z, Nx,Ny,Nz)` point clouds, tolerance bands, datum alignment plans |
| Aerospace Hardware & Stores | **AN / MS / NAS / Hi-Lok / CherryMAX**, **MIL-STD-8591** | Fastener sizing, grip lengths, torque specs, 14"/30" store suspension lugs & swaybraces |
| Materials & Finishes | **AMS / MIL-DTL / ASTM / MMPDS** | Alloy/temper specs, anodize (`MIL-A-8625`), chromate (`MIL-DTL-5541`), primer (`MIL-PRF-23377`), sealant (`AMS-S-8802`) |

---

## 1. Production Drawing Standards & Automated Sheet Layout Engine

### 1.1 Standard Aerospace Sheet Formats & Border Geometry (`pkg/blueprint/standards`)

All sheets are generated in exact millimeters on standard ISO (A-series) or ANSI (C/D/E) borders with microform centering arrows, orientation arrows, trim marks, and an alphanumeric zone grid (`A–H` bottom-to-top along vertical borders, `1–12` left-to-right along horizontal borders):

| Format | Width × Height (mm) | Margin L/R/T/B (mm) | Zone Grid (Rows × Cols) | Title Block W × H (mm) | Primary Use |
|---|---:|---:|---|---:|---|
| **ISO A0** | `1189 × 841` | `20 / 10 / 10 / 10` | `8 (A–H) × 12 (1–12)` | `185 × 65` | Full-aircraft GA, primary wingbox/fuselage assembly |
| **ISO A1** | `841 × 594` | `20 / 10 / 10 / 10` | `6 (A–F) × 8 (1–8)` | `185 × 65` | Structural sub-assemblies, systems routing, kinematics |
| **ISO A2** | `594 × 420` | `20 / 10 / 10 / 10` | `4 (A–D) × 6 (1–6)` | `185 × 55` | Detailed ribs, bulkheads, ply-book sheets |
| **ISO A3** | `420 × 297` | `20 / 10 / 10 / 10` | `4 (A–D) × 6 (1–6)` | `180 × 50` | Brackets, lofting tables, BOM/fastener schedules |
| **ANSI E** | `1117.6 × 863.6` (`44×34 in`) | `25.4 / 12.7 / 12.7 / 12.7` | `8 (A–H) × 12 (1–12)` | `203.2 × 76.2` | US-standard full GA & major structural assemblies |
| **ANSI D** | `863.6 × 558.8` (`34×22 in`) | `25.4 / 12.7 / 12.7 / 12.7` | `4 (A–D) × 8 (1–8)` | `203.2 × 76.2` | US-standard sub-assemblies & ICDs |
| **ANSI C** | `558.8 × 431.8` (`22×17 in`) | `19.05 / 12.7 / 12.7 / 12.7` | `4 (A–D) × 6 (1–6)` | `177.8 × 63.5` | Detail fabrication & CNC flat-pattern sheets |

**Projection Standard:**
- ASME formats (`ANSI C/D/E`) default to **Third-Angle Projection**; ISO formats (`A0–A3`) support configurable **Third-Angle** (aerospace North America/global OEM default) or **First-Angle** (European ISO default).
- The canonical truncated-cone + concentric-circle projection symbol is drawn in the title block at exact geometric proportions (`D = 6mm`, `d = 3mm`, `L = 7.5mm`).

### 1.2 Aerospace Title Block, Revision Block & Provenance Block

Every sheet includes three standardized corner blocks:

1. **Title Block (bottom-right):**
   - `ORGANIZATION / CAGE CODE` (configurable, e.g., `APERTURE / 0A3R0`)
   - `DRAWING TITLE` (e.g., `WINGBOX PRIMARY STRUCTURE — INBOARD STATION FS 2.400 TO FS 5.800`)
   - `DRAWING NUMBER` (`AS-<PROGRAM>-<ATA_CHAPTER>-<SHEET_SET>-<SEQ>`, e.g., `AS-FX01-57-03-001`)
   - `PART NUMBER` (matching BOM root or detail part P/N)
   - `REVISION` (`A`, `B`, ... or `01`, `02`), `RELEASE STATUS` (`PRODUCTION RELEASE` / `PROTOTYPE WAIVER` / `PRELIMINARY — NOT FOR MFG`)
   - `SCALE` (primary sheet scale, e.g., `1:10` or `1:1`), `UNITS` (`MM [IN]` or `IN [MM]`), `PROJECTION` (symbol)
   - `MASS (CALC)` (in `kg` & `lb`) and `CG (FS / BL / WL)`
   - `MATERIAL & SPEC` (e.g., `AL 7075-T651 PLATE PER AMS 4078` or `IM7/8552-1 CFRP PREPREG PER BMS 8-276`)
   - `FINISH / SURFACE TREATMENT` (e.g., `SULFURIC ACID ANODIZE MIL-A-8625 TYPE II CL 1 + EPOXY PRIMER MIL-PRF-23377`)
   - `GENERAL TOLERANCES` (unless otherwise specified: `.X ±0.5`, `.XX ±0.15`, `.XXX ±0.05`, `ANGLES ±0.5°`, `SURFACE FINISH Ra 1.6 µm`, `BREAK SHARP EDGES 0.25–0.50`)
   - `SHEET X OF Y`
   - `CRYPTOGRAPHIC PROVENANCE`: truncated `RevisionID` (`rev:a1b2c3d4e5f6`), `ProvenanceHash` (`sha256:...`), `DFM Gate: PASS (0 BLOCKS)`, and an embedded vector **DataMatrix / QR code** encoding `{rev, provenance, dwg, sheet, dfm_hash}` for shop-floor tablet verification.
2. **Revision History Block (top-right):** Columns `REV | ZONE | DESCRIPTION OF CHANGE | REVISION_ID | DATE | APPROVED`.
3. **General Engineering Notes Block (top-left or above title block):** Numbered manufacturing notes (`1. INTERPRET DRAWING PER ASME Y14.5-2018. 2. ALL DIMENSIONS APPLY AFTER FINISH...`).

### 1.3 Pure-Go Vector Engine & Deterministic Exporters (`pkg/blueprint/vector`)

All drawings are authored into a single pure-Go 2D vector Intermediate Representation (`SheetDocument`), which is rendered identically to **PDF/A-1b**, **DXF AC1032 (R2018)**, **SVG 1.1**, and the **Native Gio Blueprint Studio UI**.

#### Line-Weight & Line-Type Hierarchy (ISO 128 / ASME Y14.2)

| Layer Name | Stroke Width (mm) | Pattern (mm on/off) | PDF/SVG Color (Print / Screen) | DXF Color (ACI) | Purpose |
|---|---:|---|---|---|---|
| `OML_VISIBLE` | `0.50` | Continuous | `#000000` / `#E6EDF3` | `7` (White/Black) | External OML & primary visible part contours |
| `IML_VISIBLE` | `0.35` | Continuous | `#000000` / `#C9D1D9` | `7` | Internal visible edges, ribs, spars, webs |
| `HIDDEN` | `0.25` | Dashed `3.0 / 1.5` | `#333333` / `#8B949E` | `8` (Gray) | Hidden internal edges & obscured features |
| `CENTERLINE` | `0.18` | Chain `10.0 / 1.5 / 2.0 / 1.5` | `#1F4E79` / `#58A6FF` | `1` (Red) | Axes of symmetry, bore centers, hinge lines |
| `DATUM_GRID` | `0.18` | Long chain `16.0 / 2.0 / 2.0 / 2.0` | `#2E75B6` / `#388BFD` | `5` (Blue) | FS / BL / WL aircraft station grid lines |
| `SECTION_CUT` | `0.70` | Phantom `12.0 / 2.0 / 2.0 / 2.0 / 2.0 / 2.0` | `#000000` / `#F0883E` | `3` (Green) | Cutting-plane lines & viewing direction arrows |
| `DIM_GDT` | `0.18` | Continuous | `#000000` / `#79C0FF` | `4` (Cyan) | Dimensions, extension lines, leaders, FCFs, datums |
| `HATCH` | `0.18` | Material-specific | `#555555` / `#6E7681` | `9` (Lt Gray) | Cross-section material hatching (Al/Ti/Steel/CFRP/Honeycomb) |
| `CUT_PROFILE_1TO1` | `0.25` | Continuous | `#000000` / `#3FB950` | `3` (Green) | Exact 1:1 CNC laser/waterjet/router cut boundaries |
| `BEND_LINE` | `0.25` | Dashed `5.0 / 2.0` | `#B00020` / `#F85149` | `1` (Red) | Sheet-metal bend centerlines (UP solid-dash / DOWN double-dash) |
| `BEND_RELIEF` | `0.25` | Continuous | `#000000` / `#D29922` | `2` (Yellow) | Bend relief notches & lightening hole flanges |
| `TOOLING_HOLE` | `0.25` | Continuous | `#6A1B9A` / `#BC8CFF` | `6` (Magenta) | 3-2-1 jig alignment & tooling pin bores |
| `PLY_BOUNDARY` | `0.25` | Continuous | `#00695C` / `#39D353` | `30` (Orange) | Composite ply cut profiles & rosette orientation arrows |
| `CORE_CHAMFER` | `0.25` | Dashed `4.0 / 2.0` | `#E65100` / `#FFA657` | `40` | Honeycomb/foam core ramp & splice boundaries |
| `FASTENER_CALLOUT` | `0.18` | Continuous | `#000000` / `#A5D6FF` | `4` (Cyan) | Fastener center marks, pitch callouts, symbols |
| `TITLE_BLOCK` | `0.50` / `0.25` | Continuous | `#000000` / `#E6EDF3` | `7` | Sheet border, zone ticks, title & revision tables |
| `DFM_FLAG` | `0.35` | Continuous | `#D32F2F` / `#FF7B72` | `1` (Red) | Optional DFM violation overlay (suppressed on clean prod print) |

#### Pure-Go Exporter Implementation Details

1. **PDF/A-1b (`pkg/blueprint/vector/pdfa.go`):**
   - Pure Go writer emitting PDF 1.4 conforming strictly to **ISO 19005-1 (PDF/A-1b)**:
     - Binary header `%PDF-1.4\n%\xE2\xE3\xCF\xD3\n`.
     - Embedded `sRGB` ICC profile stream referenced via `/OutputIntents` (`/S /GTS_PDFA1`).
     - Complete XMP metadata stream (`pdfaid:part=1`, `pdfaid:conformance=B`, `dc:title`, `xmp:CreatorTool=Aperture`, custom `aperture:RevisionID` and `aperture:ProvenanceHash`).
     - **Embedded Fonts:** Built-in ISO 3098-B technical lettering TrueType subset (embedded as CIDFontType2 with `/ToUnicode` CMap) plus pure-vector Hershey/ISO-3098 stroke fallback for GD&T geometric symbols (`⌖`, `⏥`, `⌒`, `⌓`, `∥`, `⊥`, `∠`, `◎`, `↗`, `⌰`, `Ⓜ`, `Ⓛ`, `Ø`, `±`, `°`, `⌴`, `⌵`, `↧`).
     - Zero transparency (`/CA 1`, `/ca 1`, no SMask) as mandated by PDF/A-1b; exact cubic Bézier curves (`c` operator) for projected NURBS arcs/splines; deterministic object numbering and fixed `/CreationDate` / `/ModDate` derived from build/revision metadata for bit-for-bit reproducible SHA-256 hashes.
2. **DXF AC1032 / R2018 (`pkg/blueprint/vector/dxf.go`):**
   - Pure Go ASCII DXF writer emitting `HEADER` (`$ACADVER = AC1032`, `$INSUNITS = 4` mm or `1` in, `$MEASUREMENT = 1` metric), `TABLES` (`LTYPE`, `LAYER`, `STYLE`, `DIMSTYLE`), `BLOCKS` (GD&T symbols, title block, fastener symbols), and `ENTITIES`.
   - Exact NURBS curves emitted as native `SPLINE` entities (degree, knot vector, control points, rational weights); closed 1:1 CNC profiles emitted as closed `LWPOLYLINE` (with bulge arcs) or closed `SPLINE` entities with verified `<= 1e-6 m` endpoint closure and zero duplicate segments.
3. **SVG 1.1 (`pkg/blueprint/vector/svg.go`):**
   - Millimeter-scaled `viewBox="0 0 W H"`, structured `<g id="layer_OML_VISIBLE">` groups, exact `<path>` with cubic Bézier segments, and embedded `<metadata>` block with `RevisionID` and `ProvenanceHash`.

### 1.4 Automated Exact Orthographic Projection & Hidden-Line Removal (HLR) Engine (`pkg/blueprint/hlr`)

Faceting NURBS surfaces into coarse triangles produces visibly jagged blueprints. Aperture's HLR engine operates directly on the exact trimmed NURBS B-Rep (`pkg/geom.BRepSolid`) and internal structural solids:

1. **Projection Camera & View Matrix:**
   - Standard orthographic views defined in CAD frame (`+X` aft, `+Y` right, `+Z` up):
     - `Top (Planform)`: view direction `(0, 0, -1)`, screen `+U = +X`, `+V = -Y` (or aircraft nose-left/nose-up per sheet convention).
     - `Side (Port Elevation)`: view direction `(0, +1, 0)`, screen `+U = +X`, `+V = +Z`.
     - `Front (Nose View)`: view direction `(+1, 0, 0)`, screen `+U = -Y`, `+V = +Z`.
     - `Isometric (3/4)`: view direction `(-1, -1, -1)/sqrt(3)`.
     - `Auxiliary / Normal-to-Plane`: arbitrary orthonormal basis `(U, V, ViewDir)` for swept spars, canted ribs, or hinge axes.
2. **Exact Curve Extraction:**
   - **Topological B-Rep Edges:** Every `EdgeCurve` on `TrimLoop`s (wing LE/TE, root/tip closures, rib/spar flanges, cutout perimeters, bore rims).
   - **Analytic Silhouette Curves:** For each smooth `NURBSSurface` $\mathbf{S}(u,v)$ with unit normal $\mathbf{N}(u,v)$, solve the silhouette locus $f(u,v) = \mathbf{N}(u,v)\cdot \mathbf{V} = 0$ via adaptive quadtree subdivision of the $(u,v)$ parameter domain + marching squares + Newton-Raphson refinement to $|f(u,v)| < 10^{-9}$, yielding exact projected silhouette splines.
   - **Planar Section Cut Curves:** For section views defined by plane $\Pi: \mathbf{n}\cdot(\mathbf{p}-\mathbf{p}_0)=0$, compute exact plane-NURBS intersection loops, classify solid interiors via odd-even winding in $\Pi$, and generate closed hatch polygons tagged with each cut component's material hatch pattern.
3. **Exact Visibility & Hidden-Line Classification:**
   - Project all extracted 3D curves into 2D view space and approximate to adaptive cubic Bézier spans (chordal deviation $\le 0.01\text{ mm}$ on paper).
   - Compute all 2D curve-curve self/mutual intersections using a sweep-line Bentley-Ottmann / R-tree spatial index and split curves at intersection parameters $t_k$.
   - For each elementary sub-span, evaluate its 3D midpoint $\mathbf{p}_{\text{mid}}$ and cast an exact visibility ray $\mathbf{r}(s) = \mathbf{p}_{\text{mid}} - s\mathbf{V}$ ($s > \varepsilon$) against the BVH of exact trimmed NURBS surfaces (Newton-Raphson surface-ray solver on leaf patches).
   - Classify each span as `VISIBLE` (`OML_VISIBLE` / `IML_VISIBLE`) or `HIDDEN` (`HIDDEN`), merging contiguous spans of identical visibility and layer into minimal smooth splines.
   - Detail views (`DETAIL A, SCALE 4:1`) clip all 2D curves against a circular boundary and re-run local dimension placement at magnified scale.

### 1.5 Automated Collision-Free Sheet Layout, Dimensioning & GD&T Placement (`pkg/blueprint/layout`)

To guarantee **zero manual touchups**, every sheet runs a deterministic 4-stage layout pipeline:

1. **Stage 1 — View Packing & Scale Selection:**
   - Compute exact 2D bounding boxes of required views for the sheet.
   - Select the largest standard scale from `[2:1, 1:1, 1:2, 1:5, 1:10, 1:20, 1:25, 1:50, 1:100, 1:200]` that fits all views + reserved dimension margins (`>= 25mm` per side) + tables inside the printable zone outside Title/Revision/Notes blocks, preserving strict orthographic projection alignment (`Front.V == Side.V`, `Front.U == Top.U`).
   - If a drawing set exceeds a single sheet's legibility threshold (minimum feature spacing `< 2.5mm` on paper), automatically paginate to `Sheet X of Y` with match-line callouts (`MATCH LINE STA 4.200 — SEE SHEET 2`).
2. **Stage 2 — Dimension Extraction & De-Duplication:**
   - Generate candidate dimensions from semantic geometry features: overall envelope (`L, b, H`), FS/BL/WL datum stations, rib/spar spacing, hole diameters & 2D coordinates, bend radii, thickness callouts.
   - Enforce ASME Y14.5 non-overdimensioning: if a chain sums to an overall dimension, mark the least-critical span as reference `(REF)` or omit it.
   - Group aligned features into **ordinate datum dimensions** (preferred for aerospace stations FS/BL/WL and rib/fastener pitch arrays) or **tiered baseline dimensions** with `8mm` minimum tier spacing.
3. **Stage 3 — Collision-Free Label, Dimension & Balloon Placement:**
   - Maintain a 2D occupancy grid + R-tree (`OccupancyIndex`) seeded with all visible/hidden view geometry, borders, title block, and tables.
   - Place each dimension text, GD&T Feature Control Frame, datum triangle, and BOM balloon via candidate slot scoring:
     $$C(\mathbf{x}) = w_{\text{ovl}}\cdot \text{OverlapArea}(\mathbf{x}) + w_{\text{cross}}\cdot \text{LeaderCrossings}(\mathbf{x}) + w_{\text{dist}}\cdot \|\mathbf{x} - \mathbf{x}_{\text{anchor}}\| + w_{\text{align}}\cdot \text{GridSnapPenalty}(\mathbf{x})$$
   - Run 2-opt leader uncrossing on all callout balloons around each view perimeter so zero leader lines cross.
   - Verify post-placement invariant: `OverlapArea == 0` for all text/FCF/balloon bounding boxes against geometry and each other; if any text cannot fit in-place, automatically trigger a magnified Detail View or move the text outside the extension lines with a leader.
4. **Stage 4 — ASME Y14.5-2018 GD&T Frame Synthesis:**
   - Programmatically assemble exact GD&T Feature Control Frames from `pkg/geom.ToleranceMetadata` and part class rules:
     - **OML Surfaces:** `| ⌓ | 0.25 | A | B | C |` (Profile of a surface `0.25mm` bilateral to primary aircraft datum frame `[A|B|C]`, or tighter `0.10mm` on laminar airfoil LE).
     - **Structural Datum Bores / Lug Holes:** `| ⌖ | Ø0.05 Ⓜ | A | B Ⓜ | C |` with `H7` bore fit and `Ra 0.8 µm` finish.
     - **Control Surface Hinge Axes:** `| ◎ / ⌖ | Ø0.08 | D |` coaxial across all hinge brackets along hinge axis datum `D`.
     - **Spar Web / Bulkhead Mating Flanges:** `| ⏥ | 0.10 |` flatness and `| ⊥ | 0.15 | A |` perpendicularity.

---

## 2. Complete Multi-Sheet Production Drawing Set (`pkg/blueprint/sheets`)

Every full-aircraft TDP generates **7 comprehensive Sheet Sets** automatically from the `AircraftModel`, `StructuralSizingResult`, `AeroDB`, and `MassReport`:

### Sheet Set 1 — General Arrangement (GA) & Datum Control (`sheets/ga.go`)
- **Views:** 3-view orthographic (Top Planform, Port Side Elevation, Nose Front View) + 3/4 Isometric view.
- **Datum Grid:** Full aircraft `FS` (X), `BL` (Y), `WL` (Z) reference grid ticks and primary Aircraft Datum Reference Frame (`A = WL 0.000`, `B = BL 0.000`, `C = FS 0.000`).
- **Principal Geometry & Mass/Balance Table:** Span $b$, Length $L$, Height $H$, Wing Area $S_{\text{ref}}$, Aspect Ratio $AR$, Taper $\lambda$, Sweep $\Lambda_{c/4}$, Dihedral $\Gamma$, MAC $\bar{c}$ & LEMAC `(FS, BL, WL)`, MTOW, OEW, Max Fuel, CG range (`%MAC` fwd/aft limits), Neutral Point (`%MAC`), Static Margin range.
- **Ground & Gear Clearance Diagram:** Static ground line, tail-strike rotation angle $\theta_{\text{tail}}$, wingtip bank clearance angle, prop/nacelle ground clearance, tricycle/taildragger turnover angle ($\le 63^\circ$ check), and jacking/hoisting hardpoint stations.
- **Flight Envelope Summary:** Design speeds ($V_S, V_A, V_C, V_D, M_{MO}$), limit load factors ($+n_{\max}, -n_{\min}$), service ceiling, and design basis (`FAR-23 / FAR-25 / MIL-A-8861`).

### Sheet Set 2 — Master Lofting & OML/IML Tables (`sheets/loft.go`)
- **Airfoil Ordinate Tables:** For every wing, horizontal tail, vertical tail, and canard defining station (and every structural rib station):
  - Exact normalized coordinates `(x/c, z_upper/c, z_lower/c)` (minimum 61 stations cosine-clustered at LE/TE) AND exact dimensional CAD coordinates `(FS, BL, WL)` in `mm` and `in`.
  - Leading-edge radius $R_{LE}$, trailing-edge finite thickness $t_{TE}$, chord $c$, twist $\theta_{\text{twist}}$, dihedral offset, and exact front/rear spar intersection points `(x_spar/c, z_upper, z_lower, web_height)`.
- **Fuselage & Nacelle Station Cross-Sections:** Stacked half-breadth / body-plan views at every master loft station (`FS_0 .. FS_N`), with exact `(BL, WL)` table, keel/crown/chine loci, canopy/windshield tangency stations, and curve-fit verification tolerance (`max_deviation <= 0.05 mm` against NURBS OML).
- **IML Offset Verification:** Explicit OML-to-IML skin thickness offset callouts at every zone so tooling molds (female OML vs male IML) are unambiguous.

### Sheet Set 3 — Primary Structural Arrangement (`sheets/structure.go`)
- **Wingbox & Empennage Structure:** Exploded + assembled structural layout showing front/rear/auxiliary spars, ribs (solid, truss, flanged-web, fuel-baffle, actuator-mount), stringers/longerons, and upper/lower skin panels.
- **Fuselage Structure:** Frame/bulkhead station schedule (`FS`), longeron waterline/buttline loci, pressure bulkhead dome geometry, floor beams, wing carry-through box, and landing-gear keel beams.
- **Load & Margin Traceability:** Every structural member carries an explicit tag referencing `pkg/mass.StructuralSizingResult` (e.g., `RIB-W-04 | AL 7075-T6 | t=2.03mm | MoS=+0.28 (ULT LC-03)`).
- **Cutout Reinforcement & Fastener Grid:** Inspection access panels, fuel-filler ports, and landing-gear cutouts automatically receive stepped/tapered doubler plates with rivet/Hi-Lok pitch patterns validated for `e >= 2.0D` edge distance and `4.0D <= p <= 8.0D` pitch.

### Sheet Set 4 — Shop-Floor 1:1 Fabrication & CNC Flat-Pattern Drawings (`sheets/flatpattern.go`, `pkg/blueprint/flatpattern`)
- **Per-Part Fabrication Sheets:** Generated for every sheet-metal and machined detail part (every rib, spar web, spar cap, bulkhead, gusset, clip, bracket, and developable skin panel).
- **Orthographic + 1:1 Flat Pattern:** Formed 3D part orthographic views + exact 1:1 unfolded flat pattern (exported both on the PDF sheet and as standalone 1:1 DXF files in `04_CNC_FLAT_PATTERNS/`).
- **Exact Sheet-Metal Unfolding Mathematics:**
  - Bend Allowance: $BA = \theta_{\text{rad}} \cdot (R_{\text{inside}} + K \cdot t)$, where $K$-factor is lookup-driven by alloy/temper and $R/t$ ratio (default `K = 0.33` for $R/t < 1$, `0.40` for $1 \le R/t < 2$, `0.45` for $2 \le R/t < 4$, `0.50` for $R/t \ge 4$, or exact DIN 6935 compensation).
  - Bend Deduction: $BD = 2(R_{\text{inside}} + t)\tan(\theta/2) - BA$.
  - Every bend line labeled with direction (`UP` / `DOWN`), bend angle (`90.0° ±0.5°`), inside bend radius (`R3.2`), and K-factor used.
- **Shop-Floor Features:**
  - **Bend Relief Notches:** Rectangular or obround relief cutouts at flange intersections (`width >= t`, `depth >= R_inside + t`).
  - **Flanged Lightening Holes:** Circular/obround weight-reduction cutouts with `45°` or `60°` stiffening flange callout, bead height, and minimum web ligament clearance (`>= 1.5×` flange height).
  - **3-2-1 Tooling / Jig Alignment Holes:** Automatic placement of two precision reamed datum pin holes (`Ø6.000 H7`, labeled `TOOLING DATUM A/B`) on every rib/bulkhead/spar web for assembly jig fixturing.
  - **Rolling Grain Direction Arrow:** Explicit sheet rolling grain arrow (`GRAIN DIRECTION — BEND AXIS PERPENDICULAR TO GRAIN`) enforced during nesting.
- **Automated 2D Sheet Nesting (`flatpattern/nest.go`):**
  - Groups flat patterns by `(MaterialSpec, Thickness)` onto standard aerospace sheet stock (`1219×2438mm` / `48×96in` or `1219×3658mm` / `48×144in`).
  - Uses deterministic Bottom-Left-Fill + No-Fit-Polygon (NFP) placement respecting kerf clearance (`kerf = 1.5mm` waterjet / `0.3mm` laser / `6.35mm` CNC router), border trim (`12.7mm`), and grain-direction orientation lock (`0°/180°` only for bend-critical parts).
  - Outputs nested sheet cutting DXFs + material utilization report (`utilization %` & scrap weight).

### Sheet Set 5 — Composite Ply-Book & Autoclave Layup Manufacturing Pack (`sheets/plybook.go`, `pkg/blueprint/composite`)
- **Ply Table & Stacking Sequence:** Full laminate table (`Ply #`, `Material Spec` e.g. `IM7/8552 190 gsm UD` or `T300 3K PW`, `Orientation [0°/+45°/-45°/90°]`, `Cured Ply Thickness (mm)`, `Zone`, `Area (m²)`, `Mass (kg)`).
- **Rosette Fiber Orientation Datum:** Explicit 0° reference vector projected onto the 3D mold surface (e.g., `0° PARALLEL TO WING FRONT SPAR ELASTIC AXIS`) with a visual rosette symbol on every ply sheet.
- **Ply-by-Ply 1:1 Flat-Pattern Outlines:** Geodesic/kinematic draping solver flattens curved OML plies to 2D cut-table DXF outlines for automated CNC ply cutters (Gerber/Lectra), flagging shear-locking angle exceeding `±15°` and automatically inserting dart cuts where required.
- **Ply Drop-Off & Core Geometry:**
  - Verifies ply drop-off ramp ratio `<= 1:20` (configurable to `1:30` for primary structure) with staggered drop-off sequence (never dropping adjacent plies at the same station; outer cover plies continuous).
  - Honeycomb (`Nomex HRH-10` / `Al 5052`) or structural foam (`Rohacell 71IG`) core chamfer zones (`20°–30°` ramp angle), core-splice foaming adhesive (`EA 9696` / `FM 410`) callouts, and potted insert zones at bolted joints.
- **Bagging & Autoclave Cure-Cycle Specification:** Schematic bagging stackup (mold + release film + peel ply + laminate + perforated release + breather + vacuum bag + sealant tape + thermocouples) and exact time-temperature-pressure-vacuum ramp table (e.g., `2°C/min` to `110°C` dwell `60 min`, ramp to `177°C ±3°C` at `690 kPa (100 psi)` autoclave pressure for `120 min`, cool `<= 3°C/min`).
- **NDI Inspection Map:** Zoned ultrasonic C-scan / phased-array inspection map specifying attenuation limits (`<= 6 dB` monolithic, `<= 12 dB` sandwich) and max allowable void/delamination diameter per zone.

### Sheet Set 6 — Mechanical Kinematics & Interface Control Drawings (ICDs) (`sheets/kinematics.go`)
- **Control Surface Hinge & Linkage ICDs:** Hinge line coordinates `(FS, BL, WL)`, coaxiality GD&T across hinge brackets, spherical bearing / clevis stackup tolerances, pushrod/bellcrank/servo-actuator geometry, mechanical hard stops (`±max_deflection + 1.5°`), and **swept 3D clearance envelopes** across full deflection (`de, da, dr, df, dle, dsb`) combined with maximum limit-load structural flexure from `pkg/mass` (proving zero binding/clash).
- **Landing Gear & Retraction Bay ICD:** Main/nose gear trunnion axes, drag/side brace geometry, oleo strut stroke (extended / static / compressed), tire growth envelope (`+4%` centrifugal/thermal growth per TSO-C62), and swept retraction clearance inside wheel well.
- **Propulsion & Firewall ICD:** Engine mount isolator coordinates, thrust line datum, stainless/titanium firewall boundary, intake lip & diffuser station ICD, and exhaust/nozzle thermal clearance envelope.
- **Pylon & Hardpoint ICD (if equipped):** MIL-STD-8591 `14-inch` and `30-inch` suspension lug geometry, swaybrace pad coordinates, umbilical connector datum, and store separation clearance envelope.

### Sheet Set 7 — Systems Installation & Harness/Plumbing Routing (`sheets/systems.go`)
- **Fuel System Installation:** Wet-wing integral tank bays, slosh baffles with flapper/drain mouseholes, fay-surface & fillet sealant callouts (`AMS-S-8802 Class B-2`), low-point sumps, fuel quantity probe stations, boost pumps, and vent/surge tank routing.
- **Hydraulic, Pneumatic, ECS & Electrical Routing:** 3D spline routing envelopes with clamp spacing (`<= 300mm` tubing, `<= 450mm` harnesses), minimum bend radius (`R >= 3D` rigid tubing, `>= 6D` shielded wire bundles), and mandatory physical separation rules (`>= 50mm` fuel lines from high-current power buses; `>= 25mm` hydraulic from primary flight-control cables).
- **Air Data & Sensor Placement:** Pitot-static tubes, AoA vanes, OAT probe, and GNSS/transponder antennas with exact `(FS, BL, WL)` datums, local skin flushness tolerance (`±0.10mm`), and static-port smooth-zone callouts (`>= 150mm` radius free of fasteners/steps).
- **Avionics Rack & Thermal ICD:** ARINC 404A / ARINC 600 ATR tray envelopes, CG/mass, cooling airflow/duct interface, and bonding/grounding strap points (`<= 2.5 mΩ`).

---

## 3. Exact B-Rep CAD + Semantic PMI & CNC Exchange (`pkg/blueprint/cad`)

### 3.1 Pure-Go STEP AP242 Ed.3 Exporter (`pkg/blueprint/cad/step_ap242.go`)

Aperture includes a **100% pure-Go ISO 10303-21 / ISO 10303-242 Ed.3 writer** (zero OpenCASCADE/CGo dependency) that exports exact trimmed NURBS B-Rep geometry directly from `pkg/geom`:

- **File Header:** `FILE_SCHEMA(('AP242_MANAGED_MODEL_BASED_3D_ENGINEERING_MIM_LF { 1 0 10303 442 1 1 4 }'));` with `FILE_DESCRIPTION` embedding `RevisionID` and `ProvenanceHash`.
- **Assembly Product Structure Tree:**
  - `PRODUCT`, `PRODUCT_DEFINITION_FORMATION`, `PRODUCT_DEFINITION`, `PRODUCT_DEFINITION_SHAPE` per assembly and detail part.
  - `NEXT_ASSEMBLY_USAGE_OCCURRENCE` (NAUO) + `ITEM_DEFINED_TRANSFORMATION` (`AXIS2_PLACEMENT_3D`) positioning every rib, spar, skin, bulkhead, bracket, and sub-assembly in the master `CAD` frame.
- **Exact Trimmed NURBS B-Rep Solids (NO Faceted Triangles for OML/IML):**
  - `ADVANCED_BREP_SHAPE_REPRESENTATION` -> `MANIFOLD_SOLID_BREP` -> `CLOSED_SHELL` -> `ADVANCED_FACE` -> `FACE_OUTER_BOUND` / `FACE_BOUND` -> `EDGE_LOOP` -> `ORIENTED_EDGE` -> `EDGE_CURVE` -> `VERTEX_POINT`.
  - Surfaces written as exact `B_SPLINE_SURFACE_WITH_KNOTS` (or complex entity `(BOUNDED_SURFACE() B_SPLINE_SURFACE(...) B_SPLINE_SURFACE_WITH_KNOTS(...) GEOMETRIC_REPRESENTATION_ITEM() RATIONAL_B_SPLINE_SURFACE(...) REPRESENTATION_ITEM('') SURFACE())` for rational NURBS with non-unit weights).
  - Analytic primitives (`PLANE`, `CYLINDRICAL_SURFACE`, `CONICAL_SURFACE`, `TOROIDAL_SURFACE`) emitted natively for flat webs, drilled holes, and bend fillets to maximize downstream CAM feature recognition!
- **Embedded Semantic PMI (ASME Y14.41 / AP242):**
  - Datums: `DATUM`, `DATUM_FEATURE`, `DATUM_SYSTEM`, `DATUM_REFERENCE_COMPARTMENT`, `DATUM_REFERENCE_ELEMENT`.
  - Geometric Tolerances: `SURFACE_PROFILE_TOLERANCE`, `POSITION_TOLERANCE`, `FLATNESS_TOLERANCE`, `PERPENDICULARITY_TOLERANCE`, `PARALLELISM_TOLERANCE`, `CONCENTRICITY_TOLERANCE`, linked directly to target `ADVANCED_FACE` entities via `GEOMETRIC_ITEM_SPECIFIC_USAGE` and `SHAPE_ASPECT`.
  - Material & Appearance: `PROPERTY_DEFINITION` + `DESCRIPTIVE_REPRESENTATION_ITEM` (AMS/MIL alloy spec) and `STYLED_ITEM` / `COLOUR_RGB` per structural subsystem.
- **Deterministic Entity Numbering:** Sequential `#10, #20, #30...` allocated by deterministic depth-first traversal of sorted component IDs, with canonical `%.9g` floating-point formatting.

### 3.2 CNC DXF, IGES, Wind-Tunnel 3MF/STL & OpenVSP Exchange

| Format | Package File | Key Capabilities |
|---|---|---|
| **DXF AC1032 (R2018)** | `pkg/blueprint/vector/dxf.go` | 1:1 CNC flat patterns & multi-view sheets; strict layer taxonomy; closed `LWPOLYLINE`/`SPLINE` loops with verified CCW outer / CW inner winding for CAM kerf compensation |
| **IGES 5.3** | `pkg/blueprint/cad/iges.go` | Legacy CAM fallback: Entity `128` (Rational B-Spline Surface), `126` (Rational B-Spline Curve), `144` (Trimmed Parametric Surface), `110`/`100` (Lines/Arcs) |
| **STL / 3MF + Wind-Tunnel Sting Cavity** | `pkg/blueprint/cad/windtunnel.go` | Watertight triangulated mesh (binary STL & 3MF with material/color metadata) plus automated **Wind-Tunnel Rapid-Prototyping Model Generator**: scales OML by user scale factor $s$, enforces minimum printable TE thickness, splits fuselage along internal balance parting plane, performs boolean subtraction of a standard cylindrical/tapered internal strain-gauge **sting-mount cavity**, adds alignment dowel-pin bores (`Ø3.0mm`), and optionally routes internal static pressure-tap channels (`Ø1.0mm`) to specified $(x/c, y/b)$ tap stations |
| **OpenVSP `.vsp3`** | `pkg/blueprint/cad/vsp3.go` | Cross-tool geometry interoperability exporting wings, fuselages, nacelles, and control surfaces |

---

## 4. Production BOM, Fastener Schedule, DFM Release Gate & CMM QA Pack

### 4.1 Indented Multi-Level Assembly BOM (`pkg/blueprint/bom/bom.go`)

Exports deterministic **CSV**, **JSON**, and **PDF/A-1b** BOM tables:

```go
type BOMItem struct {
    Level           int     `json:"level"`            // 0 = Aircraft, 1 = Major Assy, 2 = Sub-Assy, 3 = Detail Part
    ItemNumber      string  `json:"item_number"`      // e.g. "1.2.4"
    PartNumber      string  `json:"part_number"`      // e.g. "AS-FX01-57-104-01"
    Revision        string  `json:"revision"`         // e.g. "A"
    Description     string  `json:"description"`      // e.g. "RIB, WING INBOARD STA 3.200"
    QuantityPerAssy int     `json:"qty_per_assy"`
    TotalQuantity   int     `json:"total_qty"`
    MakeOrBuy       string  `json:"make_or_buy"`      // "MAKE" | "BUY" | "COTS"
    MaterialSpec    string  `json:"material_spec"`    // e.g. "AL 7075-T651 AMS 4078"
    RawStockForm    string  `json:"raw_stock_form"`   // e.g. "PLATE 25.4 x 320 x 860 mm"
    FinishedMassKg  float64 `json:"finished_mass_kg"`
    RawStockMassKg  float64 `json:"raw_stock_mass_kg"`
    BuyToFlyRatio   float64 `json:"buy_to_fly_ratio"` // RawStockMassKg / FinishedMassKg
    FinishSpec      string  `json:"finish_spec"`      // e.g. "MIL-A-8625 TYPE II + MIL-PRF-23377"
    ProcessRouting  []string `json:"process_routing"` // e.g. ["5-AXIS CNC", "DEBURR", "CMM", "ANODIZE", "PRIME"]
    DrawingRef      string  `json:"drawing_ref"`      // e.g. "AS-FX01-57-04-012"
    StructuralMoS   *float64 `json:"structural_mos,omitempty"`
}
```

### 4.2 Automated Fastener & Hardware Schedule (`pkg/blueprint/bom/fasteners.go`)

Consumes `pkg/mass.FastenerJointLoad` (ultimate shear $V_u$, tension $T_u$, joint stack-up thickness $t_{\text{stack}}$, connected sheet materials/gauges, accessibility flag: two-sided vs blind) and automatically selects flight-qualified aerospace hardware:

1. **Fastener Family Selection:**
   - Primary structural shear (two-sided access): **Hi-Lok** (`HL18PB` Ti-6Al-4V pin + `HL70` Al collar, or `HL19PB` flush 100°).
   - Primary structural tension/removable: **NAS6604–NAS6610** hex bolts or **NAS1304** shear bolts with **MS21042** self-locking nuts + **NAS1149** washers.
   - Sheet-metal skin-to-rib/stringer (two-sided): **MS20470AD** universal head or **MS20426AD** 100° flush solid rivets.
   - Blind access: **CherryMAX** (`CR3213` universal / `CR3212` 100° flush).
2. **Sizing & Grip Calculation:**
   - Selects minimum nominal diameter $D$ satisfying both fastener shear allowable ($V_u \le P_{\text{sh,allow}}$), sheet bearing allowable ($V_u \le F_{bru}\cdot D\cdot t_{\min}$), and shear-tension interaction $(V_u/P_{\text{sh}})^2 + (T_u/P_t)^2 \le 1.0$.
   - Computes exact grip dash number: $\text{GripDash} = \lceil t_{\text{stack}} / 1.5875\text{ mm} \rceil$ (1/16-inch increments), hole diameter tolerance (interference/transition/clearance), installation torque (`N·m` & `in·lbf`), and wet-sealant (`AMS-S-8802`) requirement inside fuel bays.

### 4.3 Automated DFM (Design for Manufacturability) Release Gate (`pkg/blueprint/dfm`)

Before any TDP can be stamped `PRODUCTION RELEASE`, `dfm.Validate(ctx, model, sizing, opts)` executes **24 deterministic manufacturability checks**. Any `HARD_BLOCK` violation blocks production release (unless explicitly overridden to `PROTOTYPE_WAIVER` with signed rationale).

| Rule ID | Category | Check & Mathematical Predicate | Severity |
|---|---|---|---|
| `DFM-001` | Sheet Metal | Minimum inside bend radius $R_{\text{in}} \ge R_{\min}(\text{alloy}, \text{temper}, t)$ (e.g., `AL 2024-T3: 3.0t`, `AL 7075-T6: 4.0t`, `AL 6061-T6: 1.5t`, `Ti-6Al-4V: 5.0t`) | `HARD_BLOCK` |
| `DFM-002` | Sheet Metal | Minimum flange length $L_{\text{flange}} \ge 4t + R_{\text{in}}$ | `HARD_BLOCK` |
| `DFM-003` | Sheet Metal | Bend relief notch presence & size (`w >= t`, `d >= R_in + t`) at all adjacent bends | `HARD_BLOCK` |
| `DFM-004` | Sheet Metal | Hole-to-bend tangent distance $\ge 2.0t + R_{\text{in}}$ | `HARD_BLOCK` |
| `DFM-005` | Fasteners | Minimum edge distance $e \ge 2.0D$ (metallic) / $e \ge 3.0D$ (composite) | `HARD_BLOCK` |
| `DFM-006` | Fasteners | Fastener pitch $4.0D \le p \le 8.0D$ (inter-rivet buckling & bearing clearance) | `HARD_BLOCK` |
| `DFM-007` | Fasteners | Wrench / socket / bucking-bar tool-access cylindrical & conical clearance envelope | `HARD_BLOCK` |
| `DFM-008` | Fasteners | Countersink depth $h_{\text{csk}} \le 0.70\,t_{\text{skin}}$ (prevents knife-edge bearing failure) | `HARD_BLOCK` |
| `DFM-009` | CNC Machining | Internal pocket corner radius $R_c \ge R_{\text{cutter,min}}$ & pocket depth ratio $H / D_{\text{cutter}} \le 6.0$ | `HARD_BLOCK` |
| `DFM-010` | CNC Machining | Minimum machined wall/web thickness (`>= 0.80mm` Al, `>= 1.00mm` Ti/Steel) | `HARD_BLOCK` |
| `DFM-011` | CNC Machining | Impossible undercut / 5-axis tool-shank collision detection | `HARD_BLOCK` |
| `DFM-012` | Composite | Ply drop-off ramp ratio $\le 1:20$ (`1:30` primary structure) & no adjacent-ply simultaneous drops | `HARD_BLOCK` |
| `DFM-013` | Composite | Minimum ply area (`>= 400 mm²`) & draping shear angle $\le 15^\circ$ without dart | `WARNING` |
| `DFM-014` | Composite | Core chamfer angle $\le 30^\circ$ & core-to-fastener potting zone radius $\ge 2.5D$ | `HARD_BLOCK` |
| `DFM-015` | Aero / OML | Trailing-edge finite thickness $t_{TE} \ge t_{TE,\min}$ (`0.50mm` composite, `0.80mm` machined Al) | `HARD_BLOCK` |
| `DFM-016` | Aero / OML | B-Rep topological watertightness ($V - E + F = 2$ per closed solid, max edge gap $\le 10^{-5}\text{ m}$) | `HARD_BLOCK` |
| `DFM-017` | Clash / Interference | Static 3D solid-solid interference check across all assemblies (BVH + exact GJK/EPA; penetration $> 0.05\text{ mm}$) | `HARD_BLOCK` |
| `DFM-018` | Kinematics | Dynamic swept clash check across full control deflections + limit-load wing flexure + gear retraction | `HARD_BLOCK` |
| `DFM-019` | Structures | Structural Margin of Safety gate: $\text{MoS}_{\text{ult}} \ge 0.0$ and $\text{MoS}_{\text{yield}} \ge 0.0$ on all primary/secondary parts | `HARD_BLOCK` |
| `DFM-020` | Systems | Routing bend radius ($R \ge 3D$ tubing / $6D$ harness) & fuel/electrical separation ($\ge 50\text{ mm}$) | `HARD_BLOCK` |
| `DFM-021` | Systems | Pitot-static flushness zone clearance (no fasteners/steps within `150 mm`) | `WARNING` |
| `DFM-022` | Tooling | Presence of 3-2-1 datum tooling pin bores on all fabricated ribs/spars/bulkheads | `WARNING` |
| `DFM-023` | Drawings | Zero overlapping text/dimension/FCF bounding boxes across all generated sheets | `HARD_BLOCK` |
| `DFM-024` | Buy-to-Fly | Excessive hog-out warning (`BuyToFlyRatio > 15.0`) recommending forging or built-up assembly | `WARNING` |

Every violation emits a structured `DFMFinding` containing `RuleID`, `Severity`, `PartNumber`, `SheetID`, `SheetPos2D`, `WorldPos3D` (for instant 2D↔3D highlight in Blueprint Studio), `MeasuredValue`, `LimitValue`, `Units`, and `RemediationHint`.

### 4.4 Automated CMM & Laser-Tracker QA Inspection Pack (`pkg/blueprint/cmm`)

Generates nominal inspection point clouds directly from exact NURBS surfaces and datum features:
- **OML Contour Grids:** Cosine-clustered airfoil points at every master loft station + fuselage stations (`(X, Y, Z)` + exact outward unit surface normal `(Nx, Ny, Nz)`), with upper/lower profile tolerance bands from GD&T (`±0.25mm` standard, `±0.10mm` laminar LE).
- **Datum & Interface Features:** 3-2-1 datum pin bore circles (8 points/circle at 2 depths), control-surface hinge bore cylinders, wing-to-fuselage pickup lug bores, and engine mount pads.
- **Exporters:**
  - **QIF 3.0 XML** (`ISO 23952` `QIFDocument` with `MeasurementPlan`, `Characteristics`, `DatumDefinitions`, `NominalPoints`).
  - **DMIS 5.3** (`MODE/AUTO`, `DATDEF`, `FEAT/POINT`, `TOL/PROFS` ready for Zeiss Calypso / PC-DMIS / PolyWorks).
  - **CSV** (`PointID,FeatureID,DatumFrame,X_mm,Y_mm,Z_mm,Nx,Ny,Nz,TolPlus_mm,TolMinus_mm,Method`).

### 4.5 MIL-DTL-31000B Deterministic TDP Bundler (`pkg/blueprint/tdp`)

Produces `<aircraft_slug>_rev-<rev12>_TDP.zip` with deterministic ZIP entry ordering, fixed normalized timestamps, and SHA-256 verification:

```text
<aircraft_slug>_rev-<rev12>_TDP.zip
├── 00_MANIFEST/
│   ├── TDP_MANIFEST.json            # Schema aperture.tdp.v1 (RevisionID, ProvenanceHash, ReleaseStatus, SheetIndex)
│   ├── SHA256SUMS.txt               # Deterministic SHA-256 checksum for every file in archive
│   └── TDP_SIGNATURE.ed25519        # Optional detached Ed25519 signature
├── 01_DRAWINGS_PDF/                 # ISO 19005-1 PDF/A-1b multi-sheet production drawings (Sets 1–7)
│   ├── SET01_GA_DATUM/
│   ├── SET02_LOFT_OML_IML/
│   ├── SET03_PRIMARY_STRUCTURE/
│   ├── SET04_FAB_FLAT_PATTERNS/
│   ├── SET05_COMPOSITE_PLYBOOK/
│   ├── SET06_KINEMATICS_ICDS/
│   └── SET07_SYSTEMS_ROUTING/
├── 02_DRAWINGS_DXF/                 # AutoCAD R2018 (AC1032) layered drawings matching 01_DRAWINGS_PDF
├── 03_CAD_STEP_AP242/               # Exact trimmed NURBS B-Rep + Assembly + Semantic PMI (.stp) + IGES + 3MF
├── 04_CNC_FLAT_PATTERNS/            # Standalone 1:1 CNC cutting DXFs (per-part + nested sheet layouts)
├── 05_COMPOSITE_PLYBOOK/            # Per-ply 1:1 cutter DXFs, ply-table CSV/JSON, autoclave cure-cycle JSON/PDF
├── 06_BOM_AND_FASTENERS/            # Indented BOM (CSV/JSON/PDF), Fastener Schedule (CSV/JSON/PDF), Buy-to-Fly
├── 07_DFM_AUDIT/                    # DFM_REPORT.json & DFM_REPORT.pdf (all 24 rules, findings, waivers)
├── 08_CMM_QA_INSPECTION/            # QIF 3.0 XML, DMIS 5.3, and CSV nominal point clouds
└── 09_CERTIFICATION_DOSSIER/        # Linked AeroDB summary, Mass/CG, V-n, Wingbox MoS, 6-DOF HQ, V&V report
```

---

## 5. Exact Go Package Architecture, MCP Contract, UI Integration & V&V

### 5.1 Go Package Tree & Dependency DAG

```text
pkg/blueprint/
├── blueprint.go          # Top-level Generator, TDPConfig, TDPPackage, ExportTDP(ctx, ...)
├── standards/            # Sheet formats, title block, ASME Y14.5/ISO 1101 types, AMS/MIL/AN/MS/NAS catalogs
├── hlr/                  # Exact NURBS orthographic projection, silhouettes, section slicing, ray-cast HLR
├── layout/               # Auto-scale, view packing, occupancy R-tree, collision-free dim/FCF/balloon engine
├── vector/               # SheetDocument IR, ISO-3098 fonts, pure-Go PDF/A-1b, DXF AC1032, SVG 1.1 exporters
├── sheets/               # Sheet Set 1–7 generators (ga, loft, structure, flatpattern, plybook, kinematics, systems)
├── flatpattern/          # K-factor/DIN 6935 bend unfolding, reliefs, lightening holes, tooling holes, 2D NFP nesting
├── composite/            # Geodesic ply draping, rosette projection, drop-off checker, core chamfer, cure cycle, NDI
├── cad/                  # Pure-Go STEP AP242 Ed.3 NURBS B-Rep+PMI, IGES 5.3, STL/3MF+sting cavity, VSP3
├── bom/                  # Indented multi-level BOM, buy-to-fly, process routing, load-driven fastener sizer
├── dfm/                  # 24-rule DFM Release Gate validator (static/kinematic clash, bend, fastener, CNC, composite, MoS)
├── cmm/                  # CMM & laser-tracker point-cloud generator (QIF 3.0 XML, DMIS 5.3, CSV)
└── tdp/                  # MIL-DTL-31000B deterministic ZIP bundler, SHA-256 manifest, Ed25519 signing
```

**Acyclic Import DAG:** `pkg/blueprint/...` imports `pkg/units`, `pkg/math3d`, `pkg/coord`, `pkg/model`, `pkg/geom`, `pkg/mass`, `pkg/aero`, `pkg/flight`, `pkg/sim` — and is imported by `pkg/mcp`, `cmd/aperture-cli`, `internal/ui`, and `pkg/vv`. Zero circular dependencies.

**Cross-Package Upstream Contracts:**
- **`pkg/geom` (`lead-arch`):** Exposes exact trimmed NURBS B-Rep (`BRepSolid`, `BRepFace`, `NURBSSurface`, `TrimLoop`, `EdgeCurve`, `AnalyticFace`), structural solids, `ClashResult`, and `ToleranceMetadata` (datum tags, fit classes, surface roughness).
- **`pkg/mass` (`lead-flight`):** Exposes `StructuralSizingResult` (`Spars`, `Ribs`, `Bulkheads`, `Skins`, `Stringers`, `FastenerJoints` with shear/bearing/tension loads + stack-up thickness + MoS, and `CompositeLaminates` with ply angles, materials, drop-offs, and core specs).

### 5.2 MCP Tool & Resource Contract (`pkg/mcp` Integration)

All blueprint tools accept `context.Context`, support `WithProgress` streaming, and return `RevisionID`, `ProvenanceHash`, and deterministic artifact URIs:

| MCP Tool Name | Required / Key Parameters | Returns |
|---|---|---|
| `blueprint_validate_dfm` | `revision_id?`, `release_target` (`production\|prototype`), `rule_filter?` | `DFMReport` (`passed`, `hard_blocks`, `warnings`, `findings[]` with 2D/3D coordinates & remediation) |
| `blueprint_export_tdp` | `revision_id?`, `output_path`, `sheet_format` (`A0..A3\|C..E`), `units` (`mm\|in\|dual`), `projection` (`third\|first`), `allow_prototype_waiver?` | `TDPExportResult` (`zip_path`, `sha256`, `sheet_count`, `part_count`, `dfm_status`, `manifest_uri`) |
| `blueprint_export_sheet` | `sheet_set` (`1..7`), `sheet_id?`, `format` (`pdfa\|dxf\|svg`), `output_path` | `SheetExportResult` (`files[]`, `sha256`, `scale`, `sheet_count`) |
| `blueprint_export_cnc_dxf` | `part_numbers?` (all if omitted), `nest_sheets` (`bool`), `kerf_mm`, `stock_size`, `output_dir` | `CNCDXFResult` (`part_dxfs[]`, `nested_dxfs[]`, `utilization_pct`) |
| `blueprint_export_step_pmi` | `revision_id?`, `include_pmi` (`bool`), `include_internal_structure` (`bool`), `output_path` | `STEPExportResult` (`step_path`, `entity_count`, `brep_solids`, `pmi_count`, `sha256`) |
| `blueprint_export_bom` | `format` (`csv\|json\|pdfa`), `include_fasteners` (`bool`), `output_path` | `BOMExportResult` (`path`, `unique_parts`, `total_fasteners`, `total_mass_kg`, `avg_buy_to_fly`) |
| `blueprint_export_cmm` | `format` (`qif\|dmis\|csv`), `station_density`, `output_path` | `CMMExportResult` (`path`, `point_count`, `feature_count`, `sha256`) |

**MCP Resources:**
- `aperture://tdp/{rev_id}/manifest` (`application/json`)
- `aperture://tdp/{rev_id}/dfm-report` (`application/json`)
- `aperture://tdp/{rev_id}/bom` (`application/json`)
- `aperture://tdp/{rev_id}/sheets/{sheet_id}` (`image/svg+xml` or `application/pdf`)

### 5.3 Native Gio UI — Blueprint Studio Integration (`internal/ui`)

The Gio IDE integrates **Mode 5: Blueprint Studio & TDP Inspector (`Ctrl+5`)** (`internal/ui/panels/blueprint_viewer.go`), consuming `pkg/blueprint/vector.SheetDocument` directly (zero external PDF viewer needed):
- **Vector Sheet Canvas:** Smooth GPU-accelerated pan/zoom rendering of `SheetDocument` polylines, Béziers, hatches, GD&T frames, and ISO-3098 lettering with crisp hairline anti-aliasing.
- **Sheet Navigator & Layer Toggles:** Tree view of Sheet Sets 1–7 (`GA`, `Loft`, `Structure`, `Flat Patterns`, `Ply-Book`, `Kinematics`, `Systems`) plus per-layer visibility toggles (`OML_VISIBLE`, `HIDDEN`, `DIM_GDT`, `BEND_LINE`, `DFM_FLAG`).
- **Bidirectional 2D ↔ 3D DFM Inspection:** Clicking any `DFMFinding` in the DFM Audit drawer jumps simultaneously to its exact 2D sheet zone AND focuses the 3D Vulkan viewport camera on `WorldPos3D` with a red clash/violation highlight.
- **One-Click TDP Release:** Toolbar action runs `dfm.Validate` -> shows live green/red gate checklist -> exports the signed MIL-DTL-31000B `.zip` TDP with live progress bar.

### 5.4 V&V and QA Verification Gates (`pkg/vv/blueprint_test.go`, aligned with `MFG-01..05` in `08-vv-benchmarks-testing.md`)

| Gate ID | Verification Test | Acceptance Criterion |
|---|---|---|
| `VV-BP-01` | **STEP AP242 Lexical, Schema & B-Rep Closure** | Generated `.stp` passes ISO 10303-21 syntax parser, resolves 100% of `#ID` references, contains zero faceted triangles for OML (`B_SPLINE_SURFACE_WITH_KNOTS` verified), satisfies Euler characteristic $V-E+F=2$ on every `MANIFOLD_SOLID_BREP`, and round-trips volume within `0.01%` |
| `VV-BP-02` | **DXF AC1032 1:1 Geometric Closure & Accuracy** | Every `CUT_PROFILE_1TO1` loop is strictly closed (`gap <= 1e-6 m`), zero duplicate/zero-length entities, correct CCW/CW winding, and K-factor unfolded flat-pattern length matches analytical `BA`/`BD` hand calculation to `<= 1e-5 m` |
| `VV-BP-03` | **PDF/A-1b Archival Compliance** | Generated PDFs pass PDF/A-1b structural validation: valid `%PDF-1.4` binary header, embedded ICC OutputIntent, valid XMP `pdfaid:part=1`/`conformance=B`, zero transparency operators, all fonts embedded, valid xref table |
| `VV-BP-04` | **Zero-Overlap Layout Invariant** | Automated bounding-box audit across all 7 Sheet Sets on Ref-1 (C172) and Ref-3 (F-16) confirms `0` text-on-text and `0` text-on-geometry overlaps |
| `VV-BP-05` | **DFM Synthetic Defect-Injection Suite** | Injecting 1 violation for each of `DFM-001`..`DFM-024` (tight bend radius, `1.2D` edge distance, `0.1mm` TE, overlapping rib/spar clash, `1:10` ply drop-off, `MoS = -0.05`) is 100% detected with exact rule ID and blocks `PRODUCTION RELEASE` |
| `VV-BP-06` | **CMM Point-on-Surface & Normal Accuracy** | Every exported QIF/DMIS/CSV OML point satisfies $|\text{dist}(\mathbf{p}, \text{OML})| \le 10^{-6}\text{ m}$ and $\|\mathbf{N} - \mathbf{N}_{\text{exact}}\| \le 10^{-6}$ |
| `VV-BP-07` | **Bit-for-Bit Deterministic TDP Reproducibility** | Exporting the full MIL-DTL-31000B TDP twice on identical `RevisionID` produces **identical SHA-256 hashes** for every internal file and the outer `.zip` archive |

---

## 6. Phased Implementation Roadmap

1. **Phase A — Core Standards, Vector IR & Exporters:** `pkg/blueprint/standards`, `pkg/blueprint/vector` (PDF/A-1b, DXF AC1032, SVG 1.1, ISO-3098 lettering, title block, GD&T symbol renderer).
2. **Phase B — Exact HLR & Collision-Free Layout Engine:** `pkg/blueprint/hlr` (NURBS projection, analytic silhouettes, section cuts, ray-cast visibility) + `pkg/blueprint/layout` (auto-scale, packing, R-tree dimensioning & balloon uncrossing).
3. **Phase C — Sheet Sets 1–3 & Exact STEP AP242 + PMI:** GA, Master Lofting/OML, Primary Structure sheets + pure-Go `pkg/blueprint/cad` (STEP AP242 Ed.3 B-Rep+PMI, IGES, wind-tunnel 3MF/STL).
4. **Phase D — Shop-Floor Fabrication, Composite Ply-Book & ICDs (Sets 4–7):** `flatpattern` (K-factor unfolding + NFP nesting), `composite` (draping, drop-offs, cure cycles), Kinematics/ICDs, Systems routing.
5. **Phase E — BOM/Fasteners, 24-Rule DFM Gate, CMM & MIL-DTL-31000B Bundler:** `bom`, `dfm`, `cmm` (QIF 3.0/DMIS/CSV), `tdp` deterministic ZIP bundler, MCP tools, Blueprint Studio Gio UI, and full `VV-BP-01..07` CI gates.
