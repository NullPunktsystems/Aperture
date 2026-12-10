# Aperture Engineering Plan 07: AI-First MCP Server, Headless CLI & MDAO Optimization Framework

> **Document ID:** `APERTURE-PLAN-07`  
> **Module:** `github.com/cinderflaer/aperture` (Go 1.26+)  
> **Scope:** Model Context Protocol (MCP) server (`pkg/mcp`, `cmd/aperture-mcp`), Live IDE IPC bridge (`pkg/mcp/ipc`), Multi-Disciplinary Design Analysis & Optimization engine (`pkg/mdao`), and Headless Automation CLI (`cmd/aperture-cli`).  
> **Cross-References:**
> - `01-system-architecture.md` — Go module layout, coordinate frames (CAD/Body FRD/Stab/Wind/NED/ECEF), `pkg/model.RevisionID`, `ProvenanceHash`, `BatchCommand` undo transactions.
> - `02-geometry-cad-kernel.md` — Parametric wing/fuselage/airfoil/control-surface/store structs, watertightness & area-distribution validators, CAD/aero interchange formats.
> - `03-aerodynamics-solvers.md` — Levels 0–4 solver APIs (`WithProgress`, `RunID`, `CacheKey`), `AeroDB`, `SolverDiagnostics`.
> - `04-propulsion-structures-systems.md` — Propulsion cycle decks, mass/CG/inertia, V-n envelope, wingbox sizing, flutter screening.
> - `05-flight-dynamics-control-mission.md` — 6-DOF trim, linearization `(A,B,C,D)`, eigenmodes, MIL-STD-1797A / FAR 25 flying qualities, FBW FCS, mission & combat E-M diagrams.
> - `06-native-ui-ide.md` — Unix socket IPC (`ide-<pid>.sock`), 3D ghost preview & approve/reject workflow, headless `pkg/render` (`swrast` / Vulkan) & `pkg/plot` exporters.
> - `08-vv-benchmarks-testing.md` — MCP compliance suite, deterministic RNG seeds, golden JSON schemas, MDAO smoke-test fixture.

---

## 1. Executive Architecture & Package Topology

Aperture is designed from day one as an **AI-first industrial aerospace engineering workbench**. Every modeling, aerodynamic, propulsion, structural, flight-dynamics, visualization, and optimization capability exposed in the Native Gio IDE (`cmd/aperture`) is equally accessible — with bit-exact deterministic physics and full revision provenance — to AI models (Claude, Gemini, local LLMs via Ollama/vLLM, autonomous multi-agent engineering pipelines) through the **Model Context Protocol (MCP)** and to CI/CD clusters through the **Headless CLI**.

### 1.1 Architectural Invariants

1. **Zero GUI Dependency in Core Automation:** Neither `pkg/mcp`, `pkg/mdao`, `cmd/aperture-mcp`, nor `cmd/aperture-cli` may import `gioui.org` or `internal/ui`. Offscreen 3D rendering (`pkg/render/swrast`, optional Vulkan headless) and 2D scientific plotting (`pkg/plot`) live in pure-Go public packages so headless Linux/NixOS containers and CI runners require zero Wayland/X11 display server.
2. **SI Internal Units Everywhere:** All JSON inputs and outputs in MCP tools and CLI JSON payloads use strict **SI units** (`m`, `m^2`, `kg`, `s`, `rad`, `K`, `Pa`, `N`, `N*m`, `W`, `J`, dimensionless Mach/Re/coefficients) unless an explicit unit suffix (`_deg`, `_kt`, `_ft`, `_nm`, `_g`) is part of the field name and documented in the JSON Schema. Every numeric schema field carries a machine-readable `x-unit` annotation (e.g., `"x-unit": "m"`, `"x-unit": "rad"`, `"x-unit": "N/m^2"`).
3. **Immutable Copy-on-Write Revisions & Provenance:** Every project mutation produces an immutable `pkg/model.AircraftModel` snapshot identified by `RevisionID = "rev:" + hex(sha256(canonical_json(AircraftModel)))`. Every solver execution is keyed by `CacheKey = sha256(canonical_json(RevisionID, SolverID, SolverVersion, SolverConfig, AtmoConfig, Seed))` and assigned a time-ordered `RunID` (UUIDv7).
4. **Canonical Deterministic Serialization:** All MCP JSON tool responses use deterministic sorted-key JSON encoding with explicit IEEE-754 finite checks (never emitting `NaN` or `Inf`; non-finite solver outputs are converted to structured `SOLVER_NONFINITE` errors).
5. **Dual-Mode Execution Parity:** The exact same tool registry, JSON Schemas, and validation layer power both **Headless Standalone Mode** (`aperture-mcp --mode=headless`) and **Live IDE Attached Mode** (`aperture-mcp --mode=attach`).

### 1.2 Go Package Layout

```text
github.com/cinderflaer/aperture/
├── cmd/
│   ├── aperture-mcp/               # Standalone / IDE-attached MCP server binary
│   │   └── main.go                # Transport flags (stdio, http), mode flags, budget config
│   └── aperture-cli/               # Headless scriptable CLI & pipeline runner
│       ├── main.go
│       └── commands/              # Subcommand tree mirroring MCP tools + pipeline + report
├── pkg/
│   ├── mcp/                       # Pure-Go MCP 2025-03-26 server & protocol engine
│   │   ├── server.go              # Server lifecycle, capability negotiation, router
│   │   ├── jsonrpc.go             # JSON-RPC 2.0 framing, batching, error codes, canonical JSON
│   │   ├── transport_stdio.go     # Newline-delimited stdio transport (io.Reader/io.Writer)
│   │   ├── transport_http.go      # Streamable HTTP + SSE transport (POST/GET/DELETE /mcp)
│   │   ├── session.go             # Multi-session isolation, active project/revision, budgets
│   │   ├── backend.go             # EngineBackend interface (HeadlessBackend vs IDEAttachedBackend)
│   │   ├── backend_headless.go    # Direct in-process calls to pkg/{model,geom,aero,prop,mass,flight,render,mdao}
│   │   ├── backend_ide.go         # Live IDE Unix socket / Windows named pipe JSON-RPC client
│   │   ├── jobs.go                # Async job manager, notifications/progress, cancellation
│   │   ├── cache.go               # Content-addressed deterministic run cache (index + zstd store)
│   │   ├── registry.go            # ToolSchemaRegistry(), ResourceRegistry, PromptRegistry
│   │   ├── tools_workspace.go     # project_* tools (6)
│   │   ├── tools_geometry.go      # aircraft_inspect, wing/fuselage/airfoil/control/store/validate (8)
│   │   ├── tools_aero.go          # aero_* tools (8)
│   │   ├── tools_prop_struct.go   # engine_*, mass_*, structures_* tools (6)
│   │   ├── tools_flight.go        # flight_*, fcs_*, mission_*, combat_em_diagram (8)
│   │   ├── tools_visual.go        # render_viewport, plot_export (2)
│   │   ├── tools_mdao.go          # optimize_run, doe_sample, sensitivity_analyze, pareto_frontier_query (4)
│   │   ├── tools_jobs.go          # job_status, job_cancel (2)
│   │   ├── resources.go           # aperture:// URI router, templates, resource subscriptions
│   │   ├── prompts.go             # Built-in industrial MCP prompt templates (5)
│   │   └── errors.go              # Structured domain error codes & remediation hints
│   └── mdao/                      # Pure-Go Multi-Disciplinary Design Analysis & Optimization
│       ├── space.go               # DesignSpace, Variable, ParameterPath lens into AircraftModel
│       ├── problem.go             # Objective, Constraint, Feasibility, Evaluator DAG
│       ├── pipeline.go            # Coupled MDF/IDF aerospace evaluator with short-circuiting & caching
│       ├── driver.go              # Optimizer interface, Checkpoint, ConvergenceHistory, seeded PRNG
│       ├── nelder_mead.go         # Adaptive Gao-Han Nelder-Mead simplex
│       ├── powell.go              # Powell conjugate direction + Brent 1D line search
│       ├── de.go                  # Differential Evolution (DE/rand/1/bin & JADE) + Deb constraints
│       ├── nsga2.go               # NSGA-II multi-objective evolutionary optimizer + Pareto archive
│       ├── doe.go                 # Maximin LHS, Joe-Kuo Sobol' sequences
│       ├── sensitivity.go         # Local finite-diff/complex-step gradients & Saltelli/Jansen Sobol' indices
│       ├── surrogate_rbf.go       # RBF surrogate (Cubic, TPS, Multiquadric)
│       ├── surrogate_kriging.go   # Ordinary/Universal Kriging (Gaussian, Matern-5/2, MLE Cholesky)
│       ├── ego.go                 # Surrogate-assisted Bayesian optimization (EI, EIC, batch Kriging Believer)
│       ├── report.go              # Markdown/PDF/JSON certification & design report generator
│       └── fixtures/              # Deterministic V&V smoke-test optimization fixtures
```

### 1.3 System Integration Topology

```mermaid
flowchart LR
    subgraph Clients["AI & Automation Clients"]
        C1["Claude / Gemini / Local LLM<br/>(stdio MCP)"]
        C2["Multi-Agent Pipeline / Cloud<br/>(Streamable HTTP + SSE)"]
        C3["CI/CD & Slurm Cluster<br/>(aperture-cli)"]
    end

    subgraph MCP["pkg/mcp Server Core"]
        TR["Transports<br/>(stdio | HTTP/SSE)"]
        RT["JSON-RPC 2.0 Router<br/>& Schema Validator"]
        JM["Async Job Manager<br/>& Safety Budgets"]
        CA["Content-Addressed<br/>Run Cache (SHA-256)"]
    end

    subgraph Backends["EngineBackend Interface"]
        HB["HeadlessBackend<br/>(In-Process Go Engines)"]
        IB["IDEAttachedBackend<br/>(Unix Socket NDJSON RPC)"]
    end

    subgraph Core["Pure-Go Engineering Kernels"]
        MOD["pkg/model + pkg/geom"]
        AERO["pkg/atmo + pkg/aero"]
        FLT["pkg/prop + pkg/mass + pkg/flight"]
        MDAO["pkg/mdao (DOE/EGO/NSGA-II)"]
        REND["pkg/render (swrast/Vulkan + plot)"]
    end

    subgraph IDE["Running Aperture Native IDE (cmd/aperture)"]
        IPC["internal/ui/ipc<br/>(ide-<pid>.sock)"]
        GH["3D Ghost Overlay &<br/>Approve/Reject UI"]
        UNDO["BatchCommand<br/>Undo Stack"]
    end

    C1 --> TR
    C2 --> TR
    TR --> RT --> JM
    JM --> CA
    JM --> HB
    JM --> IB
    C3 --> HB

    HB --> MOD & AERO & FLT & MDAO & REND
    IB <-->|"ide.propose_diff /<br/>ide.proposal_decision"| IPC
    IPC --> GH --> UNDO
```

---

## 2. MCP Server Architecture, Transports & Execution Runtime

### 2.1 Protocol Compliance (MCP Specification `2025-03-26`)

`pkg/mcp` implements the Model Context Protocol natively in pure Go without heavy third-party frameworks, guaranteeing deterministic JSON marshaling, zero-allocation hot-path routing, and full testability via `io.Pipe` and `httptest.NewServer`.

- **Protocol Version Negotiation:**
  - Server advertises supported versions `["2025-03-26", "2024-11-05"]` (defaulting to `"2025-03-26"`).
  - During `initialize`, the server returns exact capabilities:
    ```json
    {
      "protocolVersion": "2025-03-26",
      "capabilities": {
        "tools": { "listChanged": false },
        "resources": { "subscribe": true, "listChanged": true },
        "prompts": { "listChanged": false },
        "logging": {},
        "completions": {}
      },
      "serverInfo": {
        "name": "aperture-mcp",
        "version": "1.0.0"
      }
    }
    ```
- **JSON-RPC 2.0 Framing & Strictness:**
  - Standard error codes: `-32700` (Parse error), `-32600` (Invalid request), `-32601` (Method not found), `-32602` (Invalid params / JSON Schema failure), `-32603` (Internal error).
  - Tool-level engineering failures (e.g., non-converged trim, non-watertight geometry, structural MoS < 0, budget exceeded) are returned as valid MCP `CallToolResult` objects with `isError: true` and a structured JSON error payload (see Section 3.1) so AI agents can inspect the physics diagnostic and self-correct rather than aborting the MCP session.
  - Supports `notifications/initialized`, `ping`, `logging/setLevel`, `notifications/progress`, `notifications/cancelled`, `notifications/resources/updated`, and `notifications/resources/list_changed`.

### 2.2 Dual Transport Layer

#### A. `stdio` Transport (`pkg/mcp/transport_stdio.go`)
Used by local desktop/CLI AI clients (Claude Desktop, Cursor, Gemini CLI, Codex, local agent harnesses).
- **Framing:** Newline-delimited JSON-RPC 2.0 (`\n`-terminated UTF-8 JSON objects; embedded newlines escaped).
- **Stdout Isolation Invariant:** `os.Stdout` is owned exclusively by the JSON-RPC writer. All internal `slog` structured logs, solver warnings, and panic recoveries are strictly routed to `os.Stderr` (or MCP `notifications/message` once initialized).
- **In-Process Test Constructor:**
  ```go
  func NewStdioTransport(r io.Reader, w io.Writer) Transport
  ```
  Allows `pkg/vv` to wire `io.Pipe()` directly in unit/integration tests with zero subprocess overhead.

#### B. Streamable HTTP / SSE Transport (`pkg/mcp/transport_http.go`)
Used by remote engineering clusters, web-based AI orchestrators, and multi-agent swarms. Implements the MCP `2025-03-26` Streamable HTTP specification on a single endpoint (`/mcp`):
- **`POST /mcp`**: Accepts JSON-RPC 2.0 requests/notifications.
  - Fast synchronous requests return `200 OK` with `Content-Type: application/json`.
  - Long-running requests carrying `_meta.progressToken` (or `Accept: text/event-stream`) upgrade the response to `200 OK` with `Content-Type: text/event-stream`, streaming `notifications/progress` and `notifications/message` events as SSE frames (`id: <event-id>\ndata: <json>\n\n`), followed by the final JSON-RPC response frame.
