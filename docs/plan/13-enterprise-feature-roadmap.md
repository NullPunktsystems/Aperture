# 13 — Enterprise Aerospace Feature Blueprint & Phased Roadmap (Phases 9–16)

**Status**: Strategic Roadmap & Execution Plan  
**Baseline Codebase**: Aperture Phases 0–8 (`pkg/geom`, `pkg/aero`, `pkg/aerocomp`, `pkg/prop`, `pkg/mass`, `pkg/structures`, `pkg/flight`, `pkg/fcs`, `pkg/mission`, `pkg/radar`, `pkg/blueprint`, `pkg/evo`, `pkg/materials`, `pkg/livery`, `pkg/server`, `pkg/mcp`, `internal/ui`)  
**Source Specification**: *Feature Blueprint and Architecture Guide for an Aerospace Aircraft Creation Platform* (Parts 1 & 2)

---

## 1. Strategic Architecture & Non-Negotiable Guardrails

Aperture already delivers an **aircraft-native, pure-Go engineering wedge** (Phases 0–8) that generic mechanical PLM/CAD suites lack: parametric aeronautical geometry, multi-fidelity aerodynamics (L0–L4), 2-way aeroelastic FSI, supersonic thermal-structural coupling, Raymer/SUAVE constraint sizing, 2D Range-Doppler ISAR & PO/SBR/PTD stealth, 6-DOF/FBW simulation, GPU-trained ResNet-MLP neural-surrogate evolution, ASME Y14.5 / STEP AP242 / MIL-DTL-31000B TDP blueprints, and a Minecraft-style decoupled client-server architecture (`pkg/server`).

To scale Aperture from an industrial engineering IDE into a full **enterprise aircraft creation, certification, production, and sustainment platform** without falling into the 24–36 month "rip-and-replace ERP/PLM" trap, all roadmap work in **Phases 9–16** follows four strict architectural rules:

1. **Step-for-Step Build Discipline**: Every capability is delivered strictly in three gated layers:
   - **Layer A — Physics & Authoritative Data Model** (`pkg/<domain>/...`, pure Go stdlib + existing `pkg/...`, `-race` unit & V&V tests)
   - **Layer B — Client-Server API & AI Automation** (`pkg/server` `/api/v1/...` endpoints, SSE events, OCC/RBAC + `pkg/mcp` typed tools + `cmd/aperture-cli` subcommands)
   - **Layer C — Native Desktop UI** (`internal/ui/...` Gio panels, 3D overlays, interactive charts)
2. **Immutable Persistent UUIDs & Event-Sourced Baselining**: Extend Aperture's content-addressed `RevisionID` (`rev:<sha256>`) and `ProvenanceHash` (`prov:<sha256>`) to every CAD face, requirement, material allowable, shop-floor measurement, and flight-test channel so audit trails remain verifiable 30–40 years after delivery.
3. **Two-Tier AI Surrogate Governance**: Never substitute AI/ML surrogates (`pkg/evo/neural`) for deterministic certification solvers. Surrogates accelerate interactive screening with explicit epistemic uncertainty ($\hat{\sigma}$) and geometric similarity OOD warnings; shortlisted candidates always route to deterministic solvers with formal VVUQ evidence.
4. **Zero-Cloud-Lock-In Sovereign Portability**: Maintain `CGO_ENABLED=0` static binaries and zero mandatory external cloud dependencies so the exact same `aperture-server` + `aperture` stack deploys identically in singleplayer localhost, commercial cloud, sovereign EU/US enclaves, and physically air-gapped defense networks with local AI inference.

---

## 2. Executive Coverage Matrix (Blueprint vs. Live Aperture Codebase)

Legend:
- **`BUILT & VERIFIED`** — Production pure-Go implementation + `-race` tests live on `main`.
- **`FOUNDATION READY`** — Core primitives/interfaces exist on `main`; enterprise governance/standards layer scheduled in Phases 9–16.
- **`ROADMAP PHASE N`** — New domain package scheduled in Phases 9–16.

### 2.1 Part 1 — Core Enterprise Lifecycle Pillars (PLM, CAD/CAE, MBSE/RM, ERP/MRO/Capacity)

