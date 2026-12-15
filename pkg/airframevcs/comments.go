// Package airframevcs provides spatial 3D part comments, jump-to-part focus
// targets, and a unified aerospace bug-finder with 1-click auto-fixes for
// Aperture airframe models.
package airframevcs

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/hwvcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// Severity classifies the engineering urgency of a spatial comment or bug card.
type Severity = hwvcs.Severity

const (
	SeverityInfo    = hwvcs.SeverityInfo
	SeverityWarn    = hwvcs.SeverityWarn
	SeverityBug     = hwvcs.SeverityBug
	SeverityBlocker = hwvcs.SeverityBlocker
)

// CommentStatus tracks whether a spatial 3D comment thread is open or resolved.
type CommentStatus = hwvcs.Status

const (
	StatusOpen     = hwvcs.StatusOpen
	StatusResolved = hwvcs.StatusResolved
)

// CommentReply is a threaded response attached to a SpatialComment.
type CommentReply = hwvcs.Reply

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
	f := toCoreComment(c).Focus(2.2)
	return FocusTarget{
		PartID:       f.Ref,
		AnchorCAD:    math3d.Vec3{X: f.Anchor.X, Y: f.Anchor.Y, Z: f.Anchor.Z},
		CameraRadius: f.Radius,
		Label:        f.Label,
	}
}

// Sentinel errors for CommentStore operations.
var (
	ErrCommentNotFound = hwvcs.ErrCommentNotFound
	ErrInvalidComment  = hwvcs.ErrInvalidComment
)

// CommentStore is a thread-safe in-memory store for spatial 3D airframe comments
// backed by gongjang-core's hwvcs.CommentStore. Its zero value is ready to use.
type CommentStore struct {
	mu      sync.Mutex
	nextSeq int
	core    hwvcs.CommentStore
}

// NewCommentStore creates an initialized CommentStore.
func NewCommentStore() *CommentStore {
	return &CommentStore{}
}

// AddComment validates and appends a new spatial 3D comment pinned to a part.
func (s *CommentStore) AddComment(c SpatialComment) (SpatialComment, error) {
	if strings.TrimSpace(c.Author) == "" {
		c.Author = "engineer"
	}
	if strings.TrimSpace(c.ID) == "" {
		s.mu.Lock()
		for {
			s.nextSeq++
			cand := fmt.Sprintf("cmt-%04d", s.nextSeq)
			if _, exists := s.core.Get(cand); !exists {
				c.ID = cand
				break
			}
		}
		s.mu.Unlock()
	}
	added, err := s.core.Add(toCoreComment(c))
	if err != nil {
		return SpatialComment{}, err
	}
	return fromCoreComment(added), nil
}

// AddReply appends a reply to an existing spatial comment thread.
func (s *CommentStore) AddReply(commentID, author, body string) (CommentReply, error) {
	author = strings.TrimSpace(author)
	if author == "" {
		return CommentReply{}, fmt.Errorf("%w: reply author and body are required", ErrInvalidComment)
	}
	return s.core.Reply(commentID, author, body)
}

// Resolve marks a comment as RESOLVED.
func (s *CommentStore) Resolve(commentID, resolvedBy string) error {
	return s.core.Resolve(commentID, resolvedBy, "")
}

// Reopen transitions a resolved comment back to OPEN.
func (s *CommentStore) Reopen(commentID string) error {
	return s.core.Reopen(commentID)
}

// Get returns a copy of a single comment by ID.
func (s *CommentStore) Get(commentID string) (SpatialComment, bool) {
	c, ok := s.core.Get(commentID)
	if !ok {
		return SpatialComment{}, false
	}
	return fromCoreComment(c), true
}

// List returns all comments ordered by open-first, severity descending, then newest first.
func (s *CommentStore) List() []SpatialComment {
	return fromCoreComments(s.core.List())
}

// ByPart returns all comments pinned to the specified part ID.
func (s *CommentStore) ByPart(partID string) []SpatialComment {
	return fromCoreComments(s.core.ByTarget(hwvcs.TargetPart, partID))
}

// Near returns all comments within radiusM of centerCAD in 3D.
func (s *CommentStore) Near(centerCAD math3d.Vec3, radiusM float64) []SpatialComment {
	if radiusM < 0 || math.IsNaN(radiusM) || math.IsInf(radiusM, 0) {
		return []SpatialComment{}
	}
	return fromCoreComments(s.core.Near(hwvcs.Vec3{X: centerCAD.X, Y: centerCAD.Y, Z: centerCAD.Z}, radiusM))
}

// OpenBlockers returns all unresolved BLOCKER comments.
func (s *CommentStore) OpenBlockers() []SpatialComment {
	return fromCoreComments(s.core.OpenBlockers())
}

// JumpToComment returns the 3D FocusTarget for a stored comment ID.
func (s *CommentStore) JumpToComment(commentID string) (FocusTarget, error) {
	f, err := s.core.JumpTo(commentID, 2.2)
	if err != nil {
		return FocusTarget{}, err
	}
	return FocusTarget{
		PartID:       f.Ref,
		AnchorCAD:    math3d.Vec3{X: f.Anchor.X, Y: f.Anchor.Y, Z: f.Anchor.Z},
		CameraRadius: f.Radius,
		Label:        f.Label,
	}, nil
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
	coreComments := make([]hwvcs.Comment, 0, len(loaded))
	for _, c := range loaded {
		coreComments = append(coreComments, toCoreComment(c))
	}
	raw, err := json.Marshal(coreComments)
	if err != nil {
		return fmt.Errorf("airframevcs: encode comments: %w", err)
	}
	if err := s.core.UnmarshalJSON(raw); err != nil {
		return fmt.Errorf("airframevcs: unmarshal comments: %w", err)
	}
	s.mu.Lock()
	if len(loaded) > s.nextSeq {
		s.nextSeq = len(loaded)
	}
	s.mu.Unlock()
	return nil
}

func toCoreComment(c SpatialComment) hwvcs.Comment {
	return hwvcs.Comment{
		ID:         c.ID,
		Target:     hwvcs.Target{Kind: hwvcs.TargetPart, Ref: c.PartID},
		Anchor:     hwvcs.Vec3{X: c.AnchorCAD.X, Y: c.AnchorCAD.Y, Z: c.AnchorCAD.Z},
		Author:     c.Author,
		Title:      c.Title,
		Body:       c.Body,
		Severity:   c.Severity,
		Status:     c.Status,
		CreatedAt:  c.CreatedAt,
		ResolvedAt: c.ResolvedAt,
		ResolvedBy: c.ResolvedBy,
		Replies:    c.Replies,
	}
}

func fromCoreComment(c hwvcs.Comment) SpatialComment {
	return SpatialComment{
		ID:         c.ID,
		PartID:     c.Target.Ref,
		AnchorCAD:  math3d.Vec3{X: c.Anchor.X, Y: c.Anchor.Y, Z: c.Anchor.Z},
		Author:     c.Author,
		Title:      c.Title,
		Body:       c.Body,
		Severity:   c.Severity,
		Status:     c.Status,
		CreatedAt:  c.CreatedAt,
		ResolvedAt: c.ResolvedAt,
		ResolvedBy: c.ResolvedBy,
		Replies:    c.Replies,
	}
}

func fromCoreComments(in []hwvcs.Comment) []SpatialComment {
	out := make([]SpatialComment, len(in))
	for i, c := range in {
		out[i] = fromCoreComment(c)
	}
	return out
}
