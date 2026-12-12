package server

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"io"
	"net/http"
	"strings"
	"time"
)

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot create projects", sess.User.Role))
		return
	}
	var req CreateProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	var ac *model.AircraftModel
	var err error
	if req.Model != nil {
		ac, err = req.Model.Clone()
		if err == nil {
			if req.Name != "" {
				ac.Meta.Name = req.Name
			}
			if req.Description != "" {
				ac.Meta.Description = req.Description
			}
			err = ac.Finalize()
		}
	} else {
		ac, err = buildTemplateModel(req.Template, req.Name, req.Description)
	}
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_model", err.Error())
		return
	}

	projID := sanitizeProjectID(req.ID)
	if projID == "" {
		projID = sanitizeProjectID(ac.Meta.Name)
	}
	if projID == "" {
		projID, _ = randomHexToken("proj_", 6)
	}

	room, err := newProjectRoomWithAuthor(projID, ac, sess.User.ID)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}

	s.roomsMu.Lock()
	if _, exists := s.rooms[projID]; exists {
		s.roomsMu.Unlock()
		writeAPIError(w, http.StatusConflict, "project_exists", fmt.Sprintf("project %q already exists", projID))
		return
	}
	s.rooms[projID] = room
	s.persistRoomLocked(projID, ac)
	s.roomsMu.Unlock()

	writeJSON(w, http.StatusCreated, roomSnapshot(room))
}

func (s *Server) getRoom(id string) (*projectRoom, bool) {
	s.roomsMu.RLock()
	defer s.roomsMu.RUnlock()
	rm, ok := s.rooms[id]
	return rm, ok
}

func roomSnapshot(rm *projectRoom) ProjectSnapshot {
	rm.mu.RLock()
	defer rm.mu.RUnlock()
	snap := rm.store.Snapshot()
	pres := make(map[string]Presence, len(rm.presence))
	for k, v := range rm.presence {
		pres[k] = v
	}
	return ProjectSnapshot{
		ID:          rm.id,
		Name:        snap.Meta.Name,
		Revision:    snap.Revision,
		Model:       snap,
		Presence:    pres,
		UpdatedAt:   rm.updatedAt,
		RevisionSeq: rm.revisionSeq,
	}
}

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	writeJSON(w, http.StatusOK, roomSnapshot(rm))
}

func (s *Server) handleSubmitCommand(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q is read-only and cannot submit commands", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var env CommandEnvelope
	if err := decodeJSON(r, &env); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	// Always attribute commands to the authenticated session user.
	env.Author = sess.User.Username
	cmd, err := buildCommand(env)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_command", err.Error())
		return
	}

	rm.mu.Lock()
	cur := rm.store.Snapshot()
	if env.BaseRevision != "" && env.BaseRevision != cur.Revision {
		conflict := ConflictError{
			Code:             "revision_conflict",
			Message:          fmt.Sprintf("stale base_revision %s; current revision is %s", env.BaseRevision, cur.Revision),
			ExpectedRevision: env.BaseRevision,
			CurrentRevision:  cur.Revision,
			CurrentModel:     cur,
		}
		rm.mu.Unlock()
		writeJSON(w, http.StatusConflict, conflict)
		return
	}
	if env.BaseRevision == "" {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusBadRequest, "missing_base_revision", "base_revision is required for optimistic concurrency control")
		return
	}

	next, diff, err := rm.store.Commit(cmd)
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusBadRequest, "command_failed", err.Error())
		return
	}
	rm.updatedAt = time.Now().UTC()
	rm.revisionSeq++
	revSeq := rm.revisionSeq
	s.persistRoomLocked(rm.id, next)
	rm.mu.Unlock()

	rm.broadcast(EventRevisionApplied, RevisionAppliedEvent{
		RevisionID:     next.Revision,
		ParentRevision: next.ParentRev,
		Op:             env.Op,
		Author:         env.Author,
		Summary:        diff.HumanSummary,
		ChangedPaths:   diff.ChangedPaths,
		RevisionSeq:    revSeq,
	})

	writeJSON(w, http.StatusOK, CommandResult{
		ProjectID:      rm.id,
		Revision:       next.Revision,
		ParentRevision: next.ParentRev,
		Op:             env.Op,
		Author:         env.Author,
		Diff:           diff,
		Model:          next,
		RevisionSeq:    revSeq,
	})
}

