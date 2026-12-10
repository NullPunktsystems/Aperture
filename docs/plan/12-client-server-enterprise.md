# 12 — Client-Server Enterprise Architecture & Decoupled Backend

> **Core Design Mandate**: Aperture's user interface (`cmd/aperture`, `cmd/aperture-cli`, MCP adapters) and authoritative engineering backend (`pkg/server`, `cmd/aperture-server`) are strictly decoupled over an HTTP + Server-Sent Events (SSE) protocol. Like Minecraft's integrated-server architecture, **even singleplayer runs a real localhost server** (`127.0.0.1:0`), ensuring 100% parity between solo desktop workflows and company-hosted multi-user enterprise deployments.

---

## 1. Architectural Vision: The Minecraft Model

Traditional CAD and aerospace tools couple UI state directly to in-process mutable geometry trees, making multi-user collaboration, role-based access control (RBAC), audit trails, and remote compute offloading painful afterthoughts.

Aperture eliminates this split from day one:

```
┌─────────────────────────────────────────────────────────────────────────┐
│                         SINGLEPLAYER MODE                               │
│  ┌─────────────────────┐   HTTP/JSON + SSE    ┌──────────────────────┐  │
│  │  Aperture Desktop UI │ ◄──────────────────► │  Integrated Server   │  │
│  │  (*server.Client)   │   127.0.0.1:<port>   │  StartIntegrated()   │  │
│  └─────────────────────┘   auto-token auth    │  + pkg/* kernels     │  │
│                                               └──────────────────────┘  │
└─────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────┐
│                      ENTERPRISE MULTI-USER MODE                         │
│  ┌─────────────────────┐                                                │
│  │ Engineer A (Desktop)│──┐                                             │
│  └─────────────────────┘  │   HTTPS/TLS + SSE  ┌──────────────────────┐ │
│  ┌─────────────────────┐  ├───────────────────►│  aperture-server      │ │
│  │ Engineer B (Desktop)│──┤   Bearer Token +   │  (Company Hosted)    │ │
│  └─────────────────────┘  │   RBAC + Rooms     │  • Auth & Sessions   │ │
│  ┌─────────────────────┐  │                    │  • Project Rooms     │ │
│  │ Reviewer C (Viewer) │──┤                    │  • Optimistic OCC    │ │
│  └─────────────────────┘  │                    │  • SSE Fan-Out Hub   │ │
│  ┌─────────────────────┐  │                    │  • Physics Workers   │ │
│  │ CI / CLI / MCP Bot  │──┘                    │  • .aperture Storage  │ │
│  └─────────────────────┘                       └──────────────────────┘ │
└─────────────────────────────────────────────────────────────────────────┘
```

### Key Properties
1. **Single Protocol, Dual Deployment**: Every UI action—loading a reference aircraft, sweeping a wing, undoing a change, running VLM/RCS/TDP compute, or viewing a teammate's selection—travels through the exact same `*server.Client` API whether connected to an integrated localhost server or a remote corporate `aperture-server`.
2. **Zero External Dependencies**: The server and client use pure Go standard library (`net/http`, `encoding/json`, `sync`, `crypto/rand`, `crypto/sha256`, `crypto/subtle`) plus Aperture's existing `pkg/...` physics kernels, enabling `CGO_ENABLED=0` static binaries for air-gapped defense and enterprise Linux/container environments.
3. **Immutable Snapshots & Lock-Free Physics**: Each project room wraps `model.Store`, whose `Snapshot()` returns an immutable Copy-on-Write `*model.AircraftModel` identified by a deterministic SHA-256 `RevisionID`. Long-running server-side physics jobs (`aero`, `radar`, `blueprint`, `evo`, etc.) read immutable snapshots without blocking concurrent edits or SSE fan-out.

---

## 2. Deployment Modes

### 2.1 Integrated Singleplayer Mode (`server.StartIntegrated(ctx)`)
- Binds `127.0.0.1:0` (OS-assigned ephemeral loopback port) so multiple local Aperture instances never collide.
- Auto-provisions a cryptographic bearer session token for a local `engineer` user (`local`).
- Seeds the 5 built-in validated reference aircraft (`c172`, `b747`, `f16`, `hale`, `5thgen`) in memory in `<50ms`.
- Optionally persists workspaces to disk when a `DataDir` is supplied.
- Tears down cleanly on `Close()`: cancels the server shutdown context to immediately terminate all SSE streams, drains HTTP connections, and exits with zero leaked goroutines.