| Blueprint Pillar | Capability Domain | Aperture Status | Live Packages / Artifacts | Target Phase |
| :--- | :--- | :--- | :--- | :--- |
| **PLM Backbone** | Multi-domain EBOM / MBOM / BOP alignment, substitutes, alternates, kits | `FOUNDATION READY` | `pkg/blueprint/bom`, `pkg/model` (CoW `RevisionID`) | **Phase 9** (`pkg/plm`) |
| **PLM Backbone** | As-designed / as-built / as-maintained configuration, serial/date effectivity, variants | `ROADMAP PHASE 9` | `model.Store` DAG history | **Phase 9** (`pkg/plm`) |
| **PLM Backbone** | Issue tracking, CR / ECN / ECO / MCN workflows, redlining, impact analysis | `ROADMAP PHASE 9` | `pkg/server` OCC + RBAC | **Phase 9** (`pkg/plm`) |
| **PLM Backbone** | Role-tailored BOM views, target rollups (weight/cost/LCA), AI copilots | `FOUNDATION READY` | `pkg/mcp` (76 tools), `pkg/mass`, `pkg/server` | **Phase 9 / 15** |
| **PLM Backbone** | Cloud, sovereign, and air-gapped multi-tier on-prem deployment | `FOUNDATION READY` | `pkg/server`, `cmd/aperture-server` (`CGO_ENABLED=0`) | **Phase 16** (`pkg/sovereign`) |
| **CAD / CAM** | Parametric B-Rep / NURBS surfacing, wings/fuselages/inlets/stores, direct edits | `BUILT & VERIFIED` | `pkg/geom/{airfoil,nurbs,component,mesh,io}` | Continuous |
| **CAD / CAM** | Massive assembly master-model skeleton & selective lightweight loading | `FOUNDATION READY` | `pkg/model.GeometryTree`, `pkg/render/scene` | **Phase 9** (`pkg/plm`) |
| **CAD / CAM** | Aerospace structures, sheet-metal flat patterns, composite ply-books & AFP/ATL | `BUILT & VERIFIED` | `pkg/structures`, `pkg/blueprint/{flatpattern,composite}` | **Phase 13** (AFP/NDT) |
| **CAD / CAM** | 2D-to-3D electrical harness & hydraulic/pneumatic fluid routing + formboards | `FOUNDATION READY` | `pkg/systems` (actuators/hydraulics) | **Phase 12** (`pkg/avionics`) |
| **CAD / CAM** | Model-Based Definition (MBD), semantic PMI (ASME Y14.5-2018), STEP AP242 | `BUILT & VERIFIED` | `pkg/blueprint/{standards,cad,dfm,tdp}` | **Phase 13** (QIF 3.0) |
| **CAD / CAM** | 5-axis CNC CAM, 6-axis robotics, additive manufacturing process simulation | `FOUNDATION READY` | `pkg/blueprint/flatpattern` (DXF/nesting) | **Phase 13** (`pkg/mes`) |
| **Multiphysics CAE** | SPDM simulation governance & ISO 10303-243 (MoSSEC) provenance | `FOUNDATION READY` | `model.RunProvenance`, `pkg/vv` | **Phase 9 / 11** |
| **Multiphysics CAE** | Multi-fidelity CFD (L0–L3, transonic/supersonic, SU2/OpenFOAM L4 bridge) | `BUILT & VERIFIED` | `pkg/aero/{l0,l1,l2,l3,highspeed,cfd}`, `pkg/aerocomp/airfoillab` | **Phase 11** (icing/acoustics) |
| **Multiphysics CAE** | Structural FEA, 2-way aeroelastic FSI, flutter, buckling, thermal-structural | `BUILT & VERIFIED` | `pkg/structures`, `pkg/aerocomp/{fsi,thermal}` | **Phase 11** (bird strike/fatigue) |
| **Multiphysics CAE** | Electromagnetics: PO/SBR/PTD RCS, 2D ISAR, RAM, AESA, IR, HIRF/lightning | `BUILT & VERIFIED` | `pkg/radar/{ram,rcs,ir,aesa,iwb,engagement}`, `pkg/aerocomp/isar` | **Phase 11** (HIRF/lightning) |
| **Multiphysics CAE** | Safety-critical FCS/HMI modeling, certified code gen, FHA/FMEA/FTA | `FOUNDATION READY` | `pkg/fcs` (`FCSGraph` FBW/LQR/NDI/INDI) | **Phase 10 / 11** (`pkg/mbse`, `pkg/cert`) |
| **Multiphysics CAE** | MDAO, evolutionary design, GPU ResNet-MLP surrogates with OOD uncertainty | `BUILT & VERIFIED` | `pkg/mdao`, `pkg/evo/{engine,neural,colab}` | Continuous |
| **MBSE & RM** | SysML v2 / KerML (graphical, tabular, textual) + REST Modeling API | `ROADMAP PHASE 10` | — | **Phase 10** (`pkg/mbse`) |
| **MBSE & RM** | Executable behavioral simulation (fUML / SCXML) & parametric MoE trade studies | `ROADMAP PHASE 10` | `pkg/sim`, `pkg/mdao` | **Phase 10** (`pkg/mbse`) |
| **MBSE & RM** | Enterprise requirements DB, unique IDs, bidirectional verify/satisfy matrices | `ROADMAP PHASE 10` | — | **Phase 10** (`pkg/mbse`) |
| **MBSE & RM** | Three-state suspect-link detection, SRR/PDR/CDR/TRR baselines, OSLC & ReqIF | `ROADMAP PHASE 10` | `model.RevisionID` | **Phase 10** (`pkg/mbse`) |
| **ERP / MRO / PPM** | A&D WBS program accounting, CAS/DCAA, EVM/IPMR, grouping/pegging | `ROADMAP PHASE 15` | External ERP connector via open API | **Phase 15** (ERP bridge) |
| **ERP / MRO / PPM** | Integrated production engineering, shop routings, flexible rework, takt balancing | `ROADMAP PHASE 13` | `pkg/blueprint/{bom,dfm}` | **Phase 13** (`pkg/mes`) |
| **ERP / MRO / PPM** | Aviation MRO & CAMO flying config, AD/SB/MEL/LLP, heavy checks, rotable pools | `ROADMAP PHASE 15` | `pkg/plm` as-maintained config | **Phase 15** (`pkg/techpubs` / CAMO) |
| **ERP / MRO / PPM** | Multi-project resource capacity, bottleneck load graphs, what-if scheduling | `ROADMAP PHASE 15` | `pkg/server` multi-project workspace | **Phase 15** (capacity engine) |

### 2.2 Part 2 — Eleven Specialized Aerospace & Certification Domains

