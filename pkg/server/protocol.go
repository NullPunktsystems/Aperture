// Package server delegates Aperture's HTTP/JSON + SSE collaborative backend,
// Git-style VCS, 3-way merge, and zero-knowledge blind vaults to
// Gongjang-core/pkg/server while binding Aperture's AircraftModel adapter and
// physics compute domains.
package server

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coresrv "github.com/NullPunktsystems/Gongjang-core/pkg/server"
)

const ServerVersion = coresrv.ServerVersion

type (
	Role                 = coresrv.Role
	User                 = coresrv.User
	UserSeed             = coresrv.UserSeed
	Session              = coresrv.Session
	LoginRequest         = coresrv.LoginRequest
	LoginResponse        = coresrv.LoginResponse
	HealthResponse       = coresrv.HealthResponse
	ProjectSummary       = coresrv.ProjectSummary
	CommandEnvelope      = coresrv.CommandEnvelope
	CommandResult        = coresrv.CommandResult
	ConflictError        = coresrv.ConflictError
	APIError             = coresrv.APIError
	Presence             = coresrv.Presence
	ComputeDomain        = coresrv.ComputeDomain
	ComputeRequest       = coresrv.ComputeRequest
	ComputeResult        = coresrv.ComputeResult
	EventType            = coresrv.EventType
	SSEEvent             = coresrv.SSEEvent
	RevisionAppliedEvent = coresrv.RevisionAppliedEvent
	PresenceUpdatedEvent = coresrv.PresenceUpdatedEvent
	UserPresenceEvent    = coresrv.UserPresenceEvent
	JobProgressEvent     = coresrv.JobProgressEvent
	JobCompletedEvent    = coresrv.JobCompletedEvent
	MergeConflict        = coresrv.MergeConflict
	MergeResult          = coresrv.MergeResult
	MergeConflictError   = coresrv.MergeConflictError
	DiffEntry            = coresrv.DiffEntry
	VCSCommit            = coresrv.VCSCommit
	VCSBranchInfo        = coresrv.VCSBranchInfo
	VCSTagInfo           = coresrv.VCSTagInfo
	VCSDiffResponse      = coresrv.VCSDiffResponse
	CreateBranchRequest  = coresrv.CreateBranchRequest
	CreateTagRequest     = coresrv.CreateTagRequest
	CreateCommitResponse = coresrv.CreateCommitResponse
	MergeBranchRequest   = coresrv.MergeBranchRequest
	BlindVaultSummary    = coresrv.BlindVaultSummary
	BlindVaultRecord     = coresrv.BlindVaultRecord
)

// ProjectSnapshot wraps coresrv.ProjectSnapshot with a decoded AircraftModel.
type ProjectSnapshot struct {
	coresrv.ProjectSnapshot
	Model *model.AircraftModel `json:"model,omitempty"`
}

// CreateProjectRequest is Aperture's typed payload for POST /api/v1/projects.
type CreateProjectRequest struct {
	ID          string               `json:"id,omitempty"`
	Name        string               `json:"name"`
	Template    string               `json:"template,omitempty"`
	Description string               `json:"description,omitempty"`
	Model       *model.AircraftModel `json:"model,omitempty"`
}

// CreateCommitRequest is Aperture's typed payload for POST /api/v1/projects/{id}/commits.
type CreateCommitRequest struct {
	Branch   string               `json:"branch"`
	ParentID string               `json:"parent_id,omitempty"`
	Message  string               `json:"message"`
	Snapshot *model.AircraftModel `json:"snapshot,omitempty"`
	Command  *CommandEnvelope     `json:"command,omitempty"`
}

const (
	RoleAdmin    = coresrv.RoleAdmin
	RoleLead     = coresrv.RoleLead
	RoleEngineer = coresrv.RoleEngineer
	RoleViewer   = coresrv.RoleViewer

	ComputeAero       ComputeDomain = "aero"
	ComputeProp       ComputeDomain = "prop"
	ComputeStructures ComputeDomain = "structures"
	ComputeFlight     ComputeDomain = "flight"
	ComputeRadar      ComputeDomain = "radar"
	ComputeBlueprint  ComputeDomain = "blueprint"
	ComputeEvo        ComputeDomain = "evo"
	ComputeComp       ComputeDomain = "comp"

	EventRevisionApplied = coresrv.EventRevisionApplied
	EventPresenceUpdated = coresrv.EventPresenceUpdated
	EventUserJoined      = coresrv.EventUserJoined
	EventUserLeft        = coresrv.EventUserLeft
	EventJobProgress     = coresrv.EventJobProgress
	EventJobCompleted    = coresrv.EventJobCompleted
)

var (
	Merge3Way            = coresrv.Merge3Way
	Merge3WayWithOptions = coresrv.Merge3WayWithOptions
	DiffSnapshots        = coresrv.DiffSnapshots
	ApplyResolutions     = coresrv.ApplyResolutions
	ResolveConflicts     = coresrv.ResolveConflicts
)
