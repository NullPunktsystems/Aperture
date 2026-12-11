// Package airframevcs provides spatial 3D part comments, jump-to-part focus
// targets, and a unified aerospace bug-finder with 1-click auto-fixes for
// Aperture airframe models.
package airframevcs

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
)

// Severity classifies the engineering urgency of a spatial comment or bug card.
type Severity string

const (
	SeverityInfo    Severity = "INFO"
	SeverityWarn    Severity = "WARN"
	SeverityBug     Severity = "BUG"
	SeverityBlocker Severity = "BLOCKER"
)

// SeverityRank returns a sortable rank where higher means more severe.
func (s Severity) Rank() int {
	switch s {
	case SeverityBlocker:
		return 4
	case SeverityBug:
		return 3
	case SeverityWarn:
		return 2
	default:
		return 1
	}
}

// Valid reports whether s is a recognized severity level.
func (s Severity) Valid() bool {
	switch s {
	case SeverityInfo, SeverityWarn, SeverityBug, SeverityBlocker:
		return true
	default:
		return false
	}
}

// CommentStatus tracks whether a spatial 3D comment thread is open or resolved.
type CommentStatus string

const (
	StatusOpen     CommentStatus = "OPEN"
	StatusResolved CommentStatus = "RESOLVED"
)

// CommentReply is a threaded response attached to a SpatialComment.
type CommentReply struct {
	ID        string    `json:"id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// SpatialComment pins a design review note or blocker to an airframe part, bay,
// or aerodynamic surface at exact CAD coordinates (meters).
type SpatialComment struct {
	ID         string         `json:"id"`
	PartID     string         `json:"part_id"`
	AnchorCAD  math3d.Vec3    `json:"anchor_cad"`
	Author     string         `json:"author"`
	Title      string         `json:"title"`
	Body       string         `json:"body"`
	Severity   Severity       `json:"severity"`
	Status     CommentStatus  `json:"status"`
	CreatedAt  time.Time      `json:"created_at"`
	ResolvedAt *time.Time     `json:"resolved_at,omitempty"`
	ResolvedBy string         `json:"resolved_by,omitempty"`
	Replies    []CommentReply `json:"replies"`
}

// FocusTarget describes a 3D camera target for jumping directly to a part or comment.
type FocusTarget struct {
	PartID       string      `json:"part_id"`
	AnchorCAD    math3d.Vec3 `json:"anchor_cad"`
	CameraRadius float64     `json:"camera_radius_m"`
	Label        string      `json:"label"`
}

// FocusTarget returns the jump-to-part camera target for this comment.
func (c SpatialComment) FocusTarget() FocusTarget {
	label := c.Title
	if label == "" {
		label = c.PartID
	}
	return FocusTarget{
		PartID:       c.PartID,
		AnchorCAD:    c.AnchorCAD,
		CameraRadius: 2.2,
		Label:        label,
	}
}

// Sentinel errors for CommentStore operations.
var (
	ErrCommentNotFound = errors.New("airframevcs: comment not found")
	ErrInvalidComment  = errors.New("airframevcs: invalid spatial comment")
)

// CommentStore is a thread-safe in-memory store for spatial 3D airframe comments.
// Its zero value is ready to use.
type CommentStore struct {
	mu       sync.RWMutex
	nextSeq  int
	comments []SpatialComment
}

// NewCommentStore creates an initialized CommentStore.
func NewCommentStore() *CommentStore {
	return &CommentStore{
		comments: []SpatialComment{},
	}
}

// AddComment validates and appends a new spatial 3D comment pinned to a part.
func (s *CommentStore) AddComment(c SpatialComment) (SpatialComment, error) {
	if err := validateCommentInput(&c); err != nil {
		return SpatialComment{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.nextSeq++
	if c.ID == "" {
		c.ID = fmt.Sprintf("cmt-%04d", s.nextSeq)
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	if c.Status == "" {
		c.Status = StatusOpen
	}
	if c.Replies == nil {
		c.Replies = []CommentReply{}
	}

	s.comments = append(s.comments, cloneComment(c))
	return cloneComment(c), nil
}

// AddReply appends a reply to an existing spatial comment thread.
func (s *CommentStore) AddReply(commentID, author, body string) (CommentReply, error) {
	author = strings.TrimSpace(author)
	body = strings.TrimSpace(body)
	if author == "" || body == "" {
		return CommentReply{}, fmt.Errorf("%w: reply author and body are required", ErrInvalidComment)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.comments {
		if s.comments[i].ID != commentID {
			continue
		}
		rep := CommentReply{
			ID:        fmt.Sprintf("%s-r%d", commentID, len(s.comments[i].Replies)+1),
			Author:    author,
			Body:      body,
			CreatedAt: time.Now().UTC(),
		}
		s.comments[i].Replies = append(s.comments[i].Replies, rep)
		return rep, nil
	}
	return CommentReply{}, fmt.Errorf("%w: %q", ErrCommentNotFound, commentID)
}

// Resolve marks a comment as RESOLVED.
func (s *CommentStore) Resolve(commentID, resolvedBy string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.comments {
		if s.comments[i].ID != commentID {
			continue
		}
		now := time.Now().UTC()
		s.comments[i].Status = StatusResolved
		s.comments[i].ResolvedAt = &now
		s.comments[i].ResolvedBy = strings.TrimSpace(resolvedBy)
		return nil
	}
	return fmt.Errorf("%w: %q", ErrCommentNotFound, commentID)
}

// Reopen transitions a resolved comment back to OPEN.
func (s *CommentStore) Reopen(commentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i := range s.comments {
		if s.comments[i].ID != commentID {
			continue
		}
		s.comments[i].Status = StatusOpen
		s.comments[i].ResolvedAt = nil
		s.comments[i].ResolvedBy = ""
		return nil
	}
	return fmt.Errorf("%w: %q", ErrCommentNotFound, commentID)
}

// Get returns a copy of a single comment by ID.
func (s *CommentStore) Get(commentID string) (SpatialComment, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, c := range s.comments {
		if c.ID == commentID {
			return cloneComment(c), true
		}
	}
	return SpatialComment{}, false
}

// List returns all comments ordered by open-first, severity descending, then newest first.
func (s *CommentStore) List() []SpatialComment {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]SpatialComment, 0, len(s.comments))
	for _, c := range s.comments {
		out = append(out, cloneComment(c))
	}
	slices.SortFunc(out, compareComments)
	return out
}

// ByPart returns all comments pinned to the specified part ID.
func (s *CommentStore) ByPart(partID string) []SpatialComment {
	target := strings.TrimSpace(partID)
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := []SpatialComment{}
	for _, c := range s.comments {
		if strings.EqualFold(c.PartID, target) {
			out = append(out, cloneComment(c))
		}
	}
	slices.SortFunc(out, compareComments)
	return out
}

// OpenBlockers returns all unresolved BLOCKER comments.
func (s *CommentStore) OpenBlockers() []SpatialComment {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := []SpatialComment{}
	for _, c := range s.comments {
		if c.Status == StatusOpen && c.Severity == SeverityBlocker {
			out = append(out, cloneComment(c))
		}
	}
	slices.SortFunc(out, compareComments)
	return out
}

// JumpToComment returns the 3D FocusTarget for a stored comment ID.
func (s *CommentStore) JumpToComment(commentID string) (FocusTarget, error) {
	c, ok := s.Get(commentID)
	if !ok {
		return FocusTarget{}, fmt.Errorf("%w: %q", ErrCommentNotFound, commentID)
	}
	return c.FocusTarget(), nil
}

// MarshalJSON serializes the stored comments as a JSON array.
func (s *CommentStore) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.List())
}

// UnmarshalJSON replaces store contents from a JSON array of SpatialComments.
func (s *CommentStore) UnmarshalJSON(data []byte) error {
	var loaded []SpatialComment
	if err := json.Unmarshal(data, &loaded); err != nil {
		return fmt.Errorf("airframevcs: unmarshal comments: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.comments = make([]SpatialComment, 0, len(loaded))
	for _, c := range loaded {
		if c.Replies == nil {
			c.Replies = []CommentReply{}
		}
		s.comments = append(s.comments, cloneComment(c))
	}
	if len(loaded) > s.nextSeq {
		s.nextSeq = len(loaded)
	}
	return nil
}

func validateCommentInput(c *SpatialComment) error {
	c.PartID = strings.TrimSpace(c.PartID)
	c.Author = strings.TrimSpace(c.Author)
	c.Title = strings.TrimSpace(c.Title)
	c.Body = strings.TrimSpace(c.Body)

	if c.PartID == "" {
		return fmt.Errorf("%w: part_id is required", ErrInvalidComment)
	}
	if c.Body == "" && c.Title == "" {
		return fmt.Errorf("%w: title or body is required", ErrInvalidComment)
	}
	if c.Author == "" {
		c.Author = "engineer"
	}
	if c.Severity == "" {
		c.Severity = SeverityInfo
	}
	if !c.Severity.Valid() {
		return fmt.Errorf("%w: unsupported severity %q", ErrInvalidComment, c.Severity)
	}
	if !isFiniteVec3(c.AnchorCAD) {
		return fmt.Errorf("%w: non-finite 3D anchor coordinates", ErrInvalidComment)
	}
	return nil
}

func isFiniteVec3(v math3d.Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

func cloneComment(c SpatialComment) SpatialComment {
	cp := c
	if c.ResolvedAt != nil {
		t := *c.ResolvedAt
		cp.ResolvedAt = &t
	}
	cp.Replies = append([]CommentReply{}, c.Replies...)
	return cp
}

func compareComments(a, b SpatialComment) int {
	aOpen := a.Status == StatusOpen
	bOpen := b.Status == StatusOpen
	if aOpen != bOpen {
		if aOpen {
			return -1
		}
		return 1
	}
	if ra, rb := a.Severity.Rank(), b.Severity.Rank(); ra != rb {
		return rb - ra
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return 1
	}
	return strings.Compare(a.ID, b.ID)
}
