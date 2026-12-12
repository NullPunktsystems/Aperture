// Package server implements Aperture's Minecraft-style decoupled client-server
// engine. Both singleplayer desktop sessions (via StartIntegrated on 127.0.0.1:0)
// and company-hosted multi-user enterprise deployments share the exact same
// HTTP/JSON + Server-Sent Events (SSE) wire protocol, optimistic concurrency
// control, RBAC permissions, and server-side physics execution.
package server

import (
	"encoding/json"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// ServerVersion identifies the wire protocol and server implementation version.
const ServerVersion = "1.0.0"

// Role defines RBAC authorization levels for Aperture users.
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleLead     Role = "lead"
	RoleEngineer Role = "engineer"
	RoleViewer   Role = "viewer"
)

// IsValid reports whether r is a recognized RBAC role.
func (r Role) IsValid() bool {
	switch r {
	case RoleAdmin, RoleLead, RoleEngineer, RoleViewer:
		return true
	default:
		return false
	}
}

// CanMutate reports whether a user with role r may create projects or mutate aircraft models.
func (r Role) CanMutate() bool {
	switch r {
	case RoleAdmin, RoleLead, RoleEngineer:
		return true
	default:
		return false
	}
}

// User represents an authenticated Aperture identity.
type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        Role   `json:"role"`
	ColorHex    string `json:"color_hex"`
}

// Session represents an active authenticated bearer token session.
type Session struct {
	Token     string    `json:"token"`
	User      User      `json:"user"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// LoginRequest is the payload for POST /api/v1/auth/login.
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginResponse is returned by POST /api/v1/auth/login.
type LoginResponse struct {
	Token     string    `json:"token"`
	User      User      `json:"user"`
	ExpiresAt time.Time `json:"expires_at"`
}

// HealthResponse is returned by GET /api/v1/health.
type HealthResponse struct {
	Status       string    `json:"status"`
	Mode         string    `json:"mode"` // "integrated" or "enterprise"
	Version      string    `json:"version"`
	StartedAt    time.Time `json:"started_at"`
	UptimeSec    float64   `json:"uptime_sec"`
	ProjectCount int       `json:"project_count"`
}

// ProjectSummary describes a project in GET /api/v1/projects.
type ProjectSummary struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Classification string          `json:"classification,omitempty"`
	Revision      model.RevisionID `json:"revision"`
	ActiveUsers   int              `json:"active_users"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

// CreateProjectRequest is the payload for POST /api/v1/projects.
type CreateProjectRequest struct {
	ID          string               `json:"id,omitempty"`
	Name        string               `json:"name"`
	Template    string               `json:"template,omitempty"` // "c172", "b747", "f16", "hale", "5thgen"
	Description string               `json:"description,omitempty"`
	Model       *model.AircraftModel `json:"model,omitempty"`
}

// ProjectSnapshot is returned by GET /api/v1/projects/{id}.
type ProjectSnapshot struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Revision    model.RevisionID     `json:"revision"`
	Model       *model.AircraftModel `json:"model"`
	Presence    map[string]Presence  `json:"presence"`
	UpdatedAt   time.Time            `json:"updated_at"`
	RevisionSeq int64                `json:"revision_seq"`
}

// CommandEnvelope wraps an atomic mutation submitted to POST /api/v1/projects/{id}/commands.
// BaseRevision enforces optimistic concurrency control: if it does not match the
// room's current RevisionID, the server rejects the command with HTTP 409 Conflict.
type CommandEnvelope struct {
	BaseRevision model.RevisionID `json:"base_revision"`
	Op           string           `json:"op"`
	Payload      json.RawMessage  `json:"payload,omitempty"`
	Author       string           `json:"author,omitempty"`
	Description  string           `json:"description,omitempty"`
}

// CommandResult is returned when a command, undo, or redo succeeds.
type CommandResult struct {
	ProjectID      string               `json:"project_id"`
	Revision       model.RevisionID     `json:"revision"`
	ParentRevision model.RevisionID     `json:"parent_revision,omitempty"`
	Op             string               `json:"op"`
	Author         string               `json:"author"`
	Diff           model.DiffSummary    `json:"diff"`
	Model          *model.AircraftModel `json:"model"`
	RevisionSeq    int64                `json:"revision_seq"`
}

// ConflictError is returned with HTTP 409 Conflict when BaseRevision is stale.
type ConflictError struct {
	Code             string               `json:"code"`
	Message          string               `json:"message"`
	ExpectedRevision model.RevisionID     `json:"expected_revision"`
	CurrentRevision  model.RevisionID     `json:"current_revision"`
	CurrentModel     *model.AircraftModel `json:"current_model,omitempty"`
}

func (e *ConflictError) Error() string {
	return e.Message
}