func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot undo", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var occReq struct {
		BaseRevision model.RevisionID `json:"base_revision,omitempty"`
	}
	if r.Body != nil {
		if err := decodeJSONOptional(r, &occReq); err != nil {
			writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}

	rm.mu.Lock()
	cur := rm.store.Snapshot()
	if occReq.BaseRevision != "" && occReq.BaseRevision != cur.Revision {
		conflict := ConflictError{
			Code:             "revision_conflict",
			Message:          fmt.Sprintf("stale base_revision %s; current revision is %s", occReq.BaseRevision, cur.Revision),
			ExpectedRevision: occReq.BaseRevision,
			CurrentRevision:  cur.Revision,
			CurrentModel:     cur,
		}
		rm.mu.Unlock()
		writeJSON(w, http.StatusConflict, conflict)
		return
	}
	prevRev := cur.Revision
	next, err := rm.store.Undo()
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusConflict, "undo_unavailable", err.Error())
		return
	}
	rm.updatedAt = time.Now().UTC()
	rm.revisionSeq++
	revSeq := rm.revisionSeq
	s.persistRoomLocked(rm.id, next)
	rm.mu.Unlock()

	diff := model.DiffSummary{ChangedPaths: []string{"*"}, HumanSummary: "Undo"}
	rm.broadcast(EventRevisionApplied, RevisionAppliedEvent{
		RevisionID:     next.Revision,
		ParentRevision: prevRev,
		Op:             "undo",
		Author:         sess.User.Username,
		Summary:        diff.HumanSummary,
		ChangedPaths:   diff.ChangedPaths,
		RevisionSeq:    revSeq,
	})

	writeJSON(w, http.StatusOK, CommandResult{
		ProjectID:      rm.id,
		Revision:       next.Revision,
		ParentRevision: prevRev,
		Op:             "undo",
		Author:         sess.User.Username,
		Diff:           diff,
		Model:          next,
		RevisionSeq:    revSeq,
	})
}

func (s *Server) handleRedo(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !sess.User.Role.CanMutate() {
		writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q cannot redo", sess.User.Role))
		return
	}
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}

	var occReq struct {
		BaseRevision model.RevisionID `json:"base_revision,omitempty"`
	}
	if r.Body != nil {
		if err := decodeJSONOptional(r, &occReq); err != nil {
			writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}

	rm.mu.Lock()
	cur := rm.store.Snapshot()
	if occReq.BaseRevision != "" && occReq.BaseRevision != cur.Revision {
		conflict := ConflictError{
			Code:             "revision_conflict",
			Message:          fmt.Sprintf("stale base_revision %s; current revision is %s", occReq.BaseRevision, cur.Revision),
			ExpectedRevision: occReq.BaseRevision,
			CurrentRevision:  cur.Revision,
			CurrentModel:     cur,
		}
		rm.mu.Unlock()
		writeJSON(w, http.StatusConflict, conflict)
		return
	}
	prevRev := cur.Revision
	next, err := rm.store.Redo()
	if err != nil {
		rm.mu.Unlock()
		writeAPIError(w, http.StatusConflict, "redo_unavailable", err.Error())
		return
	}
	rm.updatedAt = time.Now().UTC()
	rm.revisionSeq++
	revSeq := rm.revisionSeq
	s.persistRoomLocked(rm.id, next)
	rm.mu.Unlock()

	diff := model.DiffSummary{ChangedPaths: []string{"*"}, HumanSummary: "Redo"}
	rm.broadcast(EventRevisionApplied, RevisionAppliedEvent{
		RevisionID:     next.Revision,
		ParentRevision: prevRev,
		Op:             "redo",
		Author:         sess.User.Username,
		Summary:        diff.HumanSummary,
		ChangedPaths:   diff.ChangedPaths,
		RevisionSeq:    revSeq,
	})

	writeJSON(w, http.StatusOK, CommandResult{
		ProjectID:      rm.id,
		Revision:       next.Revision,
		ParentRevision: prevRev,
		Op:             "redo",
		Author:         sess.User.Username,
		Diff:           diff,
		Model:          next,
		RevisionSeq:    revSeq,
	})
}

func (s *Server) handleGetPresence(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	rm.mu.RLock()
	pres := make(map[string]Presence, len(rm.presence))
	for k, v := range rm.presence {
		pres[k] = v
	}
	rm.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"presence": pres})
}