- **`GET /mcp`**: Opens a persistent server-to-client SSE stream for asynchronous resource update notifications (`notifications/resources/updated`) and IDE proposal decisions. Supports `Last-Event-ID` resumability using a bounded per-session ring buffer (default 1,024 events).
- **`DELETE /mcp`**: Explicitly terminates the `Mcp-Session-Id` session, cancels in-flight jobs, and releases session memory.
- **Security & Auth:**
  - Mandatory `Mcp-Session-Id` header (cryptographically random 128-bit UUIDv4) issued on `initialize`.
  - Bearer token authentication (`Authorization: Bearer <token>`, constant-time `subtle.ConstantTimeCompare`) or optional mutual TLS (`--tls-client-ca`).
  - Strict `Origin` header validation (default allowlist `localhost`/`127.0.0.1`/`[::1]` when bound to loopback to prevent DNS rebinding attacks).
  - Bind address defaults to `127.0.0.1:8765`; binding to non-loopback requires explicit `--auth-token` or `--tls-client-ca`.
- **In-Process Test Constructor:**
  ```go
  func NewHTTPHandler(srv *Server, opts HTTPTransportOptions) http.Handler
  ```
  Allows `pkg/vv` to spin up `httptest.NewServer(mcp.NewHTTPHandler(srv, opts))` deterministically.

### 2.3 Dual Operating Modes: Headless Standalone vs. Live IDE Attached

Both modes implement a single Go interface (`EngineBackend`) so every tool handler is mode-agnostic:

```go
package mcp

type EngineBackend interface {
    Mode() BackendMode // ModeHeadless | ModeIDEAttached

    // Project & revision lifecycle
    OpenProject(ctx context.Context, path string) (*ProjectState, error)
    CreateProject(ctx context.Context, req CreateProjectReq) (*ProjectState, error)
    CurrentModel(ctx context.Context) (*model.AircraftModel, model.RevisionID, error)
    ModelAtRevision(ctx context.Context, rev model.RevisionID) (*model.AircraftModel, error)

    // Transactional mutation (in IDE mode, routes through ghost-preview proposal lifecycle)
    ApplyCommands(ctx context.Context, req MutationRequest) (*MutationResult, error)
    Rollback(ctx context.Context, targetRev model.RevisionID) (*MutationResult, error)

    // Headless / IDE-delegated compute & visualization
    RenderViewport(ctx context.Context, req render.RenderRequest) (*render.RenderResult, error)
    ExportPlot(ctx context.Context, spec plot.PlotSpec) ([]byte, error)

    // Event subscription (IDE edits, user approve/reject, revision changes)
    SubscribeEvents(ctx context.Context) (<-chan BackendEvent, error)
}
```

#### Mode 1: Headless Standalone (`--mode=headless`)
- `HeadlessBackend` holds an in-process `ProjectWorkspace` with copy-on-write `AircraftModel` snapshots and executes all `pkg/geom`, `pkg/aero`, `pkg/prop`, `pkg/mass`, `pkg/flight`, `pkg/mdao`, and `pkg/render` (`swrast` or headless Vulkan) operations directly on the local worker pool.
- Zero external daemon required. Ideal for CI/CD, cloud batch agents, Claude/Gemini CLI local workflows, and MDAO cluster sweeps.

#### Mode 2: Live IDE Attached (`--mode=attach`)
Aligned with `06-native-ui-ide.md` (#15/#19):
- **Discovery & Transport:** Connects to a running `cmd/aperture` Native UI instance via Unix domain socket `$XDG_RUNTIME_DIR/aperture/ide-<pid>.sock` (Linux/macOS; Windows named pipe `\\.\pipe\aperture-ide-<pid>`). Active instances register metadata `{pid, socket_path, project_path, started_at}` in `$XDG_RUNTIME_DIR/aperture/instances.json`.
- **Framing:** Bidirectional newline-delimited JSON-RPC 2.0 over the local socket with `SO_PEERCRED` UID verification (rejecting connections from other OS users).
- **Transactional Ghost-Preview & Approve/Reject Lifecycle:**
  1. When an AI client invokes a mutating tool (e.g., `wing_upsert`, `fuselage_upsert`, `fcs_configure_laws`), `IDEAttachedBackend` constructs a `pkg/model.BatchCommand` and sends `ide.propose_diff(base_rev, commands, rationale, tool_name)` over the socket.
  2. The IDE validates `base_rev` against the currently open revision (returning `REVISION_CONFLICT` if the human engineer edited the model concurrently).
  3. **Approval Policy (configurable per-project in IDE AI/MCP panel):**
     - `review_mutations` *(default)*: The IDE renders the proposed geometry as a translucent cyan/amber **3D ghost overlay** alongside the current model, computes an instant L0/L2 polar delta card in the AI/MCP Co-Engineer panel, and pauses the MCP call (emitting `notifications/progress` with `"Awaiting engineer approval in Aperture IDE"`). The human engineer clicks **Approve** (commits atomic `BatchCommand` undo checkpoint, returns `new_rev`) or **Reject** (discards ghost, returns structured `PROPOSAL_REJECTED` with optional human feedback string so the AI can revise its design!).
     - `auto_approve`: Immediately commits the `BatchCommand` as a tagged `[AI] <tool_name>` entry on the IDE's undo stack so the engineer can hit `Ctrl+Z` at any time.
     - `read_only`: Rejects all mutating tools with `IDE_READ_ONLY_MODE`, allowing only inspection, aero/flight analysis, and rendering.
  4. **Read-Only Analysis Isolation:** Read-only compute tools (`aero_vlm_run`, `flight_trim`, `optimize_run`) fetch the immutable `AircraftModel` snapshot at `current_rev` and execute in `aperture-mcp`'s own worker pool (never blocking Gio's 240Hz UI thread!), optionally streaming `AeroFieldMesh` / `SpanLoad` results back to the IDE via `ide.publish_run_overlay(run_id, artifact_uri)` for live visualization.

### 2.4 Session Isolation, Deterministic Run Caching & Provenance

- **Session State (`pkg/mcp/session.go`):** Each MCP connection owns an isolated `SessionState` containing:
  - `SessionID string`
  - `ActiveProjectPath string`
  - `PinnedRevision model.RevisionID` (optional pin for reproducible comparisons; defaults to workspace HEAD)
  - `DefaultSeed uint64` (default `42`; overridable per tool call for deterministic V&V)
  - `Budget SessionBudget` (accumulated wall time, active job slots, memory high-water mark)
- **Content-Addressed Deterministic Run Cache (`pkg/mcp/cache.go`):**
  - Every deterministic analysis computes:
    $$\text{CacheKey} = \text{SHA256}\Big(\text{CanonicalJSON}\big(\text{RevisionID},\ \text{SolverID},\ \text{SolverVersion},\ \text{SolverConfig},\ \text{AtmoConfig},\ \text{Seed}\big)\Big)$$
  - Cache hits return immediately (`< 2 ms`) with `cache_hit: true` and the original `Provenance` record.
  - Storage layout under `<project>/.aperture/cache/`:
    - `index.db`: Embedded transactional key-value index (`bbolt` or pure-Go SQLite) mapping `CacheKey -> RunMetadata{RunID, CreatedAt, ArtifactPaths, SizeBytes, LastAccessedAt}`.
    - `blobs/<prefix>/<CacheKey>.zst`: Zstandard-compressed canonical JSON + columnar binary tensors (`.aerodb`, `.telemetry`, `.png`, `.svg`).
  - Bounded LRU eviction (configurable `--cache-max-gb=8`, pinned runs exempt).

### 2.5 Async Job Handles, Progress Notifications, Cancellation & Safety Budgets

Aerospace analyses span 5 orders of magnitude in runtime — from `< 5 ms` (`aircraft_inspect`) to hours (`aero_cfd_submit`, large `optimize_run`).

- **Hybrid Sync/Async Execution Model:**
  - Every compute tool accepts optional `execution` parameters:
    ```json
    "execution": {
      "mode": "auto | sync | async",
      "sync_timeout_ms": 15000,
      "seed": 42
    }
    ```
  - In `auto` mode: if the job completes within `sync_timeout_ms`, the full result is returned directly. If it exceeds `sync_timeout_ms` (or `mode: "async"` is requested), the tool returns a `JobHandle`:
    ```json
    {
      "status": "running",
      "job_id": "job_0193a8f2-7c10-7b2a-9e11-44c0a9d1e001",
      "run_id": "0193a8f2-7c10-7b2a-9e11-44c0a9d1e001",
      "progress_uri": "aperture://runs/0193a8f2-7c10-7b2a-9e11-44c0a9d1e001/summary",
      "eta_s": 42.5
    }
    ```
  - Clients with `_meta.progressToken` continuously receive MCP `notifications/progress`:
    ```json
    {
      "method": "notifications/progress",
      "params": {
        "progressToken": "tok-42",
        "progress": 18,
        "total": 40,
        "message": "VLM sweep M=0.78 alpha=4.0 deg (residual=1.2e-9, eta=11.4s)"
      }
    }
    ```
  - Clients without streaming progress can poll `job_status(job_id)` or cancel via `job_cancel(job_id)` or MCP `notifications/cancelled`.
- **Cooperative Cancellation:** Every MCP request binds a Go `context.WithCancel` + `context.WithTimeout`. Receiving `notifications/cancelled` immediately invokes `cancel()`, which propagates into solver loops (`pkg/aero`, `pkg/flight`, `pkg/mdao`, and `os/exec` process groups for external SU2/OpenFOAM CFD runs).
- **Strict Safety Budgets (`BudgetConfig`):**

| Resource Guard | Default Limit (Local) | Default Limit (Server/CI) | Enforcement Mechanism |
| :--- | :--- | :--- | :--- |
| Max concurrent jobs / session | `4` | `8` | Weighted semaphore in `JobManager` |
| Max CPU workers / job | `runtime.NumCPU() - 1` | Configurable `--max-workers` | Solver goroutine pool cap |
| Soft / hard memory cap | `8 GiB` / `12 GiB` | Configurable `--max-mem-gb` | `runtime/debug.SetMemoryLimit` + pre-solve matrix size check ($O(N^2)$ panel guard) |
| Max VLM / 3D Panel count | `4,000` VLM / `15,000` 3D | Configurable | Pre-allocation rejection -> `BUDGET_EXCEEDED` |
| Wall-clock timeout (fast tools) | `30 s` | `30 s` | `context.WithTimeout` |
| Wall-clock timeout (sweeps/MDAO) | `1,800 s` (30 min) | `14,400 s` (4 hr) | `context.WithTimeout` + checkpoint save on timeout |
| Max response inline payload | `2 MiB` | `2 MiB` | Large arrays/tensors auto-spill to `aperture://runs/{run_id}/...` URI with summary stats inline |

---

## 3. Complete MCP Tool Catalog (52 Tools)

### 3.1 Common Envelope, Units & Structured Error Semantics

Every tool in `pkg/mcp` follows uniform conventions:

- **Mutation / Risk Classes** (used by IDE approval policy and MCP tool annotations `readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint`):
  - `read`: Pure inspection or deterministic query; never mutates project state.
  - `mutate`: Modifies `AircraftModel` via `pkg/model.BatchCommand` (triggers 3D ghost preview & approve/reject in Live IDE Attached Mode).
  - `compute`: Deterministic physics/optimization solver on an immutable `RevisionID`; writes only to the content-addressed run cache.
  - `external`: Invokes external binaries/processes (e.g., SU2, OpenFOAM) or writes exported files outside the cache.
- **Standard Output Provenance Header:** Every `compute` tool returns a top-level `provenance` block:
  ```json
  "provenance": {
    "run_id": "0193a8f2-7c10-7b2a-9e11-44c0a9d1e001",
    "revision_id": "rev:9f86d081884c7d659a2feaa0c55ad015...",
    "cache_key": "sha256:4b227777d4dd1fc61c6f884f48641d02...",
    "cache_hit": false,
    "solver_id": "aero.vlm.l2",
    "solver_version": "1.0.0",
    "seed": 42,
    "elapsed_ms": 64.2
  }
  ```
- **Structured Domain Error Payload (`isError: true`):**
  ```json
  {
    "error": {
      "code": "SOLVER_NONCONVERGENCE",
      "message": "Trim solver failed to converge within 50 Newton iterations (residual=2.4e-2)",
      "details": { "residual_norm": 0.024, "max_force_err_n": 1820.5, "saturated_controls": ["de"] },
      "remediation": "Elevator authority saturated at de=+25 deg. Shift CG aft, increase H-tail volume coefficient, or reduce target alpha."
    }
  }
  ```
- **Canonical Error Codes:**
  `PROJECT_NOT_OPEN`, `REVISION_NOT_FOUND`, `REVISION_CONFLICT`, `COMPONENT_NOT_FOUND`, `INVALID_PARAMETER`, `INVALID_GEOMETRY`, `NON_WATERTIGHT_MESH`, `INTERFERENCE_DETECTED`, `SOLVER_NONCONVERGENCE`, `SOLVER_NONFINITE`, `SINGULAR_MATRIX`, `OUT_OF_ENVELOPE`, `BUDGET_EXCEEDED`, `JOB_NOT_FOUND`, `JOB_CANCELLED`, `PROPOSAL_REJECTED`, `IDE_READ_ONLY_MODE`, `EXTERNAL_SOLVER_UNAVAILABLE`, `EXPORT_FAILED`.

---

### 3.2 Workspace & Revision Tools (6 Tools)

| Tool Name | Class | Go Handler Binding |
| :--- | :--- | :--- |
| `project_create` | `mutate` | `pkg/storage.CreateProject` + `pkg/vv.LoadReference` |
| `project_open` | `read` | `pkg/storage.OpenProject` |
| `project_snapshot` | `mutate` | `pkg/model.Workspace.TagRevision` |
| `project_diff` | `read` | `pkg/model.Diff(revA, revB)` |
| `project_rollback` | `mutate` | `pkg/model.Workspace.Rollback` |
| `project_export` | `external` | `pkg/geom/io` + `pkg/mdao/report` |

1. **`project_create`** — Creates a new `.aperture` workspace from scratch or cloned from a built-in validated reference aircraft (`c172`, `b747_100`, `nasa_crm`, `f16_tp1538`, `hale_uav`).
   - **Input Schema:**
     ```json
     {
       "type": "object",
       "required": ["path", "name"],
       "properties": {
         "path": { "type": "string", "description": "Directory path for the new .aperture project" },
         "name": { "type": "string" },
         "template": { "type": "string", "enum": ["blank", "c172", "b747_100", "nasa_crm", "f16_tp1538", "hale_uav"], "default": "blank" },
         "aircraft_class": { "type": "string", "enum": ["ga", "transport", "fighter", "uav", "supersonic_business", "experimental"], "default": "ga" },
         "description": { "type": "string" }
       }
     }
     ```
   - **Output:** `{ "project_path", "revision_id", "schema_id": "aperture.project.v1", "component_count", "reference_dims": { "s_ref_m2", "b_ref_m", "c_ref_m" } }`.

