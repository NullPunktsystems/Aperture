# 11 — GPU-Accelerated Generative Part Evolution & Automatic Colab-CLI Cloud Offload

> **Status:** Production Architecture & Implementation Spec (`pkg/evo/...`)  
> **Scope:** Local GPU (AMD RDNA4 RX 9060 XT Vulkan/ROCm, NVIDIA CUDA/Vulkan, Apple Metal) + Automatic Google Colab CLI (`google-colab-cli 0.8.0`) GPU Offload + 2D SIMP Structural Topology Optimization + Multi-Objective NSGA-II Part Evolution + Mode 8 Evolution Studio + `evo_*` MCP Tools.

---

## 1. Executive Summary & Engineering Motivation

Aerospace conceptual and preliminary design requires exploring high-dimensional, conflicting trade spaces simultaneously:
- **Aerodynamics:** Maximizing cruise/maneuver $L/D$, delaying transonic drag divergence $M_{dd}$, and minimizing supersonic Area Rule wave drag $C_{Dw}$.
- **Low Observability (LO / Stealth):** Minimizing frontal X-band RCS (dBsm), aligning leading/trailing planform edges into $\le 2$ primary spike directions, eliminating $90^\circ$ vertical-tail dihedral corner reflectors, shielding engine compressor faces with serpentine S-ducts, and suppressing MWIR/LWIR nozzle signatures.
- **Structures & Manufacturing:** Minimizing wingbox rib, bulkhead, and actuator bracket mass via **nTop-style 2D SIMP (Solid Isotropic Material with Penalization)** structural topology optimization with **TPMS Gyroid** lattice infill masks and 1:1 CNC-ready DXF lightening-hole contour extraction (`[][]math3d.Vec2` compatible with `pkg/blueprint/flatpattern`).

Evaluating 64–256 candidates across 40–200 generations (or 100×40 Q4 finite-element SIMP meshes) benefits massively from data-parallel GPU execution. Aperture provides a **zero-friction hybrid compute architecture**:
1. **Local CPU (`BackendCPU`):** Pure-Go deterministic multi-core fallback with zero external dependencies.
2. **Local GPU (`BackendLocalGPU`):** Targets workstation GPUs such as the **AMD Radeon RX 9060 XT (RDNA4, 16 GB VRAM, Vulkan 1.3 / ROCm)** via embedded **GLSL 450 compute shaders** (`std430` SSBOs) compiled via `glslc` when available, with exact deterministic CPU parity in headless/CI environments.
3. **Cloud Colab GPU (`BackendColabGPU`):** Automatically provisions, streams, and tears down Google Colab GPU VMs (`T4`, `L4`, `G4`, `A100`, `H100`) using the local **`colab` CLI (`google-colab-cli 0.8.0`)**, running an embedded vectorized PyTorch/CUDA GPU evolution worker (`evo_gpu_worker.py`) that emits live `EVO_GEN:{...}` JSONL progress events.
4. **Automatic Hybrid Routing (`BackendAuto`):** Inspects local GPU hardware (`/sys/class/drm`, `vulkaninfo`, `rocminfo`), workload complexity ($N_{\text{eval}} = \text{PopSize} \times \text{Generations} \times \text{CostWeight}$), and `colab` CLI availability/quota, routing lightweight interactive runs locally and seamlessly escalating heavy workloads (or headless/no-GPU hosts) to Colab GPU with guaranteed `defer StopSession` teardown.

---

## 2. Package Architecture (`pkg/evo/...`)

```text
pkg/evo/
├── types.go                 # PartKind, ComputeBackendKind, ColabGPU, AutoOffloadPolicy,
│                            # EvolutionConfig, Candidate, GenerationEvent, EvolutionResult,
│                            # ApplyCandidateToModel() -> model.Command
├── engine.go                # Deterministic NSGA-II (SBX, polynomial mutation, crowding distance)
│                            # wired to pkg/aero/l1, pkg/aero/l2, pkg/aero/highspeed,
│                            # pkg/radar/rcs, pkg/radar/ir, pkg/structures, pkg/evo/topology
├── evo_test.go              # Deterministic -race tests on Ref3F16 & 5th-Gen fighter + Command undo
├── compute/
│   ├── probe.go             # Local GPU probe (/sys/class/drm, vulkaninfo, rocminfo) + RouteCompute()
│   ├── vulkan_shader.glsl   # //go:embed GLSL 450 compute shader (CST batch & SIMP matvec)
│   └── vulkan.go            # glslc SPIR-V compiler helper + safe headless CPU parity fallback
├── colab/
│   ├── client.go            # Safe non-interactive google-colab-cli wrapper, GPU/TPU whitelist,
│   │                        # Probe(), RunEvolutionJob() with live JSONL streaming, defer StopSession()
│   ├── evo_gpu_worker.py    # //go:embed PyTorch/CUDA vectorized NSGA-II + SIMP GPU worker (NumPy fallback)
│   └── colab_test.go        # Deterministic fake CommandRunner tests (whitelist, streaming, cancel->stop)
├── topology/
│   ├── simp.go              # 2D Q4 FEM SIMP optimizer (PCG solver, sensitivity filter, OC update,
│   │                        # TPMS Gyroid lattice mask, marching-squares contour extraction)
│   └── simp_test.go         # Cantilevered MBB beam / wing rib convergence & determinism tests
└── neural/
    ├── ensemble.go          # Pure-Go 5-MLP deep ensemble (Adam, SiLU/Tanh, ~10K params) with
    │                        # mu(x)/sigma(x) UCB/LCB 10x screening & JSON weight checkpoints
    └── ensemble_test.go     # Nonlinear R2 > 0.90, OOD uncertainty calibration & checkpoint tests
```

