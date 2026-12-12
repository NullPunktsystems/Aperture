package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"net/http"
	"strings"
	"time"
)

func (s *Server) handleCreateCommit(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot create commits", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var req CreateCommitRequest
	if err := decodeJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	branch := req.Branch
	if branch == "" {
		branch = "main"
	}
	if !isValidBranchName(branch) {
		writeAPIError(w, http.StatusBadRequest, "invalid_branch", "invalid branch name")
		return
	}
	if !isValidCommitID(req.ParentID) {
		writeAPIError(w, http.StatusBadRequest, "invalid_commit_id", "parent_id must be a valid 64-char SHA-256 hex string")
		return
	}
	if req.Snapshot == nil && req.Command == nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "either snapshot or command is required")
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = "Update aircraft model"
	}
	if len(msg) > maxCommitMessageLen {
		msg = msg[:maxCommitMessageLen]
	}

	// Author is ALWAYS bound to the authenticated session user ID, never client-supplied.
	authorID := sess.User.ID

	rm.mu.Lock()
	branchHead, branchExists := rm.vcs.branches[branch]
	if !branchExists {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("branch %q not found", branch))
		return
	}
	parentCommit, parentExists := rm.vcs.commits[req.ParentID]
	if !parentExists {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("parent commit %q not found", req.ParentID))
		return
	}

	candidateModel, candidateJSON, err := buildCandidateModel(req.Snapshot, req.Command, parentCommit.SnapshotJSON, authorID)
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusBadRequest, "invalid_snapshot", err.Error())
		return
	}

	now := time.Now().UTC()

	// Case 1: Fast-forward commit when parent_id matches current branch head.
	if req.ParentID == branchHead {
		if len(rm.vcs.commits)+1 > s.maxCommitsPerProject() {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusTooManyRequests, "commit_quota_exceeded", "project commit limit reached")
			return
		}
		if rm.vcs.totalBytes+int64(len(candidateJSON)) > s.maxProjectVCSBytes() {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusInsufficientStorage, "vcs_storage_limit", "project VCS storage quota exceeded")
			return
		}

		commit := buildVCSCommit([]string{branchHead}, branch, authorID, msg, now, candidateJSON)
		rm.vcs.commits[commit.CommitID] = commit
		rm.vcs.totalBytes += int64(len(commit.SnapshotJSON))
		rm.vcs.branches[branch] = commit.CommitID
		if branch == "main" {
			s.syncRoomMainLocked(rm, candidateModel)
		}
		out := cloneVCSCommit(commit)
		rm.mu.Unlock()

		writeJSON(w, http.StatusCreated, CreateCommitResponse{
			ProjectID:  rm.id,
			Commit:     out,
			AutoMerged: false,
		})
		return
	}

	// Case 2: Concurrent edit! Find LCA and attempt automatic 3-way structural merge.
	lcaID, ok := findDAGLCA(rm.vcs.parentsOf, branchHead, req.ParentID)
	if !ok {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusConflict, "no_common_ancestor", "cannot find common ancestor between branch head and parent_id")
		return
	}
	lcaCommit := rm.vcs.commits[lcaID]
	headCommit := rm.vcs.commits[branchHead]

	mergeRes, err := Merge3Way(lcaCommit.SnapshotJSON, headCommit.SnapshotJSON, candidateJSON)
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusInternalServerError, "merge_failed", err.Error())
		return
	}
	if len(mergeRes.Conflicts) > 0 {
		oursSnap := bytes.Clone(headCommit.SnapshotJSON)
		rm.mu.Unlock()
		writeJSON(w, http.StatusConflict, MergeConflictError{
			Code:           "merge_conflict",
			Message:        fmt.Sprintf("automatic 3-way merge found %d conflict(s)", len(mergeRes.Conflicts)),
			Branch:         branch,
			BaseCommitID:   lcaID,
			OursCommitID:   branchHead,
			TheirsCommitID: req.ParentID,
			OursSnapshot:   oursSnap,
			Conflicts:      mergeRes.Conflicts,
		})
		return
	}

	mergedModel, mergedJSON, err := parseAndFinalizeModel(mergeRes.Merged)
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusUnprocessableEntity, "invalid_merged_model", err.Error())
		return
	}

	if len(rm.vcs.commits)+2 > s.maxCommitsPerProject() {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusTooManyRequests, "commit_quota_exceeded", "project commit limit reached")
		return
	}
	neededBytes := int64(len(candidateJSON) + len(mergedJSON))
	if rm.vcs.totalBytes+neededBytes > s.maxProjectVCSBytes() {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusInsufficientStorage, "vcs_storage_limit", "project VCS storage quota exceeded")
		return
	}

	workerCommit := buildVCSCommit([]string{req.ParentID}, branch, authorID, msg, now, candidateJSON)
	mergeCommit := buildVCSCommit(
		[]string{branchHead, workerCommit.CommitID},
		branch,
		authorID,
		"Merge: "+msg,
		now.Add(time.Nanosecond),
		mergedJSON,
	)

	rm.vcs.commits[workerCommit.CommitID] = workerCommit
	rm.vcs.commits[mergeCommit.CommitID] = mergeCommit
	rm.vcs.totalBytes += int64(len(workerCommit.SnapshotJSON) + len(mergeCommit.SnapshotJSON))
	rm.vcs.branches[branch] = mergeCommit.CommitID
	if branch == "main" {
		s.syncRoomMainLocked(rm, mergedModel)
	}
	out := cloneVCSCommit(mergeCommit)
	rm.mu.Unlock()

	writeJSON(w, http.StatusCreated, CreateCommitResponse{
		ProjectID:      rm.id,
		Commit:         out,
		WorkerCommitID: workerCommit.CommitID,
		AutoMerged:     true,
	})
}