2. **`project_open`** — Opens an existing `.aperture` project directory and loads HEAD revision into session state.
   - **Input Schema:** `{ "required": ["path"], "properties": { "path": {"type":"string"}, "revision_id": {"type":"string", "description":"Optional pin to historical revision"} } }`.
   - **Output:** `{ "project_path", "name", "revision_id", "head_revision_id", "snapshots": [...], "cached_runs": 14 }`.

3. **`project_snapshot`** — Creates an immutable named checkpoint/tag of the current `RevisionID` with an engineering rationale.
   - **Input Schema:** `{ "required": ["label"], "properties": { "label": {"type":"string"}, "notes": {"type":"string"} } }`.
   - **Output:** `{ "snapshot_id", "label", "revision_id", "timestamp_utc" }`.

4. **`project_diff`** — Computes a structured parametric & geometric delta between two `RevisionID`s or snapshot labels.
   - **Input Schema:** `{ "required": ["from_rev", "to_rev"], "properties": { "from_rev": {"type":"string"}, "to_rev": {"type":"string"}, "include_mass_delta": {"type":"boolean", "default":true} } }`.
   - **Output:** `{ "from_rev", "to_rev", "changes": [{ "path", "op": "add|remove|replace", "old_value", "new_value", "unit" }], "mass_delta_kg", "cg_delta_m": [dx, dy, dz], "s_ref_delta_m2" }`.

5. **`project_rollback`** — Restores workspace HEAD to a previous `RevisionID` or snapshot label (recorded as a reversible `BatchCommand` on the undo stack).
   - **Input Schema:** `{ "required": ["target_rev"], "properties": { "target_rev": {"type":"string"}, "rationale": {"type":"string"} } }`.
   - **Output:** `{ "previous_rev", "new_rev", "restored_from" }`.

6. **`project_export`** — Exports geometry, aero decks, flight models, or engineering certification reports.
   - **Input Schema:**
     ```json
     {
       "type": "object",
       "required": ["format", "output_path"],
       "properties": {
         "format": { "type": "string", "enum": ["step_ap214", "step_ap242", "stl", "obj", "gltf", "vsp3", "avl", "jsbsim", "report_md", "report_pdf", "report_json"] },
         "output_path": { "type": "string" },
         "revision_id": { "type": "string" },
         "include_run_ids": { "type": "array", "items": { "type": "string" } },
         "mesh_resolution": { "type": "string", "enum": ["coarse", "medium", "fine"], "default": "medium" }
       }
     }
     ```
   - **Output:** `{ "output_path", "format", "bytes_written", "sha256", "warnings": [...] }`.

---

### 3.3 Parametric Geometry & CAD Tools (8 Tools)

All coordinates are in the canonical **CAD frame** (`+X` aft [Station/FS], `+Y` right [Buttline/BL], `+Z` up [Waterline/WL], units `m`) per `01-system-architecture.md`.

7. **`aircraft_inspect`** (`read`) — Returns a structured summary of the aircraft model, component tree, reference geometry ($S_{\text{ref}}, b_{\text{ref}}, \bar{c}$), control surfaces, propulsion units, and active FCS/mass status.
   - **Input Schema:** `{ "properties": { "revision_id": {"type":"string"}, "component_ids": {"type":"array","items":{"type":"string"}}, "detail": {"type":"string","enum":["summary","full"], "default":"summary"} } }`.
   - **Output:** `{ "revision_id", "name", "reference": {"s_ref_m2", "b_ref_m", "mac_m", "mac_le_x_m", "moment_ref_cad_m": [x,y,z]}, "components": [...], "control_surfaces": [...], "engines": [...], "fuel_tanks": [...] }`.

8. **`wing_upsert`** (`mutate`) — Creates or updates a multi-section lifting surface (main wing, horizontal tail, vertical tail, canard, V-tail, LERX, winglet, ventral fin) with full spanwise lofting.
   - **Input Schema:**
     ```json
     {
       "type": "object",
       "required": ["id", "role", "origin_cad_m", "sections"],
       "properties": {
         "id": { "type": "string", "pattern": "^[a-z][a-z0-9_-]{1,47}$" },
         "role": { "type": "string", "enum": ["main_wing", "h_tail", "v_tail", "canard", "vtail_cant", "lerx", "winglet", "strake"] },
         "symmetry": { "type": "string", "enum": ["xz_mirror", "none"], "default": "xz_mirror" },
         "origin_cad_m": { "type": "array", "items": {"type":"number", "x-unit":"m"}, "minItems": 3, "maxItems": 3 },
         "incidence_deg": { "type": "number", "x-unit": "deg", "default": 0 },
         "sections": {
           "type": "array",
           "minItems": 2,
           "items": {
             "type": "object",
             "required": ["span_m", "chord_m", "airfoil_id"],
             "properties": {
               "span_m": { "type": "number", "x-unit": "m", "minimum": 0 },
               "chord_m": { "type": "number", "x-unit": "m", "exclusiveMinimum": 0 },
               "sweep_le_deg": { "type": "number", "x-unit": "deg", "default": 0 },
               "dihedral_deg": { "type": "number", "x-unit": "deg", "default": 0 },
               "twist_deg": { "type": "number", "x-unit": "deg", "default": 0 },
               "airfoil_id": { "type": "string" },
               "thickness_scale": { "type": "number", "default": 1.0 }
             }
           }
         },
         "rationale": { "type": "string" }
       }
     }
     ```
   - **Output:** `{ "revision_id", "component_id", "planform_area_m2", "span_m", "aspect_ratio", "taper_ratio", "mac_m", "mac_le_cad_m": [x,y,z], "wetted_area_m2", "internal_volume_m3" }`.

9. **`fuselage_upsert`** (`mutate`) — Creates or updates a lofted fuselage, nacelle, boom, or canopy from parametric cross-section stations (superellipse, circular, chined stealth, or arbitrary NURBS).
   - **Input Schema:** `{ "required": ["id", "origin_cad_m", "stations"], "properties": { "id": {"type":"string"}, "role": {"type":"string","enum":["fuselage","canopy","nacelle","boom","fairing"],"default":"fuselage"}, "origin_cad_m": {"type":"array","minItems":3,"maxItems":3,"items":{"type":"number","x-unit":"m"}}, "stations": {"type":"array","minItems":3,"items":{"type":"object","required":["x_m","width_m","height_m"],"properties":{"x_m":{"type":"number","x-unit":"m"},"z_center_m":{"type":"number","x-unit":"m","default":0},"width_m":{"type":"number","x-unit":"m","minimum":0},"height_m":{"type":"number","x-unit":"m","minimum":0},"superellipse_n":{"type":"number","default":2.0},"chine_angle_deg":{"type":"number","x-unit":"deg"}}}}, "rationale": {"type":"string"} } }`.
   - **Output:** `{ "revision_id", "component_id", "length_m", "max_cross_section_m2", "fineness_ratio", "wetted_area_m2", "volume_m3" }`.

10. **`airfoil_generate`** (`mutate`) — Generates or imports an airfoil section into the project airfoil library (NACA 4/5/6-series, CST Kulfan weights, biconvex/diamond supersonic, supercritical library, or Selig `.dat` coordinates).
    - **Input Schema:**
      ```json
      {
        "type": "object",
        "required": ["id", "method"],
        "properties": {
          "id": { "type": "string" },
          "method": { "type": "string", "enum": ["naca4", "naca5", "naca6", "cst", "biconvex", "diamond", "library", "selig_points"] },
          "designation": { "type": "string", "description": "e.g. '2412', '64A210', 'SC(2)-0714'" },
          "thickness_ratio": { "type": "number", "description": "t/c for biconvex/diamond" },
          "max_t_loc": { "type": "number", "default": 0.5 },
          "cst_upper": { "type": "array", "items": {"type":"number"} },
          "cst_lower": { "type": "array", "items": {"type":"number"} },
          "te_gap_ratio": { "type": "number", "default": 0.0 },
          "num_points": { "type": "integer", "minimum": 61, "maximum": 401, "default": 161 },
          "points": { "type": "array", "items": {"type":"array","minItems":2,"maxItems":2,"items":{"type":"number"}} }
        }
      }
      ```
    - **Output:** `{ "revision_id", "airfoil_id", "max_thickness_ratio", "max_thickness_xc", "max_camber_ratio", "le_radius_ratio", "te_wedge_deg", "point_count" }`.

11. **`control_surface_upsert`** (`mutate`) — Attaches or updates an articulated control surface (aileron, elevator, elevon, flaperon, rudder, stabilator, flap, slat, spoiler, speedbrake) on a parent lifting surface with hinge line and NASA/Roskam sign conventions.
    - **Input Schema:** `{ "required": ["id", "parent_wing_id", "type", "eta_inboard", "eta_outboard", "chord_fraction", "min_deflection_deg", "max_deflection_deg"], "properties": { "id":{"type":"string"}, "parent_wing_id":{"type":"string"}, "type":{"type":"string","enum":["aileron","elevator","elevon","flaperon","rudder","stabilator","plain_flap","slotted_flap","fowler_flap","slat","spoiler","speedbrake"]}, "eta_inboard":{"type":"number","minimum":0,"maximum":1}, "eta_outboard":{"type":"number","minimum":0,"maximum":1}, "chord_fraction":{"type":"number","exclusiveMinimum":0,"maximum":1}, "symmetry_mode":{"type":"string","enum":["symmetric","antisymmetric","single"],"default":"symmetric"}, "min_deflection_deg":{"type":"number","x-unit":"deg"}, "max_deflection_deg":{"type":"number","x-unit":"deg"}, "max_rate_deg_s":{"type":"number","x-unit":"deg/s","default":60}, "control_slot":{"type":"integer","minimum":0,"maximum":15} } }`.
    - **Output:** `{ "revision_id", "control_surface_id", "area_m2", "hinge_line_cad_m": [[x0,y0,z0],[x1,y1,z1]], "control_slot" }`.

12. **`store_upsert`** (`mutate`) — Adds or updates external pylons, fuel drop tanks, sensor pods, or ordnance stores (impacting drag buildup, supersonic area rule, and asymmetric mass/inertia).
    - **Input Schema:** `{ "required": ["id", "station_cad_m", "mass_kg", "length_m", "diameter_m"], "properties": { "id":{"type":"string"}, "type":{"type":"string","enum":["drop_tank","missile","bomb","sensor_pod","pylon"]}, "station_cad_m":{"type":"array","minItems":3,"maxItems":3,"items":{"type":"number","x-unit":"m"}}, "symmetry":{"type":"string","enum":["xz_mirror","none"],"default":"xz_mirror"}, "mass_kg":{"type":"number","x-unit":"kg"}, "fuel_mass_kg":{"type":"number","x-unit":"kg","default":0}, "length_m":{"type":"number","x-unit":"m"}, "diameter_m":{"type":"number","x-unit":"m"}, "cd0_ref":{"type":"number","default":0.12}, "jettisonable":{"type":"boolean","default":true} } }`.
    - **Output:** `{ "revision_id", "store_id", "wetted_area_m2", "total_mass_added_kg" }`.

13. **`component_remove`** (`mutate`) — Removes a wing, fuselage, control surface, store, or engine by ID (fails safely if other components reference it unless `cascade: true`).
    - **Input Schema:** `{ "required": ["id"], "properties": { "id":{"type":"string"}, "cascade":{"type":"boolean","default":false}, "rationale":{"type":"string"} } }`.
    - **Output:** `{ "revision_id", "removed_ids": [...] }`.

14. **`geometry_validate`** (`read`) — Runs comprehensive geometric integrity, watertightness (Euler characteristic $\chi = V - E + F = 2$ per closed shell), component interference/self-intersection checks, wetted area, MAC, and Mach-plane cross-sectional area distribution $A(x,\theta)$.
    - **Input Schema:** `{ "properties": { "revision_id":{"type":"string"}, "check_watertight":{"type":"boolean","default":true}, "check_interference":{"type":"boolean","default":true}, "compute_area_dist":{"type":"boolean","default":true}, "area_dist_mach":{"type":"number","default":1.0} } }`.
    - **Output:** `{ "valid": true, "watertight_shells": [{"component_id", "euler_char": 2, "watertight": true, "open_edges": 0}], "interferences": [...], "s_ref_m2", "b_ref_m", "mac_m", "total_wetted_area_m2", "wetted_area_ratio", "area_distribution": {"max_area_m2", "length_m", "volume_m3", "sears_haack_ratio"} }`.

---

### 3.4 Aerodynamics & Wind-Tunnel Tools (8 Tools)