### 2.2 Enterprise Hosted Mode (`cmd/aperture-server`)
- Standalone static binary (`CGO_ENABLED=0`) configurable via CLI flags:
  - `--listen :8443` — bind address (`host:port`)
  - `--data ./aperture-data` — persistent directory storing `<project-id>.aperture/` workspaces via `pkg/storage`
  - `--dev-users alice:pass:lead,bob:pass:engineer,carol:pass:viewer` — bootstrap user accounts (salted SHA-256 password verification)
  - `--seed-refs` — seed the 5 reference aircraft if not already present in `--data`
  - `--tls-cert` / `--tls-key` — optional native TLS termination (or run behind corporate Envoy/Nginx/Cloudflare Tunnel)

---

## 3. Authentication & Role-Based Access Control (RBAC)

### 3.1 Roles
| Role | Read / Snapshot / SSE | Update Presence | Run Physics Compute | Mutate / Undo / Redo | Create Projects | Admin Ops |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: |
| `admin` | Yes | Yes | Yes | Yes | Yes | Yes |
| `lead` | Yes | Yes | Yes | Yes | Yes | No |
| `engineer` | Yes | Yes | Yes | Yes | Yes | No |
| `viewer` | Yes | Yes | Yes (read-only) | **403 Forbidden** | **403 Forbidden** | No |

### 3.2 Authentication Flow
1. Client sends `POST /api/v1/auth/login` with `{"username": "...", "password": "..."}`.
2. Server verifies salted SHA-256 password digest using `crypto/subtle.ConstantTimeCompare`.
3. Server issues a 256-bit random bearer token (`as_tok_<64-hex>`) bound to a `Session` with expiration.
4. All subsequent API and SSE requests include `Authorization: Bearer <token>` (SSE clients in browsers may also pass `?token=<token>` when custom headers are unavailable).
5. `POST /api/v1/auth/logout` revokes the token immediately.

---

## 4. Wire Protocol (`/api/v1`)

### 4.1 Endpoints
| Method & Path | Auth | Description |
| :--- | :--- | :--- |
| `GET /api/v1/health` | Public | Server liveness, mode (`integrated`\|`enterprise`), uptime, project count |
| `POST /api/v1/auth/login` | Public | Authenticate user and issue session bearer token |
| `GET /api/v1/auth/me` | Any | Return authenticated `User` profile and role |
| `POST /api/v1/auth/logout` | Any | Revoke current bearer session |
| `GET /api/v1/projects` | Any | List all projects with active `RevisionID` and collaborator count |
| `POST /api/v1/projects` | Non-Viewer | Create a new project from a template (`c172`, `b747`, `f16`, `hale`, `5thgen`) or custom `AircraftModel` |
| `GET /api/v1/projects/{id}` | Any | Fetch full `ProjectSnapshot` (metadata, `AircraftModel`, `RevisionID`, active `Presence` map, undo/redo availability) |
| `POST /api/v1/projects/{id}/commands` | Non-Viewer | Apply an atomic command with optimistic concurrency check (`base_revision`) |
| `POST /api/v1/projects/{id}/undo` | Non-Viewer | Step project back to parent revision in `model.Store` DAG |
| `POST /api/v1/projects/{id}/redo` | Non-Viewer | Re-apply undone revision in `model.Store` DAG |
| `GET /api/v1/projects/{id}/presence` | Any | List active collaborators in the project room |
| `POST /api/v1/projects/{id}/presence` | Any | Update caller's active mode, selected component, and cursor state |
| `GET /api/v1/projects/{id}/events` | Any | Real-time SSE stream (`text/event-stream`) for room collaboration & compute updates |
| `POST /api/v1/projects/{id}/compute/{domain}` | Any | Execute real server-side physics kernel (`aero`, `prop`, `structures`, `flight`, `radar`, `blueprint`, `evo`, `comp`) |