func (s *Server) handleMergeBranch(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot merge branches", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var req MergeBranchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	targetBranch := req.TargetBranch
	if targetBranch == "" {
		targetBranch = "main"
	}
	if !isValidBranchName(targetBranch) {
		writeAPIError(w, http.StatusBadRequest, "invalid_branch", "invalid target_branch name")
		return
	}
	if req.SourceBranch == "" && req.SourceCommit == "" {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "source_branch or source_commit is required")
		return
	}
	if req.Strategy != "" && req.Strategy != "ours" && req.Strategy != "theirs" && req.Strategy != "manual" {
		writeAPIError(w, http.StatusBadRequest, "invalid_strategy", "strategy must be one of: ours, theirs, manual")
		return
	}

	authorID := sess.User.ID

	rm.mu.Lock()
	oursID, targetExists := rm.vcs.branches[targetBranch]
	if !targetExists {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("target branch %q not found", targetBranch))
		return
	}

	var theirsID string
	var sourceLabel string
	if req.SourceBranch != "" {
		if !isValidBranchName(req.SourceBranch) {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusBadRequest, "invalid_branch", "invalid source_branch name")
			return
		}
		head, exists := rm.vcs.branches[req.SourceBranch]
		if !exists {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("source branch %q not found", req.SourceBranch))
			return
		}
		theirsID = head
		sourceLabel = req.SourceBranch
	} else {
		if !isValidCommitID(req.SourceCommit) {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusBadRequest, "invalid_commit_id", "invalid source_commit format")
			return
		}
		if _, exists := rm.vcs.commits[req.SourceCommit]; !exists {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("source commit %q not found", req.SourceCommit))
			return
		}
		theirsID = req.SourceCommit
		sourceLabel = req.SourceCommit[:12]
	}

	lcaID, ok := findDAGLCA(rm.vcs.parentsOf, oursID, theirsID)
	if !ok {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusConflict, "no_common_ancestor", "no common ancestor found for merge")
		return
	}

	lcaCommit := rm.vcs.commits[lcaID]
	oursCommit := rm.vcs.commits[oursID]

	var theirsJSON []byte
	var extraWorkerCommit *VCSCommit
	now := time.Now().UTC()

	if req.TheirsSnapshot != nil {
		var err error
		theirsJSON, err = canonicalModelJSON(req.TheirsSnapshot)
		if err != nil {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusBadRequest, "invalid_snapshot", err.Error())
			return
		}
		extraWorkerCommit = buildVCSCommit([]string{theirsID}, targetBranch, authorID, "Concurrent edit before merge", now, theirsJSON)
	} else {
		theirsJSON = rm.vcs.commits[theirsID].SnapshotJSON
	}

	mergeRes, err := Merge3Way(lcaCommit.SnapshotJSON, oursCommit.SnapshotJSON, theirsJSON)
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusInternalServerError, "merge_failed", err.Error())
		return
	}

	resolvedDoc := mergeRes.Merged
	if len(mergeRes.Conflicts) > 0 {
		overrides, unresolved := resolveConflicts(mergeRes.Conflicts, req.Strategy, req.Resolutions)
		if len(unresolved) > 0 {
			oursSnap := bytes.Clone(oursCommit.SnapshotJSON)
			rm.mu.Unlock()
			writeJSON(w, http.StatusConflict, MergeConflictError{
				Code:           "merge_conflict",
				Message:        fmt.Sprintf("%d unresolved merge conflict(s)", len(unresolved)),
				Branch:         targetBranch,
				BaseCommitID:   lcaID,
				OursCommitID:   oursID,
				TheirsCommitID: theirsID,
				OursSnapshot:   oursSnap,
				Conflicts:      unresolved,
			})
			return
		}
		resolvedDoc, err = ApplyResolutions(resolvedDoc, overrides)
		if err != nil {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusBadRequest, "invalid_resolution", err.Error())
			return
		}
	} else if len(req.Resolutions) > 0 {
		resolvedDoc, err = ApplyResolutions(resolvedDoc, req.Resolutions)
		if err != nil {
			rm.mu.Unlock()
			writeAPIError(w, http.StatusBadRequest, "invalid_resolution", err.Error())
			return
		}
	}

	mergedModel, mergedJSON, err := parseAndFinalizeModel(resolvedDoc)
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusUnprocessableEntity, "invalid_merged_model", err.Error())
		return
	}

	commitsToAdd := 1
	bytesToAdd := int64(len(mergedJSON))
	secondParent := theirsID
	if extraWorkerCommit != nil {
		commitsToAdd = 2
		bytesToAdd += int64(len(extraWorkerCommit.SnapshotJSON))
		secondParent = extraWorkerCommit.CommitID
	}

	if len(rm.vcs.commits)+commitsToAdd > s.maxCommitsPerProject() {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusTooManyRequests, "commit_quota_exceeded", "project commit limit reached")
		return
	}
	if rm.vcs.totalBytes+bytesToAdd > s.maxProjectVCSBytes() {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusInsufficientStorage, "vcs_storage_limit", "project VCS storage quota exceeded")
		return
	}

	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = fmt.Sprintf("Merge %s into %s", sourceLabel, targetBranch)
	}
	if len(msg) > maxCommitMessageLen {
		msg = msg[:maxCommitMessageLen]
	}

	if extraWorkerCommit != nil {
		rm.vcs.commits[extraWorkerCommit.CommitID] = extraWorkerCommit
		rm.vcs.totalBytes += int64(len(extraWorkerCommit.SnapshotJSON))
	}

	mergeCommit := buildVCSCommit(
		[]string{oursID, secondParent},
		targetBranch,
		authorID,
		msg,
		now.Add(time.Nanosecond),
		mergedJSON,
	)
	rm.vcs.commits[mergeCommit.CommitID] = mergeCommit
	rm.vcs.totalBytes += int64(len(mergeCommit.SnapshotJSON))
	rm.vcs.branches[targetBranch] = mergeCommit.CommitID
	if targetBranch == "main" {
		s.syncRoomMainLocked(rm, mergedModel)
	}
	out := cloneVCSCommit(mergeCommit)
	workerID := ""
	if extraWorkerCommit != nil {
		workerID = extraWorkerCommit.CommitID
	}
	rm.mu.Unlock()

	writeJSON(w, http.StatusCreated, CreateCommitResponse{
		ProjectID:      rm.id,
		Commit:         out,
		WorkerCommitID: workerID,
		AutoMerged:     len(mergeRes.Conflicts) == 0,
	})
}