---

## 3. Supported Evolvable Part Kinds (`PartKind`)

| `PartKind` | Design Variables (Genome) | Real Aperture Physics Solvers | Multi-Objective Targets | Model Mutation (`ApplyCandidateToModel`) |
|---|---|---|---|---|
| `PartAirfoilCST` | 8–12 Kulfan CST Bernstein weights ($w_u[0..k], w_l[0..k]$) | `pkg/geom/airfoil.FromCST`, `pkg/aero/l1.SolvePolar` | Max $L/D$, bound $t/c \in [t_{\min}, t_{\max}]$, min $|C_{m0}|$ | Updates `WingSection.Airfoil` (`Type: "cst"`, `UpperCST`, `LowerCST`) |
| `PartWingPlanform` | Span $b$, LE/c/4 sweep $\Lambda$, taper $\lambda$, washout $\theta_t$, dihedral $\Gamma$ | `pkg/aero/geombridge`, `pkg/aero/l2.Solve`, `pkg/aero/highspeed.EvaluateTransonic`, `pkg/radar/rcs.NewSolver` | Max $L/D$, min $C_{Dw}$, min frontal X-band RCS (dBsm), min wing structural mass | Updates `main_wing` `Sections` + `Ref.{SRef, BRef, CRef}` |
| `PartWingboxRibTopology` | SIMP density field $\rho \in [\rho_{\min}, 1]^{N_x \times N_y}$ + Gyroid infill blend | `pkg/structures.EvaluateWingbox`, `pkg/evo/topology.RunSIMP` | Min strain energy (compliance $C$), target volume fraction $V_f$, max mass reduction % | Stores rib lightening-hole sizing & cutouts metadata on `AircraftModel` |
| `PartStealthChineTail` | Twin V-tail cant angle $\Gamma_{\text{cant}} \in [18^\circ, 42^\circ]$, LE sweep, TE sweep | `pkg/radar/rcs.AuditStealth`, `pkg/radar/rcs.NewSolver` | Min frontal X-band RCS (dBsm), max `PlanformAlignmentScore` (0–100), zero corner-reflector risk | Updates `vtail`/`vstab` cant dihedral & LE/TE sweeps |
| `PartSDuctNozzle` | S-duct centerline offset $H/D$, length ratio $L/D$, 2D nozzle aspect ratio $W/H$ | `pkg/radar/rcs.AuditStealth`, `pkg/radar/ir.EvaluateSignature` | Max inlet pressure recovery $\eta_R$, 100% compressor LOS shielding, min MWIR/LWIR tail-on intensity | Updates `NacelleSpec` (`InletType: "dsi"`, `NozzleType: "tvc_2d"`, dimensions) |

---

## 4. Local GPU Compute (AMD RDNA4 RX 9060 XT / Vulkan 1.3 / ROCm)

### 4.1 Hardware Probe (`pkg/evo/compute/probe.go`)
`ProbeLocalGPU(ctx)` inspects the host without blocking or panicking:
- **Linux:** Reads `/sys/class/drm/card*/device/{vendor,device,mem_info_vram_total}` (detecting AMD `0x1002`, NVIDIA `0x10de`, Intel `0x8086`), enriches device name and Vulkan/ROCm API support via `vulkaninfo --summary` and `rocminfo` (short bounded timeout).
- **macOS / Windows:** Probes Metal/Vulkan adapters when available, gracefully reporting `Available: false` on headless CI containers.
- Detects `glslc` (Shaderc) availability for runtime SPIR-V compilation of the embedded GLSL 450 shader.