func (s *Server) handleUpdatePresence(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	var req Presence
	if err := decodeJSON(r, &req); err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	p := Presence{
		UserID:       sess.User.ID,
		DisplayName:  sess.User.DisplayName,
		ColorHex:     sess.User.ColorHex,
		ActiveMode:   req.ActiveMode,
		SelectedComp: req.SelectedComp,
		UpdatedAt:    time.Now().UTC(),
	}
	if req.ColorHex != "" {
		p.ColorHex = req.ColorHex
	}

	rm.mu.Lock()
	rm.presence[sess.User.ID] = p
	rm.mu.Unlock()

	rm.broadcast(EventPresenceUpdated, PresenceUpdatedEvent{Presence: p})
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "streaming_unsupported", "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sub := rm.addSubscriber(sess.User)
	defer func() {
		rm.removeSubscriber(sub.id)
		rm.broadcast(EventUserLeft, UserPresenceEvent{
			UserID:      sess.User.ID,
			DisplayName: sess.User.DisplayName,
			Role:        sess.User.Role,
			ColorHex:    sess.User.ColorHex,
		})
	}()

	// Flush initial SSE comment so the client immediately receives headers and knows the stream is live.
	_, _ = fmt.Fprintf(w, ": connected project=%s user=%s\n\n", rm.id, sess.User.Username)
	flusher.Flush()

	rm.broadcast(EventUserJoined, UserPresenceEvent{
		UserID:      sess.User.ID,
		DisplayName: sess.User.DisplayName,
		Role:        sess.User.Role,
		ColorHex:    sess.User.ColorHex,
	})

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownCtx.Done():
			return
		case <-keepalive.C:
			_, err := fmt.Fprint(w, ": keepalive\n\n")
			if err != nil {
				return
			}
			flusher.Flush()
		case ev := <-sub.ch:
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Type, raw); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleCompute(w http.ResponseWriter, r *http.Request, sess *Session) {
	id := r.PathValue("id")
	rm, ok := s.getRoom(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", fmt.Sprintf("project %q not found", id))
		return
	}
	domain := ComputeDomain(strings.ToLower(strings.TrimSpace(r.PathValue("domain"))))
	if !domain.IsValid() {
		writeAPIError(w, http.StatusBadRequest, "invalid_domain", fmt.Sprintf("unsupported compute domain %q", domain))
		return
	}

	var req ComputeRequest
	if r.Body != nil {
		err := decodeJSONOptional(r, &req)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}

	if domain == ComputeEvo && strings.EqualFold(paramString(req.Params, "backend", ""), "colab_gpu") {
		if !sess.User.Role.CanMutate() {
			writeAPIError(w, http.StatusForbidden, "forbidden", fmt.Sprintf("role %q is not permitted to invoke colab_gpu compute", sess.User.Role))
			return
		}
	}

	// Enforce bounded concurrency across all compute jobs.
	select {
	case s.computeSem <- struct{}{}:
		defer func() { <-s.computeSem }()
	case <-r.Context().Done():
		writeAPIError(w, http.StatusServiceUnavailable, "compute_cancelled", "compute request cancelled while waiting for worker slot")
		return
	case <-s.shutdownCtx.Done():
		writeAPIError(w, http.StatusServiceUnavailable, "server_shutting_down", "server shutting down")
		return
	}

	computeCtx, computeCancel := context.WithTimeout(r.Context(), computeTimeout)
	defer computeCancel()

	// Snapshot under rm.mu.RLock so concurrent VCS main-branch sync cannot race on rm.store.
	rm.mu.RLock()
	snap := rm.store.Snapshot()
	rm.mu.RUnlock()
	jobID := fmt.Sprintf("job_%s_%d", domain, s.jobCounter.Add(1))
	start := time.Now()

	rm.broadcast(EventJobProgress, JobProgressEvent{
		JobID:      jobID,
		Domain:     domain,
		RevisionID: snap.Revision,
		Author:     sess.User.Username,
		Stage:      "running",
		Progress:   0.1,
	})

	data, err := executeCompute(computeCtx, domain, snap, req.Params)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		rm.broadcast(EventJobCompleted, JobCompletedEvent{
			JobID:      jobID,
			Domain:     domain,
			RevisionID: snap.Revision,
			Author:     sess.User.Username,
			Status:     "failed",
			ElapsedMS:  elapsed,
			Error:      err.Error(),
		})
		writeJSON(w, http.StatusUnprocessableEntity, ComputeResult{
			JobID:      jobID,
			ProjectID:  rm.id,
			RevisionID: snap.Revision,
			Domain:     domain,
			Status:     "failed",
			ElapsedMS:  elapsed,
			Error:      err.Error(),
		})
		return
	}

	rm.broadcast(EventJobCompleted, JobCompletedEvent{
		JobID:      jobID,
		Domain:     domain,
		RevisionID: snap.Revision,
		Author:     sess.User.Username,
		Status:     "completed",
		ElapsedMS:  elapsed,
	})

	writeJSON(w, http.StatusOK, ComputeResult{
		JobID:      jobID,
		ProjectID:  rm.id,
		RevisionID: snap.Revision,
		Domain:     domain,
		Status:     "completed",
		ElapsedMS:  elapsed,
		Data:       data,
	})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 16<<20))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	return nil
}

func decodeJSONOptional(r *http.Request, dst any) error {
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, APIError{
		Code:    code,
		Message: msg,
		Status:  status,
	})
}

func sanitizeProjectID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}