func resolveConflicts(
	conflicts []MergeConflict,
	strategy string,
	resolutions map[string]json.RawMessage,
) (map[string]json.RawMessage, []MergeConflict) {
	overrides := make(map[string]json.RawMessage, len(conflicts))
	unresolved := make([]MergeConflict, 0)

	for _, c := range conflicts {
		if val, ok := resolutions[c.Path]; ok {
			overrides[c.Path] = val
			continue
		}
		switch strategy {
		case "ours":
			overrides[c.Path] = c.OursValue
		case "theirs":
			overrides[c.Path] = c.TheirsValue
		default:
			unresolved = append(unresolved, c)
		}
	}
	return overrides, unresolved
}

func buildCandidateModel(
	snap *model.AircraftModel,
	cmdEnv *CommandEnvelope,
	parentSnapJSON []byte,
	authorID string,
) (*model.AircraftModel, []byte, error) {
	if snap != nil {
		cp, err := snap.Clone()
		if err != nil {
			return nil, nil, err
		}
		if err := cp.Finalize(); err != nil {
			return nil, nil, err
		}
		raw, err := model.CanonicalJSON(cp)
		if err != nil {
			return nil, nil, err
		}
		return cp, raw, nil
	}

	var baseModel model.AircraftModel
	if err := json.Unmarshal(parentSnapJSON, &baseModel); err != nil {
		return nil, nil, fmt.Errorf("unmarshal parent snapshot: %w", err)
	}
	env := *cmdEnv
	env.Author = authorID
	cmd, err := buildCommand(env)
	if err != nil {
		return nil, nil, err
	}
	next, _, err := cmd.Apply(&baseModel)
	if err != nil {
		return nil, nil, err
	}
	if err := next.Finalize(); err != nil {
		return nil, nil, err
	}
	raw, err := model.CanonicalJSON(next)
	if err != nil {
		return nil, nil, err
	}
	return next, raw, nil
}

func parseAndFinalizeModel(raw []byte) (*model.AircraftModel, []byte, error) {
	var m model.AircraftModel
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, fmt.Errorf("unmarshal merged model: %w", err)
	}
	if err := m.Finalize(); err != nil {
		return nil, nil, fmt.Errorf("finalize merged model: %w", err)
	}
	canonical, err := model.CanonicalJSON(&m)
	if err != nil {
		return nil, nil, fmt.Errorf("canonicalize merged model: %w", err)
	}
	return &m, canonical, nil
}

func (s *Server) syncRoomMainLocked(rm *projectRoom, m *model.AircraftModel) {
	if m == nil {
		return
	}
	if st, err := model.NewStore(m); err == nil {
		rm.store = st
	}
	rm.updatedAt = time.Now().UTC()
	rm.revisionSeq++
	s.persistRoomLocked(rm.id, m)
}