### 4.2 Embedded GLSL 450 Compute Shader (`pkg/evo/compute/vulkan_shader.glsl`)
- Uses `layout(local_size_x = 64, local_size_y = 1, local_size_z = 1) in;` matching RDNA4 Wave64 / NVIDIA 2×Warp32 occupancy.
- Operates on `std430` Storage Buffer Objects (SSBOs):
  - **Binding 0:** Batched candidate genomes (`float genomes[]`, stride `N_vars`)
  - **Binding 1:** Precomputed Bernstein / Q4 element stiffness tables (`float basis[]`)
  - **Binding 2:** Output objective vectors (`vec4 objectives[]`: `[obj0, obj1, obj2, penalty]`)
- Supports both **mode 0 (Batched CST Airfoil & Wing-Panel Fitness)** and **mode 1 (SIMP Q4 Element-by-Element Matrix-Vector Product $K(\rho)u$)** for GPU-accelerated PCG solves.
- When Vulkan device execution is unavailable (e.g., headless CI), `VulkanRunner` transparently falls back to bit-consistent Go CPU evaluation while recording `FallbackReason` in `EvolutionResult`.

---

## 5. Automatic Google Colab CLI (`google-colab-cli 0.8.0`) Offload

### 5.1 Safety & Billing Guardrails (`pkg/evo/colab/client.go`)
1. **Strict Hardware Whitelists:**
   - GPUs: ONLY `{"T4", "L4", "G4", "A100", "H100"}` (`ColabGPU`). Any other string (including empty or typos) is **rejected before spawning `colab`**, preventing `google-colab-cli`'s silent fallback to expensive `A100` VMs.
   - TPUs: ONLY `{"v5e1", "v6e1"}` (`ColabTPU`).
2. **Non-Interactive Only:** The client **NEVER** invokes interactive TTY commands (`repl`, bare `ssh`, `auth`, `drivemount`, `edit`, `pay`).
3. **Explicit Session Naming & Automatic Teardown:**
   - Every job uses an explicit deterministic-prefix session name `aperture-evo-<shortid>`.
   - Executes one-shot `colab run --gpu <GPU> --session <name> <worker.py> -- <args>` so the CLI automatically releases the VM on normal exit.
   - Wraps execution in `defer client.StopSession(cleanupCtx, sessionName)` on context cancellation, timeout, or error so **zero idle VMs ever burn Colab compute units**.
4. **Live Progress Streaming:**
   - The embedded `evo_gpu_worker.py` runs batched PyTorch/CUDA tensor NSGA-II / SIMP on the Colab GPU (with automatic NumPy fallback on CPU VMs) and flushes single-line JSON events prefixed with `EVO_GEN:` to `stdout`.
   - Go scans `stdout` line-by-line in real time and forwards parsed `GenerationEvent`s to the Gio UI and MCP progress callback.
5. **Deterministic Routing Policy (`RouteCompute`):**
   - `BackendCPU` -> always local CPU.
   - `BackendLocalGPU` -> local GPU if available, else CPU fallback with warning.
   - `BackendColabGPU` -> Colab GPU if `colab` CLI is installed & authenticated, else error or CPU fallback if `FallbackToCPUOnError` is enabled.
   - `BackendAuto`:
     1. Compute workload complexity score $W = \text{PopSize} \times \text{Generations} \times \text{PartCostMultiplier}$.
     2. If `PreferLocalGPU && probe.Available && W <= policy.ColabEscalationThreshold`: select **`BackendLocalGPU`**.
     3. Else if `W > policy.ColabEscalationThreshold && colabAvail`: select **`BackendColabGPU`** (auto-escalating large runs to Colab GPU).
     4. Else if `!probe.Available && policy.AutoEscalateWhenNoLocalGPU && colabAvail && W >= policy.MinWorkloadForColab`: select **`BackendColabGPU`**.
     5. Otherwise fall back cleanly to **`BackendCPU`** (or `BackendLocalGPU` if available).

---

## 6. 2D SIMP Structural Topology Optimizer (`pkg/evo/topology/simp.go`)