// APIError is the standard JSON error envelope for non-2xx responses.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"status"`
}

func (e *APIError) Error() string {
	return e.Message
}

// Presence tracks a collaborator's live workspace focus inside a project room.
type Presence struct {
	UserID       string    `json:"user_id"`
	DisplayName  string    `json:"display_name"`
	ColorHex     string    `json:"color_hex"`
	ActiveMode   string    `json:"active_mode"`   // e.g. "cad", "aero", "radar", "blueprint", "evo"
	SelectedComp string    `json:"selected_comp"` // e.g. "main_wing", "fuselage_0"
	UpdatedAt    time.Time `json:"updated_at"`
}

// ComputeDomain identifies one of Aperture's server-side physics compute domains.
type ComputeDomain string

const (
	ComputeAero       ComputeDomain = "aero"
	ComputeProp       ComputeDomain = "prop"
	ComputeStructures ComputeDomain = "structures"
	ComputeFlight     ComputeDomain = "flight"
	ComputeRadar      ComputeDomain = "radar"
	ComputeBlueprint  ComputeDomain = "blueprint"
	ComputeEvo        ComputeDomain = "evo"
	ComputeComp       ComputeDomain = "comp"
)

// IsValid reports whether d is a supported compute domain.
func (d ComputeDomain) IsValid() bool {
	switch d {
	case ComputeAero, ComputeProp, ComputeStructures, ComputeFlight,
		ComputeRadar, ComputeBlueprint, ComputeEvo, ComputeComp:
		return true
	default:
		return false
	}
}

// ComputeRequest is the generic request envelope for POST /api/v1/projects/{id}/compute/{domain}.
type ComputeRequest struct {
	Params map[string]any `json:"params,omitempty"`
}

// ComputeResult is the response envelope for all server-side physics compute endpoints.
type ComputeResult struct {
	JobID      string           `json:"job_id"`
	ProjectID  string           `json:"project_id"`
	RevisionID model.RevisionID `json:"revision_id"`
	Domain     ComputeDomain    `json:"domain"`
	Status     string           `json:"status"` // "completed" or "failed"
	ElapsedMS  int64            `json:"elapsed_ms"`
	Data       map[string]any   `json:"data,omitempty"`
	Error      string           `json:"error,omitempty"`
}

// EventType identifies the kind of real-time SSE event broadcast in a project room.
type EventType string

const (
	EventRevisionApplied EventType = "revision_applied"
	EventPresenceUpdated EventType = "presence_updated"
	EventUserJoined      EventType = "user_joined"
	EventUserLeft        EventType = "user_left"
	EventJobProgress     EventType = "job_progress"
	EventJobCompleted    EventType = "job_completed"
)

// SSEEvent is the canonical envelope delivered over GET /api/v1/projects/{id}/events.
type SSEEvent struct {
	ID        int64           `json:"id"`
	Type      EventType       `json:"type"`
	ProjectID string          `json:"project_id"`
	Timestamp time.Time       `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// RevisionAppliedEvent is the Data payload for EventRevisionApplied.
type RevisionAppliedEvent struct {
	RevisionID     model.RevisionID `json:"revision_id"`
	ParentRevision model.RevisionID `json:"parent_revision,omitempty"`
	Op             string           `json:"op"`
	Author         string           `json:"author"`
	Summary        string           `json:"summary"`
	ChangedPaths   []string         `json:"changed_paths,omitempty"`
	RevisionSeq    int64            `json:"revision_seq"`
}

// PresenceUpdatedEvent is the Data payload for EventPresenceUpdated.
type PresenceUpdatedEvent struct {
	Presence Presence `json:"presence"`
}

// UserPresenceEvent is the Data payload for EventUserJoined and EventUserLeft.
type UserPresenceEvent struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	Role        Role   `json:"role"`
	ColorHex    string `json:"color_hex"`
}

// JobProgressEvent is the Data payload for EventJobProgress.
type JobProgressEvent struct {
	JobID      string           `json:"job_id"`
	Domain     ComputeDomain    `json:"domain"`
	RevisionID model.RevisionID `json:"revision_id"`
	Author     string           `json:"author"`
	Stage      string           `json:"stage"`
	Progress   float64          `json:"progress"` // 0.0 to 1.0
}

// JobCompletedEvent is the Data payload for EventJobCompleted.
type JobCompletedEvent struct {
	JobID      string           `json:"job_id"`
	Domain     ComputeDomain    `json:"domain"`
	RevisionID model.RevisionID `json:"revision_id"`
	Author     string           `json:"author"`
	Status     string           `json:"status"`
	ElapsedMS  int64            `json:"elapsed_ms"`
	Error      string           `json:"error,omitempty"`
}