Aligned with `03-aerodynamics-solvers.md` (#12, #17) and `08-vv-benchmarks-testing.md` (#13). Every aero tool returns `provenance` and `diagnostics: { converged, iterations, final_residual, cond_est, elapsed_ns, warnings }`.

15. **`aero_airfoil_polar`** (`compute`) — Runs Level-1 2D viscous XFoil-class panel + integral boundary-layer solver across an $\alpha$ schedule.
    - **Input Schema:** `{ "required": ["airfoil_id", "reynolds", "mach", "alpha_deg"], "properties": { "airfoil_id":{"type":"string"}, "reynolds":{"type":"number","exclusiveMinimum":0}, "mach":{"type":"number","minimum":0,"maximum":0.95}, "alpha_deg":{"type":"array","items":{"type":"number","x-unit":"deg"},"minItems":1}, "ncrit":{"type":"number","default":9.0}, "forced_trip_upper":{"type":"number","minimum":0,"maximum":1}, "forced_trip_lower":{"type":"number","minimum":0,"maximum":1}, "include_cp_cf":{"type":"boolean","default":false} } }`.
    - **Output:** `{ "provenance", "diagnostics", "polar": [{"alpha_deg", "cl", "cd", "cdp", "cdf", "cm_c4", "xtr_upper", "xtr_lower", "xsep_upper", "xsep_lower", "converged"}], "summary": {"cl_alpha_per_rad", "alpha_zero_lift_deg", "cl_max", "cd_min", "ld_max"}, "artifact_uri": "aperture://runs/{run_id}/polar2d" }`.

16. **`aero_vlm_run`** (`compute`) — Runs Level-2 3D Vortex Lattice Method (horseshoe or vortex-ring) with Trefftz-plane induced drag, Prandtl-Glauert compressibility, optional viscous strip-theory coupling, ground effect, and rotary/control derivatives.
    - **Input Schema:**
      ```json
      {
        "type": "object",
        "required": ["mach", "alpha_deg"],
        "properties": {
          "mach": { "type": "number", "minimum": 0, "maximum": 0.92 },
          "alpha_deg": { "type": "number", "x-unit": "deg" },
          "beta_deg": { "type": "number", "x-unit": "deg", "default": 0 },
          "altitude_m": { "type": "number", "x-unit": "m", "default": 0 },
          "controls_deg": { "type": "object", "additionalProperties": {"type":"number", "x-unit":"deg"} },
          "viscous_coupling": { "type": "boolean", "default": true },
          "compute_derivatives": { "type": "boolean", "default": true },
          "ground_height_m": { "type": "number", "x-unit": "m", "description": "Omit for free air" },
          "panel_density": { "type": "string", "enum": ["coarse", "medium", "fine"], "default": "medium" }
        }
      }
      ```
    - **Output:** `{ "provenance", "diagnostics", "coeffs": {"CL", "CDi_trefftz", "CDi_nearfield", "CD_viscous", "CD_total", "CY", "Cl", "Cm", "Cn", "oswald_e"}, "derivatives": {"CL_alpha", "Cm_alpha", "CY_beta", "Cl_beta", "Cn_beta", "CL_q", "Cm_q", "Cl_p", "Cn_p", "Cl_r", "Cn_r", "control_derivs": {...}, "hinge_moments": {...}}, "neutral_point_cad_x_m", "static_margin_mac", "artifact_uri": "aperture://runs/{run_id}/vlm" }`.

17. **`aero_panel_run`** (`compute`) — Runs Level-3 3D thick-body source-doublet panel method (Morino/Katz-Plotkin) for wing-body-nacelle interference and accurate 3D surface $C_p(x,y,z)$.
    - **Input Schema:** `{ "required": ["mach", "alpha_deg"], "properties": { "mach":{"type":"number","minimum":0,"maximum":0.85}, "alpha_deg":{"type":"number","x-unit":"deg"}, "beta_deg":{"type":"number","x-unit":"deg","default":0}, "solver":{"type":"string","enum":["lu","gmres"],"default":"gmres"}, "gmres_tol":{"type":"number","default":1e-7}, "mesh_resolution":{"type":"string","enum":["coarse","medium","fine"],"default":"medium"} } }`.
    - **Output:** `{ "provenance", "diagnostics", "panel_count", "coeffs": {"CL","CDi","CY","Cl","Cm","Cn"}, "cp_min", "cp_max", "cp_crit", "artifact_uri": "aperture://runs/{run_id}/panel3d" }`.

18. **`aero_supersonic_wave_drag`** (`compute`) — Computes supersonic Eminton-Lord / Sears-Haack area-rule wave drag from Mach-cut cross-sectional areas $A(x,\theta)$, transonic $M_{dd}$ (Korn), and Polhamus delta/LERX vortex lift where applicable.
    - **Input Schema:** `{ "required": ["mach_list"], "properties": { "mach_list":{"type":"array","items":{"type":"number","minimum":0.6,"maximum":5.0},"minItems":1}, "roll_cuts":{"type":"integer","minimum":8,"maximum":64,"default":16}, "x_stations":{"type":"integer","minimum":50,"maximum":500,"default":200} } }`.
    - **Output:** `{ "provenance", "m_dd_korn", "results": [{"mach", "cd_wave", "cd_wave_sears_haack_min", "area_rule_efficiency", "max_da_dx_location_m"}], "artifact_uri": "aperture://runs/{run_id}/wavedrag" }`.

19. **`aero_drag_buildup`** (`compute`) — Runs Level-0 component drag buildup (Raymer/DATCOM/Hoerner) returning a full wetted-area & parasitic drag breakdown.
    - **Input Schema:** `{ "required": ["mach", "altitude_m"], "properties": { "mach":{"type":"number"}, "altitude_m":{"type":"number","x-unit":"m"}, "laminar_fraction_wing":{"type":"number","default":0.1}, "excrescence_factor":{"type":"number","default":0.06}, "gear_deployed":{"type":"boolean","default":false}, "speedbrake_fraction":{"type":"number","minimum":0,"maximum":1,"default":0} } }`.
    - **Output:** `{ "provenance", "cd0_total", "components": [{"id", "reynolds", "cf", "form_factor", "interference_q", "s_wet_m2", "cd0_contrib", "percent_total"}], "reynolds_mac" }`.

20. **`aero_sweep`** (`compute`) — Executes a parallelized multi-dimensional aerodynamic sweep over $(M, \alpha, \beta, \delta_e, \delta_a, \delta_r, \delta_f)$ at chosen fidelity level (`l0`, `l2_vlm`, `l3_panel`, `hybrid_highspeed`).
    - **Input Schema:** `{ "required": ["fidelity", "mach", "alpha_deg"], "properties": { "fidelity":{"type":"string","enum":["l0","l2_vlm","l3_panel","hybrid_highspeed"]}, "mach":{"type":"array","items":{"type":"number"},"minItems":1}, "alpha_deg":{"type":"array","items":{"type":"number","x-unit":"deg"},"minItems":1}, "beta_deg":{"type":"array","items":{"type":"number","x-unit":"deg"},"default":[0]}, "altitude_m":{"type":"number","x-unit":"m","default":0}, "control_matrix":{"type":"object"}, "execution":{"$ref":"#/$defs/ExecutionOpts"} } }`.
    - **Output:** `{ "provenance", "point_count", "converged_count", "ld_max", "cl_max", "artifact_uri": "aperture://runs/{run_id}/polars" }`.

21. **`aero_build_database`** (`compute`) — Builds and persists a full `aperture.aerodb.v1` multi-dimensional lookup tensor + optional Kriging/RBF surrogate for 6-DOF flight dynamics.
    - **Input Schema:** `{ "required": ["envelope"], "properties": { "envelope":{"type":"object","required":["mach_grid","alpha_deg_grid","beta_deg_grid"],"properties":{"mach_grid":{"type":"array","items":{"type":"number"}},"alpha_deg_grid":{"type":"array","items":{"type":"number"}},"beta_deg_grid":{"type":"array","items":{"type":"number"}},"altitude_m_grid":{"type":"array","items":{"type":"number"}},"include_controls":{"type":"boolean","default":true},"include_rotary_derivs":{"type":"boolean","default":true},"include_high_aoa_polhamus":{"type":"boolean","default":false}}}, "fidelity":{"type":"string","enum":["l0","l2_vlm","l3_panel","hybrid_highspeed"],"default":"l2_vlm"}, "set_active":{"type":"boolean","default":true}, "execution":{"$ref":"#/$defs/ExecutionOpts"} } }`.
    - **Output:** `{ "provenance", "aerodb_id", "tensor_shape": [...], "memory_bytes", "artifact_uri": "aperture://runs/{run_id}/aerodb" }`.

22. **`aero_cfd_submit`** (`external`) — Asynchronous Level-4 external CFD bridge: exports watertight mesh, generates SU2 or OpenFOAM case deck, launches local/remote solver with live residual streaming via `notifications/progress`, and ingests surface $C_p/C_f$ into `AeroDB`.
    - **Input Schema:** `{ "required": ["backend", "mach", "alpha_deg", "altitude_m"], "properties": { "backend":{"type":"string","enum":["su2","openfoam"]}, "turbulence_model":{"type":"string","enum":["euler","sa","sst"],"default":"sst"}, "mach":{"type":"number"}, "alpha_deg":{"type":"number","x-unit":"deg"}, "beta_deg":{"type":"number","x-unit":"deg","default":0}, "altitude_m":{"type":"number","x-unit":"m"}, "max_iterations":{"type":"integer","default":1000}, "residual_target":{"type":"number","default":1e-6}, "mpi_ranks":{"type":"integer","default":4}, "execution":{"$ref":"#/$defs/ExecutionOpts"} } }`.
    - **Output:** `JobHandle` (async) resolving to `{ "provenance", "converged", "iterations", "final_residual", "coeffs": {"CL","CD","CDp","CDf","Cm"}, "residuals_uri": "aperture://runs/{run_id}/cfd/residuals", "surface_uri": "aperture://runs/{run_id}/cfd/surface" }`.

---

### 3.5 Propulsion, Mass & Structures Tools (6 Tools)

Aligned with `04-propulsion-structures-systems.md` (#21):

23. **`engine_configure_cycle`** (`mutate`) — Configures a propulsion unit's thermodynamic cycle parameters (turbojet, afterburning fighter turbofan, high-bypass civil turbofan, turboprop, piston+BEMT prop, electric, or rocket) and inlet/nozzle/TVC geometry.
    - **Input Schema:**
      ```json
      {
        "type": "object",
        "required": ["id", "cycle_type", "station_cad_m"],
        "properties": {
          "id": { "type": "string" },
          "cycle_type": { "type": "string", "enum": ["turbojet", "turbofan_low_bpr_ab", "turbofan_high_bpr", "turboprop", "piston_bemt", "electric_bemt", "rocket"] },
          "count": { "type": "integer", "minimum": 1, "default": 1 },
          "station_cad_m": { "type": "array", "minItems": 3, "maxItems": 3, "items": {"type":"number","x-unit":"m"} },
          "design_point": {
            "type": "object",
            "properties": {
              "mass_flow_kg_s": { "type": "number", "x-unit": "kg/s" },
              "bpr": { "type": "number", "default": 0 },
              "opr": { "type": "number", "default": 25 },
              "fpr": { "type": "number", "default": 1.6 },
              "tit_k": { "type": "number", "x-unit": "K", "default": 1650 },
              "ab_temp_k": { "type": "number", "x-unit": "K" },
              "inlet_type": { "type": "string", "enum": ["pitot", "mil_e_5008b", "2d_ramp", "dsi"], "default": "pitot" },
              "nozzle_type": { "type": "string", "enum": ["convergent", "con_di"], "default": "convergent" },
              "tvc_max_deg": { "type": "number", "x-unit": "deg", "default": 0 }
            }
          }
        }
      }
      ```
    - **Output:** `{ "revision_id", "engine_id", "sls_dry_thrust_n", "sls_ab_thrust_n", "sls_tsfc_kg_n_s", "stations_0_to_9": [{"station_id", "name", "tt_k", "pt_pa", "mach", "gamma"}] }`.

24. **`engine_generate_deck`** (`compute`) — Sweeps the 1D Brayton/propulsion solver over $(M, h, \text{PLA})$ to build an installed thrust, TSFC, mass-flow, and spillage drag deck (`EngineDeck`) for 6-DOF & mission analysis.
    - **Input Schema:** `{ "required": ["engine_id", "mach_grid", "altitude_m_grid"], "properties": { "engine_id":{"type":"string"}, "mach_grid":{"type":"array","items":{"type":"number"}}, "altitude_m_grid":{"type":"array","items":{"type":"number","x-unit":"m"}}, "pla_grid":{"type":"array","items":{"type":"number"},"default":[0.0,0.25,0.5,0.75,1.0,1.2]}, "set_active":{"type":"boolean","default":true} } }`.
    - **Output:** `{ "provenance", "engine_id", "max_thrust_n", "min_tsfc_kg_n_s", "grid_points", "artifact_uri": "aperture://runs/{run_id}/engine_deck" }`.

25. **`mass_compute_cg_inertia`** (`compute`) — Computes total mass, 3D CG (CAD frame), full $3\times 3$ inertia tensor ($I_{xx}, I_{yy}, I_{zz}, I_{xz}$ in Body FRD about CG), Class I/II component weight breakdown, and fuel-burn CG travel envelope (`MassReport`).
    - **Input Schema:** `{ "properties": { "revision_id":{"type":"string"}, "fuel_fraction":{"type":"number","minimum":0,"maximum":1,"default":1.0}, "payload_kg":{"type":"number","x-unit":"kg"}, "stores_loaded":{"type":"array","items":{"type":"string"}}, "gear_deployed":{"type":"boolean","default":false}, "compute_cg_envelope":{"type":"boolean","default":true} } }`.
    - **Output:** `{ "provenance", "total_mass_kg", "empty_mass_kg", "fuel_mass_kg", "cg_cad_m": [x,y,z], "cg_mac_fraction", "inertia_body_kg_m2": {"ixx","iyy","izz","ixz","ixy","iyz"}, "cg_envelope_mac": {"most_fwd","most_aft"}, "breakdown": [...], "artifact_uri": "aperture://runs/{run_id}/mass_report" }`.

26. **`structures_vn_envelope`** (`compute`) — Generates the FAR Part 23/25 or MIL-A-8861 V-n maneuver & gust load factor diagram (`VnEnvelope`) and identifies critical corner load cases.
    - **Input Schema:** `{ "required": ["standard", "altitude_m"], "properties": { "standard":{"type":"string","enum":["far23","far25","mil_a_8861"]}, "altitude_m":{"type":"number","x-unit":"m"}, "mass_kg":{"type":"number","x-unit":"kg"}, "n_pos_limit":{"type":"number"}, "n_neg_limit":{"type":"number"}, "v_cruise_eas_m_s":{"type":"number","x-unit":"m/s"}, "v_dive_eas_m_s":{"type":"number","x-unit":"m/s"} } }`.
    - **Output:** `{ "provenance", "vs1_m_s", "va_m_s", "vc_m_s", "vd_m_s", "n_max_maneuver", "n_max_gust", "n_ultimate", "critical_corners": [...], "artifact_uri": "aperture://runs/{run_id}/vn_envelope" }`.

27. **`structures_wingbox_check`** (`compute`) — Integrates spanwise aerodynamic + inertial/fuel loads into $V(y), M(y), T(y)$ and evaluates preliminary wingbox beam stresses, buckling, and Margin of Safety (`WingboxReport`).
    - **Input Schema:** `{ "required": ["wing_id", "load_factor_nz", "mach", "altitude_m"], "properties": { "wing_id":{"type":"string"}, "load_factor_nz":{"type":"number"}, "mach":{"type":"number"}, "altitude_m":{"type":"number","x-unit":"m"}, "material":{"type":"string","enum":["al_7075_t6","ti_6al_4v","cfrp_im7"],"default":"al_7075_t6"}, "safety_factor":{"type":"number","default":1.5}, "fuel_relief":{"type":"boolean","default":true} } }`.
    - **Output:** `{ "provenance", "root_shear_n", "root_bending_nm", "root_torsion_nm", "min_mos", "critical_eta", "tip_deflection_m", "estimated_wingbox_mass_kg", "pass": true, "artifact_uri": "aperture://runs/{run_id}/wingbox" }`.

28. **`structures_flutter_screen`** (`compute`) — Runs static torsional divergence ($q_D$), aileron control reversal speed, and 2-DOF / modal $p$-$k$ flutter screening (`FlutterReport`).
    - **Input Schema:** `{ "required": ["wing_id", "altitude_m", "v_dive_eas_m_s"], "properties": { "wing_id":{"type":"string"}, "altitude_m":{"type":"number","x-unit":"m"}, "v_dive_eas_m_s":{"type":"number","x-unit":"m/s"}, "mach_sweep":{"type":"array","items":{"type":"number"}} } }`.
    - **Output:** `{ "provenance", "v_divergence_eas_m_s", "v_reversal_eas_m_s", "v_flutter_eas_m_s", "flutter_freq_hz", "flutter_margin_ratio", "pass_15pct_margin": true, "artifact_uri": "aperture://runs/{run_id}/flutter" }`.

---

### 3.6 6-DOF Flight Dynamics, Stability, Control & Mission Tools (8 Tools)

Aligned with `05-flight-dynamics-control-mission.md` (#21), using canonical 12-state vector $x = [u, v, w, p, q, r, \phi, \theta, \psi, p_N, p_E, p_D]^T$ and input vector $u = [\delta_e, \delta_a, \delta_r, \delta_f, \text{throttle}, \delta_{\text{tv,p}}, \delta_{\text{tv,y}}]^T$.

29. **`flight_trim`** (`compute`) — Solves nonlinear 6-DOF trim via Levenberg-Marquardt / Newton-Raphson for level cruise, climb/descent, steady coordinated turn, steady sideslip, or OEI $V_{MC}$ (`TrimResult`).
    - **Input Schema:** `{ "required": ["mode", "altitude_m"], "properties": { "mode":{"type":"string","enum":["level","climb","coordinated_turn","sideslip","oei_vmc"]}, "mach":{"type":"number"}, "eas_m_s":{"type":"number","x-unit":"m/s"}, "altitude_m":{"type":"number","x-unit":"m"}, "gamma_deg":{"type":"number","x-unit":"deg","default":0}, "bank_deg":{"type":"number","x-unit":"deg","default":0}, "beta_deg":{"type":"number","x-unit":"deg","default":0}, "load_factor_nz":{"type":"number"}, "failed_engine_id":{"type":"string"}, "fuel_fraction":{"type":"number","default":0.8} } }`.
    - **Output:** `{ "provenance", "diagnostics": {"converged", "iterations", "residual_norm", "cond_est"}, "state_trim": {"alpha_deg", "beta_deg", "theta_deg", "phi_deg", "tas_m_s", "mach"}, "controls_trim": {"de_deg", "da_deg", "dr_deg", "throttle", "tv_pitch_deg"}, "thrust_required_n", "ld_trimmed", "saturated_controls": [...], "artifact_uri": "aperture://runs/{run_id}/trim" }`.

30. **`flight_linearize_eigenmodes`** (`compute`) — Linearizes 6-DOF EOM around a trim point via central-difference or complex-step Jacobian to produce $(A,B,C,D)$ (`LinearModel`) and automatically classifies all longitudinal & lateral-directional eigenmodes (`EigenmodeReport`).
    - **Input Schema:** `{ "required": ["trim_run_id"], "properties": { "trim_run_id":{"type":"string"}, "include_closed_loop_fcs":{"type":"boolean","default":false}, "perturbation_method":{"type":"string","enum":["central_diff","complex_step"],"default":"central_diff"} } }`.
    - **Output:** `{ "provenance", "state_names": ["u","v","w","p","q","r","phi","theta","psi","pN","pE","pD"], "input_names": [...], "modes": [{"name": "short_period|phugoid|dutch_roll|roll_subsidence|spiral", "eigenvalues": [{"re","im"}], "omega_n_rad_s", "zeta", "t_half_s", "t_double_s", "period_s", "cap"}], "static_margin_mac", "artifact_uri": "aperture://runs/{run_id}/eigenmodes" }`.

31. **`flight_flying_qualities_audit`** (`compute`) — Evaluates open-loop or closed-loop eigenmodes & transient response against MIL-STD-1797A (Class I–IV, Category A/B/C) and FAR Part 25 (`HQReport`).
    - **Input Schema:** `{ "required": ["eigenmodes_run_id", "aircraft_class", "flight_phase"], "properties": { "eigenmodes_run_id":{"type":"string"}, "standard":{"type":"string","enum":["mil_std_1797a","far25"],"default":"mil_std_1797a"}, "aircraft_class":{"type":"string","enum":["I","II","III","IV"]}, "flight_phase":{"type":"string","enum":["A","B","C"]} } }`.
    - **Output:** `{ "provenance", "overall_level": 1, "criteria": [{"criterion": "short_period_zeta", "value": 0.68, "level1_bounds": [0.35, 1.30], "level": 1, "pass": true}], "recommendations": [...], "artifact_uri": "aperture://runs/{run_id}/hq_report" }`.

32. **`fcs_configure_laws`** (`mutate`) — Configures or updates the Fly-By-Wire / Stability Augmentation System (`FCSGraph`: SAS/CAS, gain-scheduled PID over $(M, \bar{q})$, LQR/LQG, NDI/INDI, and envelope protections: $\alpha$-limiter, $N_z$-limiter, roll-rate/bank limiter).
    - **Input Schema:** `{ "required": ["architecture"], "properties": { "architecture":{"type":"string","enum":["open_loop","sas_pid","cas_gain_scheduled","lqr","ndi","custom_graph"]}, "envelope_protections":{"type":"object","properties":{"alpha_max_deg":{"type":"number"},"nz_max":{"type":"number"},"nz_min":{"type":"number"},"roll_rate_max_deg_s":{"type":"number"}}}, "gain_schedules":{"type":"array","items":{"type":"object"}}, "graph":{"type":"object","description":"Typed FCSGraph nodes & signal edges"}, "rationale":{"type":"string"} } }`.
    - **Output:** `{ "revision_id", "fcs_node_count", "protected_axes": [...], "validated": true }`.

33. **`fcs_stability_margins`** (`compute`) — Breaks the feedback loop at specified actuator/sensor channels and computes Bode/Nyquist gain margin (dB), phase margin (deg), crossover frequencies, and Nichols robustness (`BodeSweep`).
    - **Input Schema:** `{ "required": ["trim_run_id", "loop_break_channel"], "properties": { "trim_run_id":{"type":"string"}, "loop_break_channel":{"type":"string","enum":["pitch_elevator","roll_aileron","yaw_rudder","all"]}, "freq_min_rad_s":{"type":"number","default":0.1}, "freq_max_rad_s":{"type":"number","default":200.0}, "points":{"type":"integer","default":200} } }`.
    - **Output:** `{ "provenance", "channels": [{"channel", "gain_margin_db", "phase_margin_deg", "w_gc_rad_s", "w_pc_rad_s", "pass_mil_9490d": true}], "artifact_uri": "aperture://runs/{run_id}/bode" }`.

34. **`flight_simulate_maneuver`** (`compute`) — Runs deterministic nonlinear 6-DOF time-domain simulation (`SimTrajectory`) for standard flight-test inputs (step, doublet, 3-2-1-1, wind-up pull-up, 360° roll, OEI cut, takeoff, landing) with optional Dryden/von Kármán turbulence.
    - **Input Schema:** `{ "required": ["maneuver", "duration_s"], "properties": { "trim_run_id":{"type":"string"}, "maneuver":{"type":"string","enum":["step","doublet","3211","pull_up","roll","oei_cut","takeoff","landing","custom_script"]}, "axis":{"type":"string","enum":["pitch","roll","yaw","throttle"]}, "amplitude":{"type":"number"}, "duration_s":{"type":"number","x-unit":"s","maximum":3600}, "dt_s":{"type":"number","x-unit":"s","default":0.005}, "integrator":{"type":"string","enum":["rk4","dopri54","symplectic"],"default":"rk4"}, "turbulence":{"type":"object","properties":{"model":{"type":"string","enum":["none","dryden","von_karman"],"default":"none"},"severity":{"type":"string","enum":["light","moderate","severe"]}}}, "fcs_enabled":{"type":"boolean","default":true}, "execution":{"$ref":"#/$defs/ExecutionOpts"} } }`.
    - **Output:** `{ "provenance", "sample_count", "peaks": {"max_alpha_deg", "max_beta_deg", "max_nz", "min_nz", "max_qbar_pa", "max_roll_rate_deg_s"}, "envelope_violations": [...], "ground_roll_m", "artifact_uri": "aperture://runs/{run_id}/trajectory" }`.

35. **`mission_analyze_profile`** (`compute`) — Executes multi-segment time-marching / Breguet mission analysis (takeoff, climb, cruise, combat/loiter, descent, reserves, landing) and optional payload-range diagram (`MissionResult`).
    - **Input Schema:** `{ "required": ["segments"], "properties": { "segments":{"type":"array","minItems":1,"items":{"type":"object","required":["type"],"properties":{"type":{"type":"string","enum":["takeoff","climb","cruise","dash","loiter","combat","descent","reserve","landing"]},"mach":{"type":"number"},"altitude_m":{"type":"number","x-unit":"m"},"range_m":{"type":"number","x-unit":"m"},"duration_s":{"type":"number","x-unit":"s"},"drop_store_ids":{"type":"array","items":{"type":"string"}}}}}, "compute_payload_range":{"type":"boolean","default":false} } }`.
    - **Output:** `{ "provenance", "feasible": true, "total_range_m", "total_time_s", "fuel_burned_kg", "fuel_remaining_kg", "takeoff_balanced_field_m", "landing_distance_m", "service_ceiling_m", "segment_breakdown": [...], "artifact_uri": "aperture://runs/{run_id}/mission" }`.

36. **`combat_em_diagram`** (`compute`) — Computes fighter Energy-Maneuverability Specific Excess Power $P_s(M, h, N_z)$ contours, sustained & instantaneous turn-rate doghouse, corner velocity, and acceleration times (`EMDiagram`).
    - **Input Schema:** `{ "required": ["altitude_m_list", "mach_min", "mach_max"], "properties": { "altitude_m_list":{"type":"array","items":{"type":"number","x-unit":"m"},"minItems":1}, "mach_min":{"type":"number"}, "mach_max":{"type":"number"}, "mach_steps":{"type":"integer","default":25}, "pla":{"type":"number","default":1.2,"description":"1.0=Mil, 1.2=Max AB"}, "nz_max_structural":{"type":"number","default":9.0}, "fuel_fraction":{"type":"number","default":0.5} } }`.
    - **Output:** `{ "provenance", "corner_velocity_m_s", "max_sustained_turn_rate_deg_s", "max_inst_turn_rate_deg_s", "ps_max_m_s", "accel_m08_to_m16_s", "artifact_uri": "aperture://runs/{run_id}/em_diagram" }`.

---

### 3.7 Visual Inspection Tools for Multimodal AI (2 Tools)

Designed explicitly for multimodal AI models (Claude, Gemini, etc.) to visually inspect geometry, pressure fields, flow physics, and certification plots without needing a display server. Backed by `pkg/render` (`swrast` deterministic software rasterizer or headless Vulkan) and `pkg/plot` (#15, #22).

37. **`render_viewport`** (`compute`) — Renders a deterministic 3D or orthographic CAD/Aero viewport image and returns it directly as an MCP `image` content block (`image/png`, base64) and/or saves to a project artifact URI.
    - **Input Schema:**
      ```json
      {
        "type": "object",
        "required": ["view"],
        "properties": {
          "view": { "type": "string", "enum": ["3view_ortho", "iso_front_right", "iso_rear_left", "top", "front", "side", "slice_x", "custom_camera"] },
          "width_px": { "type": "integer", "minimum": 256, "maximum": 3840, "default": 1280 },
          "height_px": { "type": "integer", "minimum": 256, "maximum": 2160, "default": 720 },
          "overlay": { "type": "string", "enum": ["cad_matte", "wireframe", "cp_heatmap", "cf_heatmap", "streamlines", "vortex_wake", "mach_cone", "internal_structure"], "default": "cad_matte" },
          "colormap": { "type": "string", "enum": ["viridis", "turbo", "coolwarm"], "default": "coolwarm" },
          "run_id": { "type": "string", "description": "Aero run_id for Cp/Cf/streamlines/Mach cone overlays" },
          "slice_x_m": { "type": "number", "x-unit": "m", "description": "Cross-section station for view='slice_x'" },
          "show_annotations": { "type": "boolean", "default": true, "description": "Draw CG, NP, AC, MAC, colorbar & scale bar" },
          "backend": { "type": "string", "enum": ["auto", "software", "vulkan"], "default": "auto" },
          "return_inline_base64": { "type": "boolean", "default": true }
        }
      }
      ```
    - **Output:** MCP multi-content response: `[ { "type": "text", "text": "{\"provenance\":..., \"artifact_uri\":\"aperture://runs/{run_id}/render.png\", \"camera\":...}" }, { "type": "image", "mimeType": "image/png", "data": "<base64>" } ]`.

38. **`plot_export`** (`compute`) — Renders publication-grade 2D scientific engineering plots via `pkg/plot.Export` (`PNG` or `SVG`) with optional multi-revision overlay comparisons.
    - **Input Schema:** `{ "required": ["plot_type", "run_ids"], "properties": { "plot_type":{"type":"string","enum":["airfoil_polar","drag_polar","spanload","area_distribution","vn_envelope","wingbox_vmt","root_locus","bode","em_doghouse","payload_range","pareto_front","telemetry_strip"]}, "run_ids":{"type":"array","items":{"type":"string"},"minItems":1}, "format":{"type":"string","enum":["png","svg"],"default":"png"}, "width_px":{"type":"integer","default":1200}, "height_px":{"type":"integer","default":800}, "theme":{"type":"string","enum":["dark","light_print"],"default":"light_print"}, "return_inline_base64":{"type":"boolean","default":true} } }`.
    - **Output:** MCP multi-content response with metadata JSON + inline `image/png` (or `image/svg+xml` text) + `artifact_uri`.

---

### 3.8 MDAO & Design Exploration Tools (4 Tools)

Backed by `pkg/mdao` (detailed in Section 5):

39. **`optimize_run`** (`compute`) — Executes single- or multi-objective MDAO optimization over parametric `AircraftModel` variables subject to hard/soft engineering constraints.
    - **Input Schema:**
      ```json
      {
        "type": "object",
        "required": ["algorithm", "variables", "objectives"],
        "properties": {
          "algorithm": { "type": "string", "enum": ["nelder_mead", "powell", "de", "jade", "nsga2", "ego_kriging", "ego_rbf"] },
          "variables": {
            "type": "array",
            "minItems": 1,
            "items": {
              "type": "object",
              "required": ["path", "min", "max"],
              "properties": {
                "path": { "type": "string", "description": "e.g. 'wings[main].sections[1].chord_m'" },
                "type": { "type": "string", "enum": ["continuous", "integer"], "default": "continuous" },
                "min": { "type": "number" },
                "max": { "type": "number" }
              }
            }
          },
          "objectives": {
            "type": "array",
            "minItems": 1,
            "items": {
              "type": "object",
              "required": ["metric", "direction"],
              "properties": {
                "metric": { "type": "string", "description": "e.g. 'aero.ld_cruise', 'mission.fuel_burned_kg', 'em.ps_max_m_s', 'mass.mtow_kg'" },
                "direction": { "type": "string", "enum": ["minimize", "maximize"] },
                "weight": { "type": "number", "default": 1.0 }
              }
            }
          },
          "constraints": {
            "type": "array",
            "items": {
              "type": "object",
              "required": ["metric", "op", "limit"],
              "properties": {
                "metric": { "type": "string", "description": "e.g. 'flight.static_margin_mac', 'structures.wingbox.min_mos', 'hq.overall_level', 'mission.takeoff_balanced_field_m'" },
                "op": { "type": "string", "enum": ["<=", ">=", "=="] },
                "limit": { "type": "number" },
                "hard": { "type": "boolean", "default": true }
              }
            }
          },
          "fidelity": { "type": "string", "enum": ["l0", "l2_vlm", "hybrid_highspeed"], "default": "l2_vlm" },
          "max_evaluations": { "type": "integer", "minimum": 10, "maximum": 50000, "default": 200 },
          "apply_best_as_proposal": { "type": "boolean", "default": false },
          "execution": { "$ref": "#/$defs/ExecutionOpts" }
        }
      }
      ```
    - **Output:** `{ "provenance", "converged", "evaluations", "feasible_count", "best_design": {"variables": {...}, "objectives": {...}, "constraints": {...}, "revision_id"}, "pareto_size": 14, "artifact_uri": "aperture://runs/{run_id}/mdao" }`.

40. **`doe_sample`** (`compute`) — Generates and evaluates a Latin Hypercube (Maximin LHS) or Sobol' low-discrepancy design-of-experiments table over `variables` and `metrics`.
    - **Input Schema:** `{ "required": ["method", "sample_count", "variables", "metrics"], "properties": { "method":{"type":"string","enum":["lhs_maximin","sobol"]}, "sample_count":{"type":"integer","minimum":4,"maximum":10000}, "variables":{"type":"array","items":{"$ref":"#/$defs/DesignVar"}}, "metrics":{"type":"array","items":{"type":"string"}}, "fit_surrogate":{"type":"string","enum":["none","rbf","kriging"],"default":"none"}, "execution":{"$ref":"#/$defs/ExecutionOpts"} } }`.
    - **Output:** `{ "provenance", "sample_count", "feasible_count", "surrogate_cv_r2": {...}, "artifact_uri": "aperture://runs/{run_id}/doe" }`.

41. **`sensitivity_analyze`** (`compute`) — Computes local finite-difference/complex-step gradients $\partial f_i / \partial x_j$ around a baseline revision OR global variance-based Sobol' first-order ($S_i$) and total-effect ($S_{Ti}$) sensitivity indices.
    - **Input Schema:** `{ "required": ["method", "variables", "metrics"], "properties": { "method":{"type":"string","enum":["local_fd","sobol_global"]}, "variables":{"type":"array","items":{"$ref":"#/$defs/DesignVar"}}, "metrics":{"type":"array","items":{"type":"string"}}, "step_rel":{"type":"number","default":1e-3}, "sobol_base_n":{"type":"integer","default":128}, "execution":{"$ref":"#/$defs/ExecutionOpts"} } }`.
    - **Output:** `{ "provenance", "method", "rankings": [{"metric", "sensitivities": [{"variable", "gradient", "normalized_elasticity", "sobol_s1", "sobol_st"}]}], "artifact_uri": "aperture://runs/{run_id}/sensitivity" }`.

42. **`pareto_frontier_query`** (`read`) — Filters, sorts, knee-point-ranks (TOPSIS / utopia distance), and extracts non-dominated designs from a completed NSGA-II or multi-objective EGO `run_id`.
    - **Input Schema:** `{ "required": ["mdao_run_id"], "properties": { "mdao_run_id":{"type":"string"}, "filters":{"type":"array","items":{"type":"object","required":["metric","op","limit"],"properties":{"metric":{"type":"string"},"op":{"type":"string","enum":["<=",">="]},"limit":{"type":"number"}}}}, "weights":{"type":"object","additionalProperties":{"type":"number"}}, "limit":{"type":"integer","default":20} } }`.
    - **Output:** `{ "mdao_run_id", "total_pareto_points", "knee_design_id", "designs": [{"design_id", "rank": 1, "crowding_distance", "utopia_distance", "variables": {...}, "objectives": {...}, "constraints": {...}}] }`.

---

### 3.9 Async Job Management Utilities (2 Tools)

43. **`job_status`** (`read`) — Queries progress, intermediate metrics, and final result (or error) of an async `job_id`.
    - **Input Schema:** `{ "required": ["job_id"], "properties": { "job_id":{"type":"string"}, "include_result":{"type":"boolean","default":true} } }`.
    - **Output:** `{ "job_id", "run_id", "tool_name", "status": "queued|running|completed|failed|cancelled", "progress": 0.65, "message", "elapsed_s", "eta_s", "result" }`.

44. **`job_cancel`** (`mutate`) — Cooperatively cancels an in-flight async job (propagating Go `context.CancelFunc` and saving any MDAO checkpoint).
    - **Input Schema:** `{ "required": ["job_id"], "properties": { "job_id":{"type":"string"} } }`.
    - **Output:** `{ "job_id", "cancelled": true, "checkpoint_run_id" }`.

---

### 3.10 Production Blueprint, TDP & Maximum-Depth Data Export Tools (8 Tools)

Aligned with `09-production-blueprints-tdp.md` (`pkg/blueprint`, #23, #24, #25), bringing the complete MCP catalog to **52 tools**:

45. **`blueprint_validate_dfm`** (`compute`) — Runs the automated Design-for-Manufacturability (DFM) release gate validator prior to shop-floor blueprint release: checks minimum sheet-metal bend radii, fastener minimum edge distance ($2D$) & pitch ($4D$), CNC tool-access & undercut clearance, composite ply drop-off ramp ratio ($\le 1:20$), minimum machinable trailing-edge thickness, internal part clash/interference, and verified structural Margin of Safety ($\text{MoS} \ge 0$).
    - **Input Schema:** `{ "properties": { "revision_id":{"type":"string"}, "strict_release_gate":{"type":"boolean","default":true}, "min_te_thickness_m":{"type":"number","x-unit":"m","default":0.0008}, "max_ply_dropoff_slope":{"type":"number","default":0.05} } }`.
    - **Output:** `{ "provenance", "release_ready": true, "blocking_violations": [{"code", "part_id", "station_cad_m", "measured", "limit", "remediation"}], "warnings": [...], "artifact_uri": "aperture://tdp/{rev_id}/dfm-report" }`.

46. **`blueprint_export_tdp`** (`external`) — Builds and cryptographically signs a complete **MIL-DTL-31000B Technical Data Package (TDP)** bundle (`<aircraft>_rev-<hash>_TDP.zip`) containing Sheet Sets 1–7 (PDF/A-1b + DXF R2018 + SVG), exact NURBS STEP AP242 + PMI, 1:1 nested CNC flat-pattern DXFs, composite ply-book & autoclave cure specs, indented BOM & fastener schedule, DFM audit report, CMM inspection point cloud (`QIF`/CSV), and full Aero/6-DOF/Structures certification dossier.
    - **Input Schema:** `{ "required": ["output_path"], "properties": { "output_path":{"type":"string"}, "sheet_format":{"type":"string","enum":["iso_a0","iso_a1","iso_a2","iso_a3","ansi_c","ansi_d","ansi_e"],"default":"iso_a1"}, "projection":{"type":"string","enum":["third_angle","first_angle"],"default":"third_angle"}, "units_drawing":{"type":"string","enum":["mm","in"],"default":"mm"}, "include_run_ids":{"type":"array","items":{"type":"string"}}, "require_dfm_pass":{"type":"boolean","default":true}, "execution":{"$ref":"#/$defs/ExecutionOpts"} } }`.
    - **Output:** `{ "provenance", "output_path", "sha256", "bytes_written", "sheet_count", "cnc_part_count", "bom_line_items", "dfm_passed": true, "manifest_uri": "aperture://tdp/{rev_id}/manifest" }`.

47. **`blueprint_export_sheet`** (`external`) — Exports one or more specific production drawing sheets (Sheet Sets 1–7: General Arrangement, Master Lofting OML/IML, Primary Structure, 1:1 Fabrication, Composite Ply-Book, Kinematics/ICDs, Systems Routing) with ASME Y14.5-2018 GD&T, datum reference frames, hidden-line removal, and provenance title block.
    - **Input Schema:** `{ "required": ["sheet_set", "format", "output_path"], "properties": { "sheet_set":{"type":"string","enum":["ga","lofting_oml","primary_structure","fabrication_1to1","composite_plybook","kinematics_icd","systems_routing"]}, "part_ids":{"type":"array","items":{"type":"string"}}, "format":{"type":"string","enum":["pdf_a1b","dxf_r2018","svg","png_preview"]}, "sheet_format":{"type":"string","enum":["iso_a0","iso_a1","iso_a2","iso_a3","ansi_c","ansi_d","ansi_e"],"default":"iso_a1"}, "output_path":{"type":"string"}, "return_preview_base64":{"type":"boolean","default":false} } }`.
    - **Output:** `{ "provenance", "output_path", "format", "sheet_count", "sha256" }` (+ optional inline PNG preview).

48. **`blueprint_export_cnc_dxf`** (`external`) — Exports 1:1 unfolded CNC flat-pattern DXF R2018 files (with bend allowance / K-factor lines, bend relief notches, lightening hole flanges, 3-2-1 tooling datum holes, grain direction, and nested sheet-cutting layout with kerf clearance) for ribs, spars, bulkheads, brackets, and skin panels.
    - **Input Schema:** `{ "required": ["output_dir"], "properties": { "output_dir":{"type":"string"}, "part_ids":{"type":"array","items":{"type":"string"}}, "kerf_mm":{"type":"number","x-unit":"mm","default":0.25}, "sheet_stock_mm":{"type":"array","minItems":2,"maxItems":2,"items":{"type":"number"},"default":[2440,1220]}, "nest_sheets":{"type":"boolean","default":true} } }`.
    - **Output:** `{ "provenance", "output_dir", "parts_exported", "sheets_nested", "material_utilization_ratio", "files": [...] }`.

49. **`blueprint_export_step_pmi`** (`external`) — Exports exact trimmed NURBS B-Rep CAD assembly in STEP AP242 Ed.3 (ISO 10303-242) with embedded semantic PMI (datums, GD&T tolerances, material specs, assembly tree — zero faceted triangles for OML/IML).
    - **Input Schema:** `{ "required": ["output_path"], "properties": { "output_path":{"type":"string"}, "include_internal_structure":{"type":"boolean","default":true}, "include_pmi":{"type":"boolean","default":true}, "include_wind_tunnel_sting_cavity":{"type":"boolean","default":false} } }`.
    - **Output:** `{ "provenance", "output_path", "sha256", "entity_count", "nurbs_surface_count", "pmi_annotation_count", "schema_valid": true }`.

50. **`blueprint_export_bom`** (`external`) — Exports the indented multi-level production Bill of Materials and Fastener/Hardware Schedule (AMS/MIL/ASTM material specs, stock sizes, finished mass, buy-to-fly ratio, AN/MS/NAS/Hi-Lok grip lengths, torque specs, and process routing).
    - **Input Schema:** `{ "required": ["format", "output_path"], "properties": { "format":{"type":"string","enum":["csv","json","pdf"]}, "include_fastener_schedule":{"type":"boolean","default":true}, "output_path":{"type":"string"} } }`.
    - **Output:** `{ "provenance", "output_path", "line_items", "fastener_count", "total_finished_mass_kg", "avg_buy_to_fly_ratio", "sha256" }`.

51. **`blueprint_export_cmm`** (`external`) — Exports the Coordinate Measuring Machine (CMM) & Laser-Tracker QA Inspection Package (`QIF 3.0`, `DMIS`, or `CSV`) containing nominal `(X,Y,Z, Nx,Ny,Nz)` inspection point clouds on OML, hinge axes, and datum bores with upper/lower profile tolerance bands.
    - **Input Schema:** `{ "required": ["format", "output_path"], "properties": { "format":{"type":"string","enum":["qif","dmis","csv"]}, "point_spacing_m":{"type":"number","x-unit":"m","default":0.05}, "include_datum_bores":{"type":"boolean","default":true}, "output_path":{"type":"string"} } }`.
    - **Output:** `{ "provenance", "output_path", "inspection_points", "datum_features", "sha256" }`.

52. **`data_export_dataset`** (`external`) — Maximum-depth raw engineering dataset exporter for downstream MATLAB, Python/SciPy, ParaView, JSBSim, or DATCOM workflows: exports full 3D surface $C_p/C_f/M/\omega$ fields, spanwise $V(y)/M(y)/T(y)/\delta(y)$ tables, full $(A,B,C,D)$ state-space matrices & stability/control/hinge derivative tensors, station-by-station propulsion thermodynamics, per-rib/spar/fastener MoS & $V$-$g$-$\omega$ flutter tables, and 6-DOF time histories.
    - **Input Schema:** `{ "required": ["run_id", "format", "output_path"], "properties": { "run_id":{"type":"string"}, "dataset":{"type":"string","enum":["surface_field","spanload","aerodb_tensor","state_space_abcd","propulsion_stations","wingbox_mos","flutter_vgw","trajectory","pareto_archive","all_run_data"],"default":"all_run_data"}, "format":{"type":"string","enum":["parquet","csv","json","matlab_mat","vtk_vtu","aerodb_bin","jsbsim_xml","datcom"]}, "output_path":{"type":"string"} } }`.
    - **Output:** `{ "provenance", "run_id", "dataset", "format", "output_path", "row_count", "bytes_written", "sha256" }`.

---

## 4. MCP Resources & Built-In Industrial Prompt Templates

### 4.1 Structured `aperture://` Resource URI Scheme

Resources provide read-only, cacheable, subscribable views of the project, solver artifacts, manufacturing TDP data, aerospace standards, and built-in validated reference libraries. Clients can subscribe via `resources/subscribe` and receive `notifications/resources/updated` whenever a mutation commits a new `RevisionID` or an async run completes.

| URI / URI Template | MIME Type | Backing Source | Description |
| :--- | :--- | :--- | :--- |
| `aperture://project/model` | `application/json` | `pkg/model` | Full canonical JSON of active `AircraftModel` at HEAD `RevisionID` |
| `aperture://project/mass` | `application/json` | `pkg/mass` | Current mass breakdown, 3D CG, inertia tensor, and fuel-burn CG envelope |
| `aperture://project/revisions` | `application/json` | `pkg/model` | Revision DAG, named snapshots, author (`human` vs `ai`), and timestamps |
| `aperture://project/revisions/{rev_id}` | `application/json` | `pkg/model` | Immutable `AircraftModel` snapshot at a specific `RevisionID` |
| `aperture://runs/{run_id}/summary` | `application/json` | `pkg/mcp/cache` | Run provenance, diagnostics, scalar KPIs, and links to child artifacts |
| `aperture://runs/{run_id}/polars` | `application/json` | `pkg/aero` | Full 2D/3D aerodynamic polar tables ($C_L, C_D, C_m, L/D$, derivatives) |
| `aperture://runs/{run_id}/aerodb` | `application/json` | `pkg/aero/db` | `aperture.aerodb.v1` manifest, grid bounds, and derivative slice summary |
| `aperture://runs/{run_id}/surface` | `application/json` | `pkg/aero` | Per-panel surface $C_p, C_f, M_{\text{loc}}, \Gamma$ field summary & binary URI |
| `aperture://runs/{run_id}/eigenmodes` | `application/json` | `pkg/flight` | Full $(A,B,C,D)$ matrices, eigenvalues, mode classification, CAP, and HQ audit |
| `aperture://runs/{run_id}/trajectory` | `application/json` | `pkg/sim` | Downsampled telemetry JSON + full columnar binary reference |
| `aperture://runs/{run_id}/mdao` | `application/json` | `pkg/mdao` | Convergence history, Pareto frontier, constraint margins, surrogate CV $R^2$ |
| `aperture://tdp/{rev_id}/manifest` | `application/json` | `pkg/blueprint` | MIL-DTL-31000B TDP sheet index, BOM summary, fastener count, SHA-256 manifest |
| `aperture://tdp/{rev_id}/dfm-report` | `application/json` | `pkg/blueprint` | Full DFM gate pass/fail breakdown and manufacturability remediation list |
| `aperture://tdp/{rev_id}/bom` | `text/csv` | `pkg/blueprint` | Indented multi-level production Bill of Materials (AMS/MIL specs, mass, routing) |
| `aperture://tdp/{rev_id}/sheets/{id}` | `application/json` | `pkg/blueprint` | Production drawing sheet metadata, GD&T annotations, and vector preview URI |
| `aperture://standards/mil-std-1797a` | `application/json` | `pkg/flight/hq` | Machine-readable MIL-STD-1797A Level 1/2/3 flying qualities tables (Class I–IV, Cat A/B/C) |
| `aperture://standards/far-25` | `application/json` | `pkg/structures` | FAR Part 25 V-n gust/maneuver rules, OEI climb gradients, $V_{MC}$ & flutter margins |
| `aperture://library/airfoils` | `application/json` | `pkg/refdata` | Catalog of built-in validated airfoils (NACA 4/5/6, NASA SC(2), supercritical, biconvex) |
| `aperture://library/airfoils/{name}` | `application/json` | `pkg/refdata` | Exact normalized coordinates, CST fit, and published benchmark polar metadata |
| `aperture://library/reference-aircraft` | `application/json` | `pkg/refdata` | Index of built-in V&V reference aircraft (`c172`, `b747_100`, `nasa_crm`, `f16_tp1538`, `hale_uav`) |
| `aperture://library/reference-aircraft/{id}` | `application/json` | `pkg/refdata` | Full reference aircraft specification, published stability derivatives & flight-test checkpoints |

### 4.2 Built-In Industrial MCP Prompt Templates (`pkg/mcp/prompts.go`)

Exposed via `prompts/list` and `prompts/get`, each prompt injects domain-accurate aerospace engineering procedures, exact tool call sequences, and quantitative acceptance gates directly into the AI model's context:

1. **`design-supersonic-fighter`**
   - *Arguments:* `max_mach` (default `2.0`), `combat_radius_km` (default `900`), `sustained_g_target` (default `7.5`), `payload_kg` (default `2500`).
   - *Workflow:* Generates slender delta/LERX + thin biconvex/6-series airfoil -> configures low-BPR afterburning turbofan (`engine_configure_cycle`, `engine_generate_deck`) -> checks transonic/supersonic area rule (`aero_supersonic_wave_drag`) -> builds hybrid high-speed `AeroDB` with Polhamus vortex lift -> configures relaxed-static-stability FBW (`fcs_configure_laws` NDI/CAS with $\alpha$/$N_z$ limiters) -> audits MIL-STD-1797A Class IV Cat A Level 1 & MIL-DTL-9490D stability margins -> generates $P_s$ doghouse (`combat_em_diagram`), `render_viewport(overlay="mach_cone")`, and `plot_export(plot_type="em_doghouse")`.
2. **`design-transonic-airliner`**
   - *Arguments:* `cruise_mach` (default `0.82`), `range_km` (default `6500`), `passengers` (default `180`), `balanced_field_m` (default `2200`).
   - *Workflow:* Selects NASA SC(2) supercritical airfoil + swept high-AR wing -> sizes high-BPR turbofan -> verifies Korn $M_{dd} > M_{\text{cruise}} + 0.02$ -> optimizes wing twist/taper/sweep via `optimize_run(algorithm="ego_kriging")` minimizing mission fuel burn subject to FAR 25 takeoff field, OEI climb gradient, wingbox $\text{MoS} \ge 0$, and flutter $V_f \ge 1.15 V_D$ -> renders 3-view + $C_p$ heatmap + payload-range plot.
3. **`diagnose-dutch-roll`**
   - *Arguments:* `mach`, `altitude_m`, `target_zeta` (default `0.19` for Cat A Level 1).
   - *Workflow:* Trims aircraft (`flight_trim`) -> linearizes `(A,B,C,D)` (`flight_linearize_eigenmodes`) -> inspects $C_{n_\beta}, C_{l_\beta}, C_{n_r}, I_{xz}$ -> runs `sensitivity_analyze` over vertical tail area/arm, wing dihedral, and yaw-damper washout gain $K_r$ -> proposes aerodynamic or SAS yaw-damper fix -> verifies MIL-STD-1797A Level 1 & Bode margins.
4. **`reduce-transonic-wave-drag`**
   - *Arguments:* `design_mach` (default `1.05`), `target_cd_wave_reduction_pct` (default `20`).
   - *Workflow:* Runs `geometry_validate(compute_area_dist=true)` and `aero_supersonic_wave_drag` -> plots $A(x)$ vs Sears-Haack ideal curve (`plot_export(plot_type="area_distribution")`) -> identifies peak $|dA/dx|$ stations -> runs `optimize_run(algorithm="de")` on fuselage coke-bottle waist station widths & wing-root fillet/LERX stations minimizing `aero.cd_wave` while preserving cabin/fuel internal volume -> renders before/after `slice_x` & area-distribution overlay.
5. **`certify-vn-envelope`**
   - *Arguments:* `standard` (`far23` | `far25` | `mil_a_8861`), `altitude_m_list`.
   - *Workflow:* Generates `structures_vn_envelope` -> extracts all corner load cases ($V_A, V_C, V_D$ positive/negative maneuver + discrete gust) -> runs `structures_wingbox_check` at each critical corner and `structures_flutter_screen` -> runs `blueprint_validate_dfm` -> exports signed certification report (`project_export(format="report_pdf")`) and V-n + $V(y)/M(y)/T(y)$ plots.

---

## 5. Multi-Disciplinary Design Analysis & Optimization (MDAO) Engine (`pkg/mdao`)

`pkg/mdao` is a pure-Go, zero-CGO, deterministic multi-disciplinary aerospace optimization and design-space exploration framework designed to couple `pkg/geom`, `pkg/mass`, `pkg/aero`, `pkg/prop`, `pkg/structures`, `pkg/flight`, `pkg/fcs`, and `pkg/mission` under strict engineering constraints.

### 5.1 Design Vector Parameterization (`DesignSpace` & Typed Lenses)

Every optimization variable maps deterministically to a numeric field inside `pkg/model.AircraftModel` via a compiled, bounds-checked **ParameterPath lens** (never reflection on hot paths):

```go
package mdao

type VarType uint8

const (
    VarContinuous VarType = iota
    VarInteger
)

type Variable struct {
    Name    string   // Unique human/schema identifier, e.g. "main_wing_sweep_le"
    Path    string   // Canonical lens path, e.g. "wings[main].sections[1].sweep_le_deg"
    Type    VarType
    Min     float64  // SI or path-declared unit lower bound
    Max     float64  // Upper bound
    Unit    string
    Nominal float64  // Baseline value at base RevisionID
}

type DesignSpace struct {
    BaseRevision model.RevisionID
    Variables    []Variable
    // Pre-compiled immutable model mutator applying normalized u in [0,1]^D -> *model.AircraftModel
}
```

- **Normalization:** All internal optimizers operate in the dimensionless unit hypercube $u \in [0, 1]^D$ via affine scaling $x_i = x_{i,\min} + u_i (x_{i,\max} - x_{i,\min})$, eliminating ill-conditioning between variables spanning orders of magnitude (e.g., airfoil thickness ratio $0.06$ vs. fuselage length $18.0\text{ m}$ vs. FCS gain $K_q$).
- **Supported Parameter Targets:**
  - Wing/tail planform: span, root/tip chords, taper ratio, LE/quarter-chord sweep, dihedral, twist, incidence, mounting station $(X, Z)$.
  - Airfoil shape: CST Kulfan upper/lower Bernstein weights $A_0 \dots A_k$, thickness scale, camber scale.
  - Fuselage/nacelle: station widths/heights/superellipse exponents (for supersonic area-rule coke-bottling).
  - Propulsion: BPR, OPR, mass flow, nozzle area ratio.
  - Structures & FCS: spar cap thickness/web gauge, SAS/CAS PID/LQR gains.

### 5.2 Coupled Multi-Disciplinary Evaluator Pipeline (MDF DAG)

Aperture uses a **Multi-Disciplinary Feasible (MDF)** evaluation DAG with early short-circuiting so infeasible designs fail in milliseconds before burning expensive aerodynamics or 6-DOF compute:

```mermaid
flowchart TD
    U["Design Vector u in [0,1]^D"] --> M["1. Geometry Mutation & Validation<br/>(pkg/geom: watertightness, clash, MAC, volume)"]
    M -->|"Invalid / Clash"| FAIL["Short-Circuit Infeasible<br/>(penalty + constraint violation)"]
    M -->|"Valid"| W["2. Mass, Fuel Volume & CG/Inertia<br/>(pkg/mass: MTOW, CG travel, Ixx/Iyy/Izz)"]
    W --> A["3. Aerodynamics Evaluation<br/>(pkg/aero: L0/L2 VLM + Wave Drag / AeroDB)"]
    A --> P["4. Propulsion Deck Query<br/>(pkg/prop: Thrust, TSFC over M, h)"]
    P --> S["5. Structural V-n, Wingbox & Flutter<br/>(pkg/structures: MoS, V_flutter >= 1.15 V_D)"]
    S --> F["6. 6-DOF Trim, Eigenmodes & HQ Audit<br/>(pkg/flight + pkg/fcs: Static Margin, MIL-STD-1797A)"]
    F --> MI["7. Mission Profile & Combat E-M<br/>(pkg/mission: Fuel Burn, Range, BFL, Ps)"]
    MI --> OUT["EvalResult{Objectives, Constraints, Feasible, Provenance}"]
```

- **Lazy Stage Activation:** The evaluator inspects the requested `objectives` and `constraints` metrics (e.g., `aero.ld_cruise`, `structures.wingbox.min_mos`, `flight.static_margin_mac`) and executes **only the minimal transitive closure** of DAG stages needed. A pure aerodynamic + static-margin wing optimization skips Stages 4, 5, and 7 completely.
- **Deterministic Memoization:** Every candidate design vector $x$ is quantized to `1e-12` relative tolerance and looked up in the content-addressed cache before evaluation, giving instant hits on restarts and surrogate infill verification.
- **Parallel Batch Evaluation:** Population-based algorithms (DE, NSGA-II, LHS/Sobol DOE, batch Kriging Believer EGO) dispatch candidate batches across a bounded worker pool (`runtime.GOMAXPROCS` capped by `BudgetConfig.MaxWorkers`) with deterministic result ordering independent of goroutine scheduling.

### 5.3 Hard & Soft Engineering Constraints

Every constraint $g_j(x) \le 0$ is normalized by its characteristic scale $s_j > 0$:
$$\bar{g}_j(x) = \frac{g_j(x)}{s_j}$$
Total constraint violation is $V(x) = \sum_{j \in \mathcal{H}} \max(0, \bar{g}_j(x))$, where $\mathcal{H}$ is the set of hard constraints. Built-in aerospace constraint metrics include:

| Metric Key | Typical Limit | Physical Meaning |
| :--- | :--- | :--- |
| `geom.valid` | `== 1` | Watertightness ($\chi=2$) & zero interference |
| `geom.fuel_volume_margin` | `>= 0.0` | Available wing/fuselage tank volume $\ge$ mission fuel required |
| `flight.static_margin_mac` | `[0.05, 0.25]` (stable) or `[-0.08, 0.05]` (RSS FBW) | Static longitudinal stability margin $(x_{np} - x_{cg}) / \bar{c}$ |
| `hq.overall_level` | `<= 1` | MIL-STD-1797A / FAR 25 Level 1 flying qualities |
| `fcs.min_gain_margin_db` | `>= 6.0` | MIL-DTL-9490D closed-loop gain margin |
| `fcs.min_phase_margin_deg` | `>= 45.0` | MIL-DTL-9490D closed-loop phase margin |
| `structures.wingbox.min_mos` | `>= 0.0` | Minimum Margin of Safety across all span stations at ultimate load |
| `structures.flutter.margin_ratio` | `>= 1.15` | $V_f / V_D \ge 1.15$ (FAR 25.629 / MIL-A-8870) |
| `mission.takeoff_balanced_field_m` | `<= BFL_max` | Balanced field length including OEI accelerate-stop |
| `mission.fuel_remaining_kg` | `>= reserve_kg` | Positive mission closure with reserves |
| `em.ps_max_m_s` | `>= Ps_target` | Fighter Specific Excess Power requirement |
| `dfm.blocking_violations` | `== 0` | Shop-floor manufacturability gate (`pkg/blueprint/dfm`) |

- **Feasibility Handling (Deb's Rules):** For population optimizers (DE, NSGA-II), candidate $A$ dominates/beats candidate $B$ if: (1) $A$ is feasible and $B$ is infeasible; (2) both are infeasible and $V(A) < V(B)$; or (3) both are feasible and $A$ has better objective / Pareto dominance. Soft constraints add a smooth quadratic exterior penalty $\rho \sum_{k \in \mathcal{S}} \max(0, \bar{g}_k(x))^2$.

### 5.4 Pure-Go Optimization & DOE Algorithm Suite

All algorithms accept a deterministic `Seed uint64` (using `math/rand/v2` PCG64), stream iteration progress via `WithProgress`, and support checkpoint serialization/resume.

1. **Adaptive Nelder-Mead Simplex (`nelder_mead.go`)**
   - Derivative-free local search with **Gao & Han (2012) dimension-adaptive coefficients** ($\alpha = 1$, $\gamma = 1 + 2/D$, $\rho = 0.75 - 1/(2D)$, $\sigma = 1 - 1/D$) to prevent simplex collapse in $D > 10$.
   - Handles constraints via augmented Lagrangian / barrier penalty; ideal for rapid local polishing after EGO or DE.
2. **Powell's Conjugate Direction Method (`powell.go`)**
   - Derivative-free local refinement using modified Powell direction updates (discarding the direction of largest decrease only when the extrapolated point satisfies Powell's non-collinearity test) paired with golden-section + parabolic **Brent 1D line search** on `[0, 1]` box boundaries.
3. **Differential Evolution — `DE/rand/1/bin` & `JADE` (`de.go`)**
   - Global single-objective optimizer with Deb's feasibility tournament.
   - `JADE` mode implements adaptive mutation factor $F_i \sim \text{Cauchy}(\mu_F, 0.1)$ and crossover $CR_i \sim \mathcal{N}(\mu_{CR}, 0.1)$ with an external archive of inferior solutions and `current-to-pbest/1` mutation for rapid convergence on non-convex transonic/supersonic landscapes.
4. **NSGA-II Multi-Objective Evolutionary Optimizer (`nsga2.go`)**
   - Fast non-dominated sorting ($O(M N^2)$), crowding-distance preservation, Simulated Binary Crossover (SBX, $\eta_c = 15$), Polynomial Mutation ($\eta_m = 20$), and constrained-dominance binary tournament selection.
   - Maintains a persistent **Pareto Archive** supporting post-hoc `pareto_frontier_query` filtering and TOPSIS utopia-distance knee-point extraction.
5. **Design of Experiments & Sensitivity (`doe.go`, `sensitivity.go`)**
   - **Maximin Latin Hypercube Sampling (LHS):** Generates space-filling stratified samples optimized via simulated annealing to maximize minimum pairwise Euclidean distance.
   - **Sobol' Low-Discrepancy Sequences:** Pure-Go Gray-code Sobol' generator using embedded **Joe & Kuo (2010)** primitive polynomials & direction numbers up to $D = 200$ dimensions.
   - **Local & Global Sensitivity:**
     - Local central-difference gradients $\partial f_i / \partial x_j$ and normalized elasticities $(x_j / f_i) \partial f_i / \partial x_j$.
     - Global variance-based **Sobol' indices** using Saltelli's $N(D+2)$ sampling matrix and Jansen's low-variance estimators for first-order ($S_i$) and total-effect ($S_{Ti}$) sensitivity indices.
6. **Surrogate-Assisted Bayesian Optimization — EGO (`surrogate_rbf.go`, `surrogate_kriging.go`, `ego.go`)**
   - Essential when each aerospace evaluation costs seconds to minutes (e.g., Level-2/3 aero sweeps + wingbox + mission).
   - **RBF Surrogate:** Polyharmonic spline (Cubic $r^3$, Thin-Plate $r^2 \ln r$, Multiquadric $\sqrt{r^2 + c^2}$) augmented with linear polynomial tail, solved via dense SVD/QR for numerical stability.
   - **Ordinary / Universal Kriging (Gaussian Process):** Anisotropic Gaussian or **Matérn-5/2** correlation kernel:
     $$k(u, u') = \prod_{d=1}^{D} \left(1 + \sqrt{5}\theta_d |u_d - u'_d| + \frac{5}{3}\theta_d^2 (u_d - u'_d)^2\right) \exp\left(-\sqrt{5}\theta_d |u_d - u'_d|\right)$$
     Hyperparameters $\boldsymbol{\theta} \in \mathbb{R}_+^D$ and nugget $\sigma_n^2$ are fit by maximizing the concentrated log-likelihood via Cholesky decomposition + internal Powell/DE sub-optimizer, with leave-one-out cross-validation $R^2$ reported automatically.
   - **Acquisition Functions:**
     - **Expected Improvement (EI):** $\text{EI}(u) = (f_{\min} - \hat{\mu}(u))\Phi(Z) + \hat{\sigma}(u)\phi(Z)$ where $Z = (f_{\min} - \hat{\mu}(u))/\hat{\sigma}(u)$.
     - **Constrained Expected Improvement (EIC):** Fits independent Kriging surrogates to each hard constraint $g_j(u)$ and maximizes $\text{EIC}(u) = \text{EI}(u) \cdot \prod_{j=1}^{m} \Phi\left(-\hat{\mu}_{g_j}(u) / \hat{\sigma}_{g_j}(u)\right)$.
     - **Batch Parallel Infill (Kriging Believer):** Selects $q$ parallel infill points per iteration by hallucinating $\hat{\mu}(u^{(k)})$ into the Kriging model before maximizing EIC for point $k+1$, saturating multi-core worker pools cleanly.

---

## 6. Headless CLI (`cmd/aperture-cli`) & Automation Pipelines

`cmd/aperture-cli` provides a fast, zero-GUI, scriptable command-line interface sharing the exact same `pkg/mcp` / `pkg/mdao` / `pkg/blueprint` backend as the MCP server — designed for CI/CD, Linux/NixOS compute clusters, Slurm job arrays, and reproducible certification builds.

### 6.1 Subcommand Hierarchy

```text
aperture-cli
├── project      {create | open | inspect | diff | snapshot | rollback | export}
├── geom         {validate | area-dist | mesh-vlm | mesh-panel | export-cad}
├── aero         {airfoil-polar | drag-buildup | vlm | panel | wave-drag | sweep | build-db | cfd}
├── prop         {cycle | deck}
├── struct       {mass | vn | wingbox | flutter}
├── flight       {trim | linearize | hq-audit | fcs-margins | simulate | mission | em-diagram}
├── render       {viewport | plot}
├── mdao         {optimize | doe | sensitivity | pareto}
├── blueprint    {validate-dfm | export-tdp | export-sheet | export-cnc-dxf | export-step | export-bom | export-cmm}
├── data         {export}
├── report       {generate}
├── pipeline     {run | validate | graph}
└── mcp          {serve --transport=stdio|http --mode=headless|attach}
```

- **Global Flags:** `--project <dir>`, `--rev <RevisionID>`, `--format <text|json|yaml>`, `--seed <uint64>`, `--workers <int>`, `--cache-dir <dir>`, `--no-cache`, `--quiet`, `--verbose`.
- **Deterministic Exit Codes (for CI/CD & Shell Automation):**
  - `0`: Success (all engineering gates & constraints passed).
  - `1`: Usage / I/O / configuration error.
  - `2`: Engineering gate / constraint / DFM / flying-qualities validation failure.
  - `3`: Solver non-convergence or non-finite numerical failure.
  - `4`: Safety budget (wall-clock timeout or memory/panel cap) exceeded.
  - `130`: Cancelled via `SIGINT` / `SIGTERM` (checkpoint saved).

### 6.2 Declarative Automation Pipelines (`aperture-cli pipeline run workflow.yaml`)

Engineering teams and CI runners can define reproducible multi-stage DAG pipelines in YAML (checked into git alongside `.aperture` project files):

```yaml
schema: aperture.pipeline.v1
name: transonic-wing-release-gate
project: ./aircraft/asx-180
seed: 20260101
workers: 8

stages:
  - id: validate_geom
    tool: geometry_validate
    params: { check_watertight: true, check_interference: true, compute_area_dist: true, area_dist_mach: 0.82 }
    assert:
      - "valid == true"

  - id: build_aerodb
    depends_on: [validate_geom]
    tool: aero_build_database
    params:
      fidelity: hybrid_highspeed
      envelope:
        mach_grid: [0.25, 0.50, 0.72, 0.78, 0.82, 0.86]
        alpha_deg_grid: [-4, -2, 0, 2, 4, 6, 8, 10, 12]
        beta_deg_grid: [-10, 0, 10]

  - id: cruise_trim_and_hq
    depends_on: [build_aerodb]
    tool: flight_trim
    params: { mode: level, mach: 0.82, altitude_m: 11000 }
    assert:
      - "diagnostics.converged == true"
      - "ld_trimmed >= 17.5"

  - id: wingbox_ultimate
    depends_on: [build_aerodb]
    tool: structures_wingbox_check
    params: { wing_id: main_wing, load_factor_nz: 2.5, mach: 0.82, altitude_m: 11000, safety_factor: 1.5 }
    assert:
      - "min_mos >= 0.05"

  - id: dfm_and_tdp
    depends_on: [cruise_trim_and_hq, wingbox_ultimate]
    tool: blueprint_export_tdp
    params: { output_path: "./dist/asx-180_TDP.zip", require_dfm_pass: true }
```

- **Cluster / Slurm Fan-Out:** `aperture-cli aero sweep --shard-index=$SLURM_ARRAY_TASK_ID --shard-count=$SLURM_ARRAY_TASK_COUNT` partitions large Mach/AoA/Beta sweeps or DOE tables deterministically across HPC nodes and merges shard artifacts into a single content-addressed `aperture.aerodb.v1` or `mdao` archive via `aperture-cli data merge`.

### 6.3 Reproducible Certification & Design Report Generator (`pkg/mdao/report.go`)

`aperture-cli report generate --format=markdown|pdf|json` (and MCP `project_export(format="report_pdf")`) compiles a self-contained, cryptographically traceable engineering dossier containing:
1. **Provenance Header:** `RevisionID`, Git commit SHA, `Aperture` binary version, solver versions, `CacheKey` table, RNG seed, and timestamp.
2. **Geometry & Mass Summary:** Principal dimensions ($S_{\text{ref}}, b, \bar{c}, AR, \lambda$), wetted area, 3-view orthographic render (`pkg/render/swrast`), component mass breakdown, 3D CG travel envelope, and inertia tensor.
3. **Aerodynamics & Propulsion Dossier:** Component drag buildup table, drag polars, $C_p$ heatmap renders, spanwise lift distribution, transonic $M_{dd}$ & area-rule $A(x)$ plot, and propulsion thrust/TSFC carpet plots.
4. **Structures & Aeroelasticity:** FAR 25 / MIL-A-8861 V-n diagram, critical $V(y)/M(y)/T(y)$ shear/bending/torsion plots, wingbox minimum MoS table, and $V$-$g$-$\omega$ flutter margin proof.
5. **Stability, Control & Mission Compliance:** Trim states, full $(A,B,C,D)$ eigenmode tables, s-plane root-locus & Bode plots, MIL-STD-1797A / FAR 25 pass/fail matrix, mission segment fuel/range ledger, and (for fighters) $P_s$ E-M doghouse.
6. **DFM & TDP Sign-Off:** DFM release gate summary and SHA-256 checksum of the linked MIL-DTL-31000B TDP archive.

---

## 7. V&V Compliance Hooks, Deterministic Testing & Acceptance Gates

Aligned with `08-vv-benchmarks-testing.md` (#13, #18, #20), `pkg/mcp` and `pkg/mdao` expose explicit programmatic hooks for `pkg/vv`:

### 7.1 Programmatic V&V Hooks (`pkg/mcp` & `pkg/mdao`)

1. **In-Process Transports (Zero Subprocess Flake):**
   - `mcp.NewStdioTransport(r io.Reader, w io.Writer)` for `io.Pipe()` end-to-end JSON-RPC tests.
   - `mcp.NewHTTPHandler(srv *Server, opts HTTPTransportOptions)` for `httptest.NewServer` Streamable HTTP + SSE + auth + `Origin` + `Last-Event-ID` resumption tests.
2. **Programmatic Schema & Unit Registry (`mcp.ToolSchemaRegistry()`):**
   - Returns `[]ToolDescriptor` (exact name, mutation class, canonical JSON Schema for input & output, `x-unit` SI annotations).
   - `pkg/vv` validates every registered tool against JSON Schema Draft 2020-12, verifies every numeric field carries a valid `x-unit` or dimensionless tag, and snapshots the full registry as a golden compatibility contract.
3. **Determinism & Cancellation Injection Hooks:**
   - Every stochastic tool (`optimize_run`, `doe_sample`, `sensitivity_analyze`, `flight_simulate_maneuver` with turbulence) accepts explicit `seed uint64` and produces byte-identical canonical JSON outputs across runs and OS platforms.
   - `mcp.WithClock(func() time.Time)` and `mcp.WithUUIDGenerator(func() string)` allow golden tests to pin timestamps/RunIDs cleanly.
   - `notifications/cancelled` and `BudgetConfig` timeout injection tests verify cooperative cancellation terminates active VLM/MDAO goroutines with zero goroutine leaks (`goleak` clean).
4. **Built-In Closed-Loop MDAO Smoke-Test Fixture (`pkg/mdao/fixtures`):**
   - **Fixture `Ref1WingOptSmoke`:** Loads `pkg/refdata` Ref-1 (C172 / NACA 2412 wing) and runs a 2-variable optimization (`wings[main].aspect_ratio` $\in [6.0, 11.0]$, `wings[main].taper_ratio` $\in [0.4, 1.0]$) maximizing cruise $L/D$ subject to `flight.static_margin_mac >= 0.08` and `structures.wingbox.min_mos >= 0.15` using `ego_kriging` (25 evaluations, `seed: 1337`).
   - **Acceptance Gate:** Converges deterministically in `< 10 s` on CI, improves $L/D$ by `>= 5%` over baseline while satisfying all constraints, and produces bit-exact identical best design across consecutive runs.

### 7.2 Performance & Reliability Targets

| Metric | Target Gate | Verification Method |
| :--- | :--- | :--- |
| JSON-RPC tool dispatch overhead (cache hit) | `< 2 ms` p99 | Go `testing.B` benchmark on `io.Pipe` & `httptest` |
| Cold `render_viewport` (`swrast` 1280x720) | `< 150 ms` | Headless Linux/NixOS CI benchmark |
| Cold `plot_export` (PNG/SVG 1200x800) | `< 40 ms` | Headless Linux/NixOS CI benchmark |
| Closed-loop `Ref1WingOptSmoke` MDAO E2E | `< 10 s` | `pkg/vv` automated E2E suite |
| Active goroutine leak after `job_cancel` | `0` leaked goroutines | `go.uber.org/goleak` in cancellation suite |
| Live IDE IPC round-trip (`ide.propose_diff`) | `< 10 ms` (excluding human review) | Loopback Unix socket integration test |