Designed for aircraft wingbox ribs, fuselage bulkheads, and actuator brackets:
- **Finite Element Formulation:** Structured $N_x \times N_y$ 4-node bilinear plane-stress quadrilateral (Q4) mesh with exact $8\times 8$ element stiffness matrix $K_e(E, \nu)$.
- **Material Interpolation:** Modified SIMP $E_e(\rho_e) = E_{\min} + \rho_e^p (E_0 - E_{\min})$ with penalization $p = 3.0$ and $E_{\min} = 10^{-9} E_0$.
- **Linear Solver:** Matrix-free / assembled sparse **Preconditioned Conjugate Gradient (PCG)** with Jacobi diagonal preconditioning for fast, low-memory convergence on $N_x \times N_y$ grids.
- **Mesh-Independent Sensitivity Filter:** Cone filter of radius $r_{\min}$ preventing checkerboard instabilities:
  $$\frac{\widehat{\partial C}}{\partial \rho_e} = \frac{1}{\max(\gamma, \rho_e) \sum_{i \in N_e} H_{ei}} \sum_{i \in N_e} H_{ei} \rho_i \frac{\partial C}{\partial \rho_i}$$
- **Optimality Criteria (OC) Update:** Bisection on Lagrange multiplier $\lambda$ satisfying the target volume fraction $\frac{1}{N}\sum \rho_e \le V_f$ within $\pm 10^{-4}$ with move limit $m = 0.2$.
- **TPMS Gyroid Lattice Infill Mask:** Optional triply periodic minimal surface $\phi(x,y) = \sin(kx)\cos(ky) + \sin(ky)\cos(kz_0) + \sin(kz_0)\cos(kx)$ applied to intermediate-density regions for additive manufacturing / nTop-style lightweighting.
- **CNC Contour Extraction:** Marching-squares iso-contour extraction at threshold $\rho_{\text{cut}} = 0.45$ producing closed `[][]math3d.Vec2` lightening-hole polylines directly consumable by `pkg/blueprint/flatpattern` for 1:1 CNC DXF export.

---

## 7. Mode 8 Gio Native IDE — Evolution Studio (UI Spec)

Mode 8 in Aperture's Gio IDE (`internal/ui`) integrates directly with `pkg/evo`:
- **Left Inspector Panel:**
  - Part selector (`Airfoil CST`, `Wing Planform`, `Wingbox Rib SIMP`, `Stealth Chine Tail`, `S-Duct & 2D Nozzle`).
  - Compute backend selector (`Auto`, `Local GPU [RX 9060 XT]`, `Colab GPU`, `Local CPU`) with live hardware badge and Colab GPU tier dropdown (`T4`, `L4`, `G4`, `A100`, `H100`).
  - Auto-offload policy sliders (complexity threshold, max wall time, auto-stop checkbox).
  - Population size, generations, deterministic seed, and SIMP volume fraction / Gyroid toggle.
- **Center 3D / 2D Live Viewport:**
  - Streams live `GenerationEvent` updates: morphing airfoil/wing/tail overlay or live SIMP rib density heatmap + green CNC lightening-hole contours.
  - Real-time Pareto front scatter plot (e.g., $L/D$ vs. Frontal RCS dBsm, or Compliance vs. Mass Reduction %).
- **Bottom Action Bar:**
  - **Run / Cancel** (cancellation triggers immediate `ctx.Cancel()` -> `colab stop` if on Colab).
  - **Apply Best to AircraftModel** -> dispatches `evo.ApplyCandidateToModel(m, best)` into `model.Store.Commit(cmd)` with full Undo/Redo (`Ctrl+Z` / `Ctrl+Y`) and provenance stamping.

---

## 8. MCP Tools (`evo_*` Contract)

| Tool Name | Input Parameters | Output |
|---|---|---|
| `evo_probe_compute` | `{}` | Local GPU probe (`DeviceName`, `Vendor`, `VRAMBytes`, `Vulkan`, `ROCm`, `GLSLC`) + Colab CLI probe (`Available`, `Account`, `ActiveSessions`, `UsageSummary`). |
| `evo_run_part_evolution` | `part_kind`, `backend`, `colab_gpu`, `auto_policy`, `pop_size`, `generations`, `seed`, `flight_mach`, `altitude_m` | `EvolutionResult` with Pareto front, `BestCandidate`, `BackendUsed`, `RoutingReason`, `ElapsedMS`, and `GenerationHistory`. |
| `evo_run_rib_topology` | `nx`, `ny`, `volume_frac`, `penal`, `rmin`, `max_iter`, `load_case`, `gyroid_infill` | `SIMPResult` with `InitialCompliance`, `FinalCompliance`, `MassReductionPct`, `DensityGrid`, and `CutoutContours` (`[][]math3d.Vec2`). |
| `evo_apply_candidate` | `candidate_id` or `candidate` JSON | Commits `ApplyCandidateToModel(m, cand)` to active `model.Store`, returning new `RevisionID` and `DiffSummary`. |
| `evo_stop_colab_sessions` | `session_name` (optional) | Stops the specified or all active `aperture-evo-*` Colab sessions to guarantee zero runaway billing. |