| # | Specialized Domain | Aperture Status | Live Packages / Artifacts | Target Phase |
| :---: | :--- | :--- | :--- | :--- |
| **1** | **Conceptual Aircraft Sizing, Parametric Layout & MDO** (`T/W` vs `W/S`, CPACS XML, hybrid/electric/H2 cycle) | `BUILT & VERIFIED` *(Core)* / `FOUNDATION READY` *(CPACS, H2)* | `pkg/aerocomp/sizing`, `pkg/geom`, `pkg/prop`, `pkg/mdao`, `pkg/evo` | **Phase 9** (CPACS XML & H2/hybrid cycles) |
| **2** | **Mass Properties Engineering (SAWE RP7 / RP8 / RP A-13)** (Group Weight Statement, 3D inertia, maturity tags, CG envelopes) | `FOUNDATION READY` | `pkg/mass` (mass/CG/inertia/fuel-burn) | **Phase 9** (`pkg/mass` SAWE ledger) |
| **3** | **Pedigreed Aerospace Materials & Statistical Allowables (MMPDS / CMH-17)** (A/B/S-basis, Mod CV pooling, env conditioning) | `FOUNDATION READY` | `pkg/materials` (12 AMS specs), `pkg/structures` | **Phase 9** (`pkg/allowables`) |
| **4** | **Airworthiness & Cybersecurity Certification** (ARP4754B/4761A, DO-178C/254/330, DO-326A/356A, CbA VVUQ, bird-strike/icing/EWIS, EASA AI ARP6983) | `FOUNDATION READY` | `pkg/vv` (AIAA G-077 / NASA-STD-7009B), `pkg/structures` (15% flutter margin) | **Phase 11** (`pkg/cert`) |
| **5** | **IMA Avionics Architecture, ICD Control & Virtual Iron Bird (SIL/HIL)** (ARINC 653/664/429, FMI 3.0 / SSP) | `ROADMAP PHASE 12` | `pkg/fcs`, `pkg/flight`, `pkg/sim` | **Phase 12** (`pkg/avionics`) |
| **6** | **Shop-Floor Aerospace MES, Automated AS9102 FAI & Composite NDT Digital Twins** (AS9100, FOD, QIF 3.0 CMM, C-scan) | `FOUNDATION READY` | `pkg/blueprint/{cmm,dfm,composite}` | **Phase 13** (`pkg/mes`) |
| **7** | **Flight Test Operations Management (FTOM) & Telemetry Pipelines** (Test cards, IRIG-106 Ch.4/7/10, TMATS, Campbell spectral) | `FOUNDATION READY` | `pkg/sim` (`TelemetryRing`), `pkg/flight` | **Phase 14** (`pkg/ftm`) |
| **8** | **Cabin Human Factors, Cockpit Ergonomics (DHM) & 90-Second Evacuation** (1st–99th percentile manikins, DEP vision, agent evac) | `ROADMAP PHASE 14` | `pkg/geom/component` (fuselage interior volume) | **Phase 14** (`pkg/cabin`) |
| **9** | **Technical Publications (S1000D CSDB / IETP, ATA iSpec 2200) & MIL-STD-31000B/C TDPs** | `BUILT & VERIFIED` *(TDP)* / `ROADMAP PHASE 15` *(S1000D)* | `pkg/blueprint/tdp` (MIL-DTL-31000B ZIP, STEP AP242, PDF/A, DXF) | **Phase 15** (`pkg/techpubs`) |
| **10** | **Sustainability (ISO 14040 LCA/LCC, ICAO 2028 CO₂, SAF/LH2) & Sovereign Security (CMMC 2.0 / NIST 800-171 / ITAR / Air-Gap)** | `ROADMAP PHASE 15–16` | `pkg/server` (static `CGO_ENABLED=0` binary, RBAC) | **Phase 15** (`pkg/sustainability`) & **Phase 16** (`pkg/sovereign`) |
| **11** | **Federated Digital Thread Knowledge Graph & Tactical Mission-Planning FPM Export** | `FOUNDATION READY` | `pkg/mission`, `pkg/radar/engagement` (BVR), `pkg/model` | **Phase 9** (Knowledge Graph) & **Phase 16** (FPM/DTC bridge) |

---

## 3. Detailed Phased Execution Roadmap (Phases 9–16)

Each phase adheres to the strict **`Physics & Data Model -> Server & MCP -> Native UI`** order and ships with deterministic V&V acceptance gates.

---

### Phase 9: Digital Thread Spine, PLM Backbone, SAWE Mass Ledger & MMPDS/CMH-17 Allowables

**Objective**: Establish the governed single-source-of-truth digital thread (UUID knowledge graph, EBOM/MBOM/BOP, ECN workflows, CPACS interchange) and upgrade Aperture's material and mass-properties layers to regulatory-grade statistical pedigrees.

#### 1. Physics & Data Model Packages
- **`pkg/plm`**:
  - `KnowledgeGraph`: Content-addressed node/edge store (`NodeUUID`, `ArtifactKind`, `RevisionID`, `LinkKind` = `satisfies | derives | realizes | verifies | consumes`).
  - `BOMStructure`: Multi-domain `EBOM`, `MBOM`, and `BOP` trees with make/buy flags, alternates, phantom assemblies, and serial/unit/date `EffectivityRule` evaluation.
  - `ChangeOrder`: `CR -> ECN/ECO -> MCN` state machine with multi-BOM impact graph traversal, electronic sign-off records, and immutable `BaselineSnapshot` (SRR/PDR/CDR/TRR).
- **`pkg/allowables`**:
  - `AllowableDataset`: Statistically pedigreed **MMPDS** metallic and **CMH-17** composite/AM allowables storing `ABasis` (99%/95%), `BBasis` (90%/95%), `SBasis`, and `CBasis` values, coupon batch counts (e.g., 100 specimens across 10 heats/lots), environmental knockdown curves (ETW/CTD/RTD temperature-moisture states), and Modified Coefficient of Variation (Mod CV) pooling/equivalency calculator.
  - Direct adapter feeding `pkg/structures` wingbox & CLT composite solvers so structural margins automatically enforce A-basis (single load path) vs. B-basis (fail-safe redundant).
- **`pkg/mass` (SAWE RP7/RP8/A-13 Upgrade)**:
  - `SAWELedger`: Hierarchical **SAWE RP8** Group Weight Statement (Wing, Empennage, Fuselage, Alighting Gear, Propulsion, Systems, Useful Load), per-item `MaturityTag` (`conceptual | parametric | analytical_cad | vendor_guaranteed | weighed`), uncertainty bounds ($\pm\sigma_m$), **SAWE RP7** weight-control targets & reduction log, and **SAWE RP A-13** physical aircraft weighing reconciliation.
  - Operational CG envelope generator (`BOW`, `ZFW`, `MTOW`, `MLW`, fuel-burn vector, gear-retraction shift, operational curtailments).
- **`pkg/geom/io/cpacs`**:
  - Bidirectional **CPACS XML** (DLR Common Parametric Aircraft Configuration Schema) import/export with persistent `uID` mapping to `model.AircraftModel`.

#### 2. Server API & MCP Tools
- `pkg/server`: `/api/v1/projects/{id}/plm/{bom,ecn,baselines,graph}`, `/api/v1/allowables/query`, `/api/v1/projects/{id}/mass/sawe-ledger`, `/api/v1/projects/{id}/export/cpacs`.
- `pkg/mcp` (+8 tools): `plm_bom_reconcile`, `plm_ecn_create`, `plm_impact_analyze`, `plm_baseline_freeze`, `allowables_query_basis`, `mass_sawe_statement`, `mass_cg_envelope`, `geom_cpacs_exchange`.