### 4.2 Optimistic Concurrency Control (OCC)
Every mutation carries a `CommandEnvelope`:
```json
{
  "base_revision": "rev:a1b2c3...",
  "op": "set_wing_sweep",
  "payload": { "wing_id": "main_wing", "sweep_deg": 32.0 },
  "author": "alice",
  "description": "Increase main wing sweep to 32 deg"
}
```
- The project room acquires its write lock (`sync.RWMutex`), verifies `envelope.BaseRevision == current.Revision`.
- If another engineer has committed a newer revision in the meantime, the server rejects the mutation with **`409 Conflict`** containing `expected_revision`, `current_revision`, and the latest `AircraftModel` snapshot so the client can rebase/retry without silent overwrites.
- On success, `model.Store.Commit` produces a new deterministic SHA-256 `RevisionID`, persists the updated `.aperture` project (if `DataDir` is configured), and broadcasts a `revision_applied` SSE event to every connected worker in the room.

### 4.3 Real-Time SSE Event Stream
`GET /api/v1/projects/{id}/events` streams standard Server-Sent Events (`id:`, `event:`, `data:`):
- `user_joined` — emitted when a collaborator opens an SSE stream to the room.
- `user_left` — emitted when a collaborator disconnects.
- `revision_applied` — emitted on every committed command, undo, or redo; includes `revision_id`, `parent_revision`, `author`, `op`, `summary`, and `changed_paths`.
- `presence_updated` — emitted when a collaborator changes workbench mode or selected component.
- `job_progress` — emitted when a server-side physics compute job starts or advances stages.
- `job_completed` — emitted when a server-side physics compute job finishes or fails.

Each subscriber owns a bounded non-blocking channel so a slow or stalled client can never block the room's broadcast hub or other engineers.

---

## 5. Server-Side Physics Compute Execution

All 8 Aperture physics domains execute directly on the server against the room's immutable `*model.AircraftModel` snapshot:

| Domain | Endpoint | Real Kernel Package(s) |
| :--- | :--- | :--- |
| `aero` | `/compute/aero` | `pkg/aero/l0` (drag buildup) + `pkg/aero/l2` (3D VLM horseshoe solver) |
| `prop` | `/compute/prop` | `pkg/prop` (Brayton cycle solver) + `pkg/atmo` (ISA-1976) |
| `structures` | `/compute/structures` | `pkg/structures` (V-n envelope, wingbox MoS, 2-DOF p-k flutter) |
| `flight` | `/compute/flight` | `pkg/flight` (nonlinear 6-DOF trim solver) + `pkg/mass` |
| `radar` | `/compute/radar` | `pkg/radar/bridge` (PO+SBR RCS sweep, IR signature, stealth audit) + `pkg/radar/aesa` |
| `blueprint` | `/compute/blueprint` | `pkg/blueprint/bridge` (coupled MIL-DTL-31000B TDP + 24-rule DFM gate) |
| `evo` | `/compute/evo` | `pkg/evo` (NSGA-II + neural-ensemble surrogate part evolution) |
| `comp` | `/compute/comp` | `pkg/aerocomp/thermal`, `pkg/aerocomp/sizing`, `pkg/aerocomp/fsi` |

---

## 6. Future Roadmap: CRDTs, Branching & Enterprise Federation

1. **Git-Style Design Branches & Merge Reviews**: Leverage `model.Store`'s existing branching `HistoryNode` DAG to expose named branches (`main`, `wing-sweep-trade`, `stealth-tail-v2`), visual 3D diffs, and lead-engineer approval gates.
2. **Fine-Grained Component Locks & CRDTs**: Allow simultaneous non-overlapping edits (e.g., Propulsion Engineer editing `NacelleSpec` while Aero Lead edits `WingSpec`) to auto-merge without 409 conflicts via path-level operational transform / LWW-Element-Set CRDTs on `GeometryTree`.
3. **Enterprise SSO & Audit Logging**: Plug OIDC / SAML2 / mTLS identity providers into the `AuthProvider` interface and stream immutable signed command/compute audit logs to SIEM systems (ITAR/EAR compliance).
4. **Distributed Compute Workers**: Dispatch heavy CFD (`pkg/aero/cfd`) and GPU evolution (`pkg/evo/colab`) jobs from `aperture-server` to elastic worker pools over gRPC/NATS while streaming `job_progress` back to clients over SSE.