#### 3. Native UI (`internal/ui`)
- **PLM & BOM Inspector Drawer**: Split EBOM/MBOM tree with effectivity filter slider (serial # / date), ECN redline diff highlights on 3D viewport, and target weight/cost rollup gauges.
- **SAWE Weight & Balance Panel**: Interactive CG envelope chart (`pkg/plot`) with live fuel-burn trajectory and maturity breakdown bar.

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: 100% deterministic EBOM->MBOM reconciliation & ECN impact traversal; MMPDS Mod CV pooling matches published CMH-17 Vol. 1 benchmark within `<0.1%`; CPACS round-trip preserves wing area, MAC, and sweep within `<1e-6`; multi-user OCC ECN approval tested with `lead` vs `viewer` RBAC.

---

### Phase 10: MBSE (SysML v2 / KerML), Requirements Traceability & Unified Safety Core

**Objective**: Unify system architecture, behavioral simulation, requirements management, and functional safety (`ARP4754B` + `ARP4761A`) on one version-controlled SysML v2 backend with automated suspect-link propagation.

#### 1. Physics & Data Model Packages
- **`pkg/mbse`**:
  - `SysMLModel`: **SysML v2 / KerML** semantic metamodel (`PartDef`, `PortDef`, `Interface`, `Action`, `StateMachine`, `RequirementDef`, `ConstraintDef`) with synchronized textual notation parser/formatter and tabular matrix views.
  - `BehaviorSim`: Deterministic discrete-event executor (OMG fUML / W3C SCXML subset) for state machines & activity flows with deadlock/port-mismatch detection; parametric constraint binding directly into `pkg/aerocomp/sizing`, `pkg/flight`, and `pkg/structures`.
  - `ReqStore`: Globally unique never-reused requirement IDs, bidirectional `satisfies | verifies | derives | mitigates` matrices, **three-state link validity** (`valid | invalid | suspect`) triggered automatically on upstream edits or supplier re-imports, and cross-tool global configuration baselines.
  - `Exchange`: **OMG ReqIF 1.2** XML import/export and **OSLC Core/RM** HTTP resource links.
  - `SafetyCore`: Unified **SAE ARP4754B / ARP4761A** artifacts as peer SysML v2 elements — Functional Hazard Assessments (FHA), PASA/PSSA/SSA, FMEA/FMECA, minimal-cut-set Fault Tree Analysis (FTA) with exact top-event probability calculation ($P \le 10^{-9}/\text{fh}$ catastrophic gate), and FDAL/IDAL allocation.

#### 2. Server API & MCP Tools
- `pkg/server`: OMG **SysML v2 REST/HTTP Systems Modeling API** (`/api/v1/sysml/projects/{id}/commits/{cid}/elements`), `/api/v1/projects/{id}/requirements/{matrix,suspects,reqif}`, `/api/v1/projects/{id}/safety/{fha,fta,fmea}`.
- `pkg/mcp` (+8 tools): `mbse_sysml_parse`, `mbse_behavior_sim`, `mbse_req_upsert`, `mbse_trace_matrix`, `mbse_suspect_triage`, `mbse_reqif_exchange`, `safety_fha_evaluate`, `safety_fta_cutsets`.

#### 3. Native UI (`internal/ui`)
- **Mode 9 — Systems & Safety (MBSE)**: Synchronized split view (SysML v2 textual editor + interactive block/state diagram + live traceability & suspect-link triage table + FTA probability tree).

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: Modifying a wing spar allowable or flight-control requirement automatically flips downstream verification links to `suspect` and broadcasts an SSE `suspect_links_flagged` event to all connected engineers; FTA minimal-cut-set solver matches exact analytical probability on 3-redundant hydraulic/FBW benchmark within `<1e-12`; ReqIF round-trip lossless.

---

### Phase 11: Airworthiness & Cybersecurity Certification, CbA VVUQ & DO-330 Qualification

**Objective**: Turn Aperture into a certification-evidence factory supporting FAA/EASA Type Certification, airborne software/hardware traceability, airworthiness cybersecurity, Certification by Analysis (CbA), and onboard AI trustworthiness.

#### 1. Physics & Data Model Packages
- **`pkg/cert`**:
  - `CertBasis`: Replaceable regulatory catalogs (FAA 14 CFR Parts 21/23/25/27/29/33, EASA CS-23/CS-25/SC-VTOL), Compliance Checklists, Means of Compliance (`MoC0..MoC9`), and DER/CVE authority review sign-off workflows.
  - `DALTrace`: Bidirectional **RTCA DO-178C / ED-12C** (with DO-331/332/333 supplements), **DO-254 / ED-80**, **DO-160**, and **AC 20-193** multicore interference traceability matrices.
  - `CyberSec`: Complete 7-step **RTCA DO-326A/B (ED-202A/B)** & **DO-356A (ED-203A)** airworthiness cybersecurity engine (PSecAC, Security Scope, ASRA Threat Modeling, Risk Acceptability, Security Assurance Levels `SAL-1..3`, attack-surface & refutation test linkage, **DO-355A/392** continuing monitoring, **EASA Part-IS** compliance) tightly cross-linked to `pkg/mbse` safety requirements.
  - `DO330QualKit`: Automated **RTCA DO-330 / ED-215** Tool Qualification Support Pack generator (`TQL-1..TQL-5`, Tool Operational Requirements, deterministic verification test harness, configuration index, problem reporting log) for Aperture's own solvers and code generators.
  - `CbAGovernance`: Formal **Certification by Analysis (CbA)** VVUQ engine (NASA-CR-20210015404 / NASA-STD-7009B) enforcing explicit **Domains of Calibration**, physical-to-virtual correlation error bounds, and automated extrapolation blocks.
  - `CertPhysics`: Certification-specific physics extensions — FAR/CS 25.571 **bird strike** analytical momentum/penetration & fastener shear model (1.8 kg / 8.0 lb porous projectile), **icing accretion** aerodynamic $C_{L,\max}$/$C_{D0}$ degradation & anti-ice thermal load, **EWIS** zonal separation/flammability checks (FAR 25 Subpart H / AMC 20-21), and **HIRF/lightning** indirect-effect cable-coupling screening.
  - `AITrust`: **EASA AI Trustworthiness Framework** & **SAE ARP6983 / ED-324** tracker (ODD taxonomy, dataset lineage, quantization error bounds, runtime safety monitor specs).

#### 2. Server API & MCP Tools
- `pkg/server`: `/api/v1/projects/{id}/cert/{basis,compliance,do326a,cba,do330-kit,ewis,ai-trust}` + read-only `der_reviewer` RBAC role for external FAA DER / EASA CVE portals.
- `pkg/mcp` (+8 tools): `cert_compliance_matrix`, `cert_do326a_asra`, `cert_cba_vvuq_audit`, `cert_do330_export_kit`, `cert_bird_strike_check`, `cert_icing_degradation`, `cert_ewis_zonal_audit`, `cert_ai_odd_audit`.

#### 3. Native UI (`internal/ui`)
- **Certification & Compliance Workspace**: Regulatory checklist progress tracker, DO-326A threat-to-safety impact graph, CbA calibration-domain envelope viewer, and 1-click DER/CVE evidence bundle export.

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: Updating an ASRA threat condition automatically marks linked DO-178C software tests `suspect`; CbA engine rejects certification credit whenever a query lies outside the validated calibration domain; DO-330 TQL-5 verification kit executes deterministically with reproducible SHA-256 digest.

---

### Phase 12: IMA Avionics Architecture, ICD Control & Virtual Iron Bird (FMI 3.0 / SSP)

**Objective**: Enable full Integrated Modular Avionics (IMA) partitioning, electrical/bus ICD governance, and deterministic Software/Hardware-in-the-Loop (SIL/HIL) Virtual Iron Bird co-simulation.

#### 1. Physics & Data Model Packages
- **`pkg/avionics`**:
  - `IMAArch`: Compute modules, partitions, health monitors, and **ARINC 653** APEX time-and-space partitioning scheduler + XML configuration generator & schedulability validator (verifying major/minor frame utilization and zero window overlap).
  - `BusNetwork`: **ARINC 664 (AFDX)** Virtual Link (VL) Bandwidth Allocation Gap (BAG) and worst-case end-to-end latency analyzer (Network Calculus), plus **ARINC 429**, Time-Triggered Ethernet, and CAN bus topologies.
  - `ICDRegistry`: Centralized pin-to-pin, connector, harness, and signal **Interface Control Document (ICD)** database with 3D spline harness routing & minimum bend-radius/EWIS separation validation against `pkg/geom`.
  - `IronBird`: **FMI 3.0 (Functional Mock-up Interface)** & **SSP (System Structure and Parameterization)** co-simulation orchestrator (synchronous/scheduled clocks, FMI-LS-BUS network frames) coupling Aperture's `pkg/flight` 6-DOF, `pkg/fcs` control laws, `pkg/systems` actuators, and external supplier FMUs with automated fault-injection regression suites (stuck actuator, AFDX VL drop, sensor bias).

#### 2. Server API & MCP Tools
- `pkg/server`: `/api/v1/projects/{id}/avionics/{arinc653,afdx,icd,ironbird/run}` + streaming SSE telemetry during Virtual Iron Bird fault-injection runs.
- `pkg/mcp` (+6 tools): `avionics_arinc653_validate`, `avionics_afdx_latency`, `avionics_icd_check`, `avionics_harness_route`, `ironbird_ssp_load`, `ironbird_fault_inject`.

#### 3. Native UI (`internal/ui`)
- **Avionics & Virtual Iron Bird Panel**: ARINC 653 partition timeline Gantt, AFDX Virtual Link latency heatmap, 3D harness routing overlay in CAD viewport, and live SIL/HIL fault-injection console.

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: ARINC 653 XML passes schema & zero-overlap temporal partitioning verification; AFDX Network Calculus latency bounds match analytical benchmark; Virtual Iron Bird 6-DOF + FCS + actuator fault-injection regression runs deterministically (`<1e-12` bitwise repeatability across runs).

---

### Phase 13: Shop-Floor Aerospace MES, Automated AS9102 FAI & Composite NDT Digital Twins

**Objective**: Close the engineering-to-factory gap by tying paperless shop-floor execution, automated First Article Inspection, QIF 3.0 metrology, and composite cure/NDT inspection directly to Aperture's revision-locked CAD/BOM.

#### 1. Physics & Data Model Packages
- **`pkg/mes`**:
  - `WorkInstruction`: Revision-locked electronic work instructions (eWI) bound to active `RevisionID`/ECO so operators cannot execute obsolete drawings (**AS9100 Clause 8.1.2**), with poka-yoke interlocks, edge-device torque/gauge measurement capture, **FOD** tool count-in/out gates (**AS9100 8.5.1.4**), and scan-based consumable lot lineage for instant reverse serial-number lookup during counterfeit alerts (**AS9100 8.1.4**).
  - `NCRWorkflow`: Nonconformance Report (NCR) and Material Review Board (MRB) quarantine state machine linked to `pkg/plm` as-built serial records.
  - `AS9102FAI`: Automated **AS9102 Rev C** First Article Inspection generator — auto-balloons 2D/3D MBD characteristics from `pkg/blueprint`, compiles Form 1 (Part Accountability), Form 2 (Raw Material / NADCAP Special Processes / Functional Tests), and Form 3 (Characteristic Accountability), triggered automatically by new part runs, ECOs, or 2-year lapses.
  - `QIFMetrology`: **QIF 3.0 (Quality Information Framework)** XML parser/exporter mapping CMM and 3D optical-scanner measurements back to persistent CAD feature UUIDs with Cpk/Ppk statistical process control.
  - `CompositeTwin`: As-built composite digital twin tracking prepreg freezer out-time, ply-by-ply laser projection/profilometry (wrinkles, gaps, overlaps), autoclave cure-cycle thermal history, and post-cure **NDT C-scan / CT defect maps** (porosity, delamination, waviness) projected onto 3D `pkg/geom` faces to feed residual-strength/fatigue re-analysis in `pkg/structures`.

#### 2. Server API & MCP Tools
- `pkg/server`: `/api/v1/projects/{id}/mes/{work-orders,fai,qif,ncr,composite-twin,lot-trace}` + `shop_operator` and `qa_inspector` RBAC roles.
- `pkg/mcp` (+6 tools): `mes_fai_generate_as9102`, `mes_qif_ingest`, `mes_lot_reverse_trace`, `mes_ncr_open`, `mes_composite_ndt_map`, `mes_fod_audit`.

#### 3. Native UI (`internal/ui`)
- **Shop-Floor & Quality Studio**: Auto-ballooned 3D PMI inspection viewer, AS9102 Form 1–3 tabular generator, QIF tolerance deviation colormap on 3D CAD, and 3D composite ultrasonic C-scan defect overlay.

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: Executing a work order against a superseded `RevisionID` is hard-blocked (`409 Revision Obsolete`); reverse lot lookup traces a tainted fastener batch across 10,000 serialized assemblies in `<50 ms`; QIF 3.0 round-trip preserves UUIDs and tolerance pass/fail verdicts; AS9102 Form 1–3 exports valid structured JSON/PDF.

---

### Phase 14: Flight-Test Operations Management (FTOM), IRIG-106 Telemetry & Cabin Human Factors

**Objective**: Connect Aperture's physics models directly to real flight-test campaigns (`IRIG-106`) and bring cabin human factors / 90-second evacuation into early fuselage design loops.

#### 1. Physics & Data Model Packages
- **`pkg/ftm`**:
  - `CampaignManager`: Digital Flight Test Plans, Test Cards, Hazard Analyses, Flight Releases, FTI calibration logs, and live condition-completion tracking linked directly into `pkg/cert` compliance matrices.
  - `IRIG106`: Pure-Go **IRIG-106 Chapter 10** packet decoder & **TMATS** metadata parser with packet-integrity validation, time-synchronized channel extraction, FFT/waterfall & order-based **Campbell spectral analysis** (for flutter flight-test damping extraction), and forensic partial-file recovery.
  - `FlightCorr`: Automated flight-test vs. Aperture 6-DOF/VLM residual comparison feeding `pkg/cert` CbA validation evidence.
- **`pkg/cabin`**:
  - `CabinLayout`: Parametric cabin monuments (seating pitch/abreast, galleys, lavatories, overhead bins, Type A/B/C/I/II/III exits) associatively coupled to fuselage cross-sections (`pkg/geom`) and `pkg/mass` SAWE useful-load stations.
  - `ErgonomicsDHM`: Anthropometric Digital Human Models (**1st/5th to 95th/99th percentile**), cockpit **Design Eye Position (DEP)** external & instrument vision-cone raycasting, reach-envelope checks (stick/throttle/overhead), and technician maintenance-access clearance checks.
  - `EvacSim`: Agent-based **90-second emergency evacuation simulator** (FAR/CS 25.803: 50% exits blocked, dark cabin, heterogeneous passenger age/mobility distribution, Monte Carlo 95th-percentile egress time).

#### 2. Server API & MCP Tools
- `pkg/server`: `/api/v1/projects/{id}/ftm/{cards,telemetry/ingest,spectral,correlate}`, `/api/v1/projects/{id}/cabin/{layout,dhm-vision,evac-sim}`.
- `pkg/mcp` (+6 tools): `ftm_test_card_manage`, `ftm_irig106_decode`, `ftm_campbell_flutter`, `cabin_layout_generate`, `cabin_dhm_ergonomics`, `cabin_evac_90s_sim`.

#### 3. Native UI (`internal/ui`)
- **Flight-Test Telemetry & Replay View**: Synchronized 3D aircraft attitude replay, oscilloscope cursors, Campbell flutter damping plot, and live test-card sign-off.
- **Cabin & Cockpit Ergonomics View**: 3D cabin interior layout, pilot DEP sightline cone overlay, and animated 90-second evacuation flow heatmap.

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: Pure-Go IRIG-106 Ch.10 decoder passes synthetic multi-channel PCM/1553/ARINC-429 packet fixture with zero dropped sync words; Campbell spectral peak detects injected 12.5 Hz flutter mode within `<0.1 Hz`; 90-second evacuation simulator validates single-aisle 180-pax benchmark with deterministic seeded Monte Carlo convergence.

---

### Phase 15: Technical Publications (S1000D / ATA), CAMO MRO, Sustainability LCA/LCC & Portfolio Capacity

**Objective**: Capture 30-to-40-year aftermarket sustainment, regulatory ICAO 2028 environmental compliance, and multi-program engineering capacity planning.

#### 1. Physics & Data Model Packages
- **`pkg/techpubs`**:
  - `S1000DCSDB`: **S1000D** Common Source Database managing atomic XML Data Modules indexed by Standard Numbering System Data Module Codes (DMCs), **Spec 1000BR** business-rule validator, automated 3D illustration links from `pkg/blueprint`, **IETP** publishing, and XSLT/XML crosswalk to legacy **ATA iSpec 2200**.
  - `CAMOFleet`: As-maintained tail-number configuration tree (prime/alternate position-parts, field-loadable software), **AD / SB / MEL** deferred-defect enforcement, **Life-Limited Parts (LLP)** counter engine (flight hours, cycles, calendar, stress-rated factors), heavy-check work-package templating (with non-routine task estimator), and LRU/SRU rotable pool tracking.
- **`pkg/sustainability`**:
  - `LCAModel`: Parametric **ISO 14040 / 14044 Life Cycle Assessment** (cradle-to-grave GWP100, NOx, contrail radiative forcing, ReCiPe 2016 categories) tied directly to `pkg/plm` BOM material mass fractions, manufacturing energy (AFP, autoclave, machining), and operational fuel pathways (**Jet-A, HEFA/PtL SAF, battery electric grid mix, green cryogenic LH2 liquefaction + boil-off**).
  - `ICAOCO2`: **ICAO Annex 16 Vol. III CO₂ metric** evaluator (mandatory for in-production aircraft by Jan 1, 2028) coupled with **Life Cycle Costing (LCC)** (DOC, maintenance, carbon pricing) so MDAO trades optimize cost and climate impact simultaneously.
- **`pkg/plm/capacity`**:
  - Multi-project portfolio resource capacity engine (shared engineering, wind-tunnel, tooling, and hangar pools), future/historical load graphs, bottleneck priority queues, and what-if schedule/margin impact simulations + open REST ERP accounting/EVM bridge (WBS, IPMR export).

#### 2. Server API & MCP Tools
- `pkg/server`: `/api/v1/projects/{id}/techpubs/{s1000d,ietp,camo}`, `/api/v1/projects/{id}/sustainability/{lca,lcc,icao-co2}`, `/api/v1/portfolio/capacity/{load,whatif}`.
- `pkg/mcp` (+6 tools): `techpubs_s1000d_build`, `camo_tail_audit`, `sustainability_lca_run`, `sustainability_icao_co2`, `sustainability_h2_saf_trade`, `portfolio_capacity_sim`.

#### 3. Native UI (`internal/ui`)
- **Sustainability & LCA Dashboard**: Cradle-to-grave CO₂e waterfall (Manufacturing vs. Fuel Production vs. Flight Ops vs. Recycling), ICAO 2028 compliance gauge, and SAF/LH2/Electric trade scatter.
- **TechPubs & CAMO / Portfolio View**: S1000D DMC tree preview, tail-number LLP countdown table, and multi-project resource bottleneck load chart.

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: S1000D XML Data Modules pass schema + Spec 1000BR validation; ICAO Annex 16 Vol. III CO₂ metric matches published transport reference within `<1%`; CAMO LLP engine blocks flight release when any serialized LLP reaches `0` remaining cycles.

---

### Phase 16: Defense-Grade Sovereign / Air-Gapped Deployment & Tactical Mission-Planning FPM Bridge

**Objective**: Unlock Tier-1 defense primes and sovereign national-security programs with zero-external-network enclaves, CMMC 2.0 / ITAR / EAR enforcement, and operational tactical mission-planning export.

#### 1. Physics & Data Model Packages
- **`pkg/sovereign`**:
  - `ExportControl`: Native **CUI//SP-EXPT** and **ITAR / EAR** ECCN/USML classification tags at the project, component, and artifact level, enforced via **Attribute-Based Access Control (ABAC)** (nationality, U.S.-person status, clearance, program caveat) on every `pkg/server` HTTP/SSE and `pkg/mcp` request.
  - `CMMCCompliance`: Automated **NIST SP 800-171 Rev 2 / CMMC 2.0 Level 2** (110 controls) evidence ledger, cryptographic hash-chained tamper-evident audit logs, FIPS-140-3 compliant TLS/cipher-suite configuration profiles, 72-hour DFARS 252.204-7012 incident-report webhook/export, and **IEC 62443** shop-floor OT zone boundary checks.
  - `AirGapRuntime`: Zero-egress startup verifier (blocks accidental outbound DNS/HTTP calls in `--airgap` mode), offline license/bundle packaging, and local-only LLM/surrogate inference router (Ollama / local ONNX / pure-Go `pkg/evo/neural`).
- **`pkg/mission/tactical`**:
  - Certified **Flight Performance Model (FPM)** & stores/RCS/IR signature exporter bridging Aperture into military tactical mission-planning systems: 3D terrain LOS / radar SAM threat-envelope ingress/egress routing, Time-on-Target (TOT), aerial refueling/airdrop tracks, and MIL-STD cockpit **Data Transfer Cartridge (DTC)** mission-load package export.

#### 2. Server API & MCP Tools
- `pkg/server`: `--airgap`, `--abac-policy`, `--audit-log-chain`, `/api/v1/sovereign/{audit-verify,cmmc-status,export-check}`, `/api/v1/projects/{id}/tactical/fpm-export`.
- `pkg/mcp` (+4 tools): `sovereign_abac_check`, `sovereign_cmmc_report`, `sovereign_audit_verify`, `tactical_fpm_export`.

#### 3. Native UI (`internal/ui`)
- **Classification Banner & Sovereign Status Bar**: Persistent CUI / ITAR classification banner, active enclave mode (`AIR-GAPPED`), and ABAC clearance badge.
- **Tactical Mission Export Dialog**: FPM envelope & threat-bubble preview with DTC package generator.

#### 4. V&V Gate & Multi-User Milestone
- **Gate**: Non-U.S.-person test identity receives `403 Export Control Denied` on ITAR-tagged component snapshots, SSE streams, and MCP tool calls with immutable hash-chained audit entry; `--airgap` mode passes full regression suite inside a network-namespace-isolated (`unshare -n`) container with zero outbound packets; hash-chain tamper test detects any single-byte audit-log edit.

---

## 4. Actionable Backlog & Next-Sprint Task Queue (Swarm-Ready Tickets)

The tickets below are scoped for parallel `/swarm` execution with disjoint file ownership and strict `-race` verification.

### Priority P0 — Immediate Next Sprint (Phase 9 Foundation)

| Ticket ID | Title | Owned Packages | Dependencies | Verification Gate |
| :--- | :--- | :--- | :--- | :--- |
| **AERO-901** | **MMPDS & CMH-17 Statistical Allowables Engine** (`A/B/S/C`-basis, Mod CV pooling, environmental knockdowns, `pkg/structures` adapter) | `pkg/allowables/...` | `pkg/materials`, `pkg/structures` | `go test -race ./pkg/allowables/...` (CMH-17 Mod CV benchmark `<0.1%`, A-basis vs B-basis MoS enforcement) |
| **AERO-902** | **SAWE RP7/RP8/A-13 Mass Properties Ledger & Operational CG Envelope** (Group Weight Statement, maturity tags, weighing reconciliation) | `pkg/mass/sawe/...` | `pkg/mass`, `pkg/model` | `go test -race ./pkg/mass/...` (3D inertia tensor + BOW/ZFW/MTOW/MLW fuel-burn CG envelope tests) |
| **AERO-903** | **PLM Digital Thread Backbone** (`KnowledgeGraph`, EBOM/MBOM/BOP, serial/date effectivity, CR/ECN/MCN state machine, gate baselines) | `pkg/plm/...` | `pkg/model`, `pkg/blueprint/bom` | `go test -race ./pkg/plm/...` (effectivity resolution, ECN impact traversal, immutable baseline freeze) |
| **AERO-904** | **CPACS XML Bidirectional Interchange** (DLR CPACS v3.5 import/export with persistent `uID` mapping) | `pkg/geom/io/cpacs/...` | `pkg/geom`, `pkg/model` | `go test -race ./pkg/geom/io/cpacs/...` (Ref1–Ref5 round-trip geometry invariance `<1e-6`) |
| **AERO-905** | **Server & MCP Wiring for Phase 9** (`/api/v1/.../plm`, `/allowables`, `/mass/sawe`, `/cpacs` + 8 MCP tools) | `pkg/server/...`, `pkg/mcp/...` | AERO-901..904 | `go test -race ./pkg/server/... ./pkg/mcp/...` (all MCP tools live, OCC/RBAC enforced) |

### Priority P1 — Following Sprints (Phases 10–12 Core Certification & Systems Spine)

| Ticket ID | Title | Owned Packages | Dependencies | Verification Gate |
| :--- | :--- | :--- | :--- | :--- |
| **AERO-1001** | **SysML v2 / KerML Metamodel, Textual Parser & REST Modeling API** | `pkg/mbse/sysml/...` | AERO-903 | `go test -race ./pkg/mbse/...` (round-trip textual parse/format + REST API conformance) |
| **AERO-1002** | **Requirements Traceability, 3-State Suspect Links & ReqIF/OSLC Exchange** | `pkg/mbse/req/...` | AERO-1001 | `go test -race ./pkg/mbse/...` (upstream edit -> `suspect` propagation + ReqIF lossless round-trip) |
| **AERO-1003** | **Unified ARP4754B / ARP4761A Safety Engine** (FHA, FMEA, minimal-cut-set FTA, FDAL/IDAL) | `pkg/mbse/safety/...` | AERO-1001 | `go test -race ./pkg/mbse/...` (exact analytical FTA probability $<10^{-12}$ error) |
| **AERO-1101** | **Certification Workspace (FAR/CS-25, DO-178C/254, DO-326A/356A Cybersecurity, EASA AI ARP6983)** | `pkg/cert/...` | AERO-1002, AERO-1003 | `go test -race ./pkg/cert/...` (ASRA threat update flags DO-178C test suspect; DER review flow) |
| **AERO-1102** | **CbA VVUQ Calibration-Domain Governance, DO-330 Qualification Kit & Cert Physics (Bird Strike / Icing / EWIS)** | `pkg/cert/cba/...`, `pkg/cert/physics/...` | AERO-1101, `pkg/vv` | `go test -race ./pkg/cert/...` (extrapolation guard blocks out-of-domain CbA; deterministic TQL-5 kit) |
| **AERO-1201** | **IMA ARINC 653 Partitioning, AFDX Network Calculus & ICD Registry** | `pkg/avionics/...` | AERO-1001 | `go test -race ./pkg/avionics/...` (zero-overlap schedule check + analytical AFDX latency bound) |
| **AERO-1202** | **Virtual Iron Bird FMI 3.0 / SSP Co-Simulation & Fault-Injection Harness** | `pkg/avionics/ironbird/...` | AERO-1201, `pkg/flight`, `pkg/fcs` | `go test -race ./pkg/avionics/...` (deterministic SIL fault-injection regression) |

### Priority P2 — Production, Flight Test, Sustainment & Sovereign Scale (Phases 13–16)

| Ticket ID | Title | Owned Packages | Dependencies | Verification Gate |
| :--- | :--- | :--- | :--- | :--- |
| **AERO-1301** | **AS9100 Shop-Floor MES, FOD/Lot Lineage, Automated AS9102 Rev C FAI & QIF 3.0 Metrology** | `pkg/mes/...` | AERO-903, `pkg/blueprint` | `go test -race ./pkg/mes/...` (obsolete revision hard-block, `<50ms` reverse lot lookup, QIF UUID map) |
| **AERO-1302** | **Composite Cure & Ultrasonic NDT C-Scan 3D Digital Twin** | `pkg/mes/composite/...` | AERO-1301, `pkg/structures` | `go test -race ./pkg/mes/...` (defect-to-3D-face mapping + knockdown re-eval) |
| **AERO-1401** | **Flight-Test Operations Management (FTOM) & Pure-Go IRIG-106 Ch.10 / TMATS Decoder + Campbell Spectral** | `pkg/ftm/...` | AERO-1102, `pkg/sim` | `go test -race ./pkg/ftm/...` (synthetic Ch.10 decode + `<0.1 Hz` flutter mode extraction) |
| **AERO-1402** | **Cabin Parametric Layout, DHM Ergonomics (1st–99th %ile) & 90-Second Evacuation Simulator** | `pkg/cabin/...` | AERO-902, `pkg/geom` | `go test -race ./pkg/cabin/...` (DEP vision cone + seeded Monte Carlo 180-pax evacuation) |
| **AERO-1501** | **S1000D CSDB / IETP Publisher, ATA iSpec 2200 Crosswalk & CAMO Tail-Number MRO Engine** | `pkg/techpubs/...` | AERO-903, `pkg/blueprint/tdp` | `go test -race ./pkg/techpubs/...` (Spec 1000BR validation + LLP zero-cycle release block) |
| **AERO-1502** | **ISO 14040 LCA/LCC Engine, ICAO 2028 CO₂ Metric, LH2/SAF Propulsion Trades & Portfolio Capacity Planner** | `pkg/sustainability/...`, `pkg/plm/capacity/...` | AERO-903, `pkg/prop`, `pkg/mission` | `go test -race ./pkg/sustainability/...` (ICAO CO₂ benchmark `<1%`, SAF/LH2 lifecycle trade) |
| **AERO-1601** | **Sovereign Air-Gapped Enclave (`--airgap`), CUI/ITAR ABAC & CMMC 2.0 Hash-Chained Audit Ledger** | `pkg/sovereign/...` | `pkg/server` | `go test -race ./pkg/sovereign/...` (ABAC deny test, tamper detection, network-isolated airgap test) |
| **AERO-1602** | **Tactical Mission-Planning FPM & MIL-STD DTC Export Bridge** | `pkg/mission/tactical/...` | AERO-1601, `pkg/radar/engagement` | `go test -race ./pkg/mission/tactical/...` (FPM envelope + threat-avoidance ingress export) |

---

## 5. Recommended Immediate Execution Sequence

1. **Sprint N+1 (Phase 9 Core)**: Dispatch **AERO-901** (`pkg/allowables`), **AERO-902** (`pkg/mass/sawe`), **AERO-903** (`pkg/plm`), and **AERO-904** (`pkg/geom/io/cpacs`) in parallel across 4 worktrees, then wire **AERO-905** into `pkg/server`, `pkg/mcp`, and `internal/ui`.
2. **Sprint N+2 (Phase 10 MBSE + Safety)**: Land **AERO-1001..1003** (`pkg/mbse`) so every downstream certification, avionics, and flight-test artifact attaches to a single SysML v2 + ARP4754B/4761A digital thread.
3. **Sprint N+3 (Phase 11 Certification & CbA)**: Land **AERO-1101..1102** (`pkg/cert`), including the DO-330 Tool Qualification Support Pack and DO-326A cybersecurity workflow.
4. **Sprints N+4..N+7 (Phases 12–16)**: Execute Avionics/Virtual Iron Bird (`pkg/avionics`), MES/FAI/NDT (`pkg/mes`), FTOM/Cabin (`pkg/ftm`, `pkg/cabin`), TechPubs/CAMO/Sustainability (`pkg/techpubs`, `pkg/sustainability`), and Sovereign/Tactical (`pkg/sovereign`, `pkg/mission/tactical`) in clean step-for-step waves.
