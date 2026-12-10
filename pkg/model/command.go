package model

import (
	"errors"
	"sync"
	"sync/atomic"
)

// DiffSummary describes what changed between two AircraftModel revisions.
type DiffSummary struct {
	ChangedPaths []string `json:"changed_paths"`
	HumanSummary string   `json:"human_summary"`
}

// Command is an atomic, reversible mutation against an immutable AircraftModel.
type Command interface {
	ID() string
	Description() string
	Apply(prev *AircraftModel) (next *AircraftModel, diff DiffSummary, err error)
	Inverse() Command
}

// BatchCommand groups multiple Commands into one atomic RevisionID and undo step.
type BatchCommand struct {
	BatchID string
	Label   string
	Ops     []Command
}

func (b *BatchCommand) ID() string          { return b.BatchID }
func (b *BatchCommand) Description() string { return b.Label }

func (b *BatchCommand) Apply(prev *AircraftModel) (*AircraftModel, DiffSummary, error) {
	cur := prev
	var paths []string
	for _, op := range b.Ops {
		next, diff, err := op.Apply(cur)
		if err != nil {
			return nil, DiffSummary{}, err
		}
		cur = next
		paths = append(paths, diff.ChangedPaths...)
	}
	cur.ParentRev = prev.Revision
	if err := cur.Finalize(); err != nil {
		return nil, DiffSummary{}, err
	}
	return cur, DiffSummary{ChangedPaths: paths, HumanSummary: b.Label}, nil
}

func (b *BatchCommand) Inverse() Command {
	inv := make([]Command, len(b.Ops))
	for i, op := range b.Ops {
		inv[len(b.Ops)-1-i] = op.Inverse()
	}
	return &BatchCommand{
		BatchID: b.BatchID + ":inv",
		Label:   "Undo: " + b.Label,
		Ops:     inv,
	}
}

// FuncCommand is a convenient generic Command backed by forward/inverse mutator functions.
type FuncCommand struct {
	CmdID string
	Desc  string
	Paths []string
	DoFn  func(m *AircraftModel) error
	UndoFn func(m *AircraftModel) error
}

func (f *FuncCommand) ID() string          { return f.CmdID }
func (f *FuncCommand) Description() string { return f.Desc }

func (f *FuncCommand) Apply(prev *AircraftModel) (*AircraftModel, DiffSummary, error) {
	cp, err := prev.Clone()
	if err != nil {
		return nil, DiffSummary{}, err
	}
	if err := f.DoFn(cp); err != nil {
		return nil, DiffSummary{}, err
	}
	cp.ParentRev = prev.Revision
	if err := cp.Finalize(); err != nil {
		return nil, DiffSummary{}, err
	}
	return cp, DiffSummary{ChangedPaths: f.Paths, HumanSummary: f.Desc}, nil
}

func (f *FuncCommand) Inverse() Command {
	return &FuncCommand{
		CmdID:  f.CmdID + ":inv",
		Desc:   "Undo: " + f.Desc,
		Paths:  f.Paths,
		DoFn:   f.UndoFn,
		UndoFn: f.DoFn,
	}
}

// HistoryNode records one revision in a branching undo/redo DAG.
type HistoryNode struct {
	Rev      RevisionID
	Parent   RevisionID
	Model    *AircraftModel
	Command  Command
	Diff     DiffSummary
	Children []RevisionID
}

// Store holds the active immutable AircraftModel snapshot (lock-free reads) and
// a branching command-sourced undo/redo history (mutex-protected writes).
type Store struct {
	current   atomic.Pointer[AircraftModel]
	mu        sync.Mutex
	nodes     map[RevisionID]*HistoryNode
	redoStack []RevisionID
}

// NewStore initializes a Store from a root AircraftModel snapshot.
func NewStore(initial *AircraftModel) (*Store, error) {
	if initial == nil {
		return nil, errors.New("model: nil initial model")
	}
	cp, err := initial.Clone()
	if err != nil {
		return nil, err
	}
	if err := cp.Finalize(); err != nil {
		return nil, err
	}
	s := &Store{
		nodes: make(map[RevisionID]*HistoryNode),
	}
	s.nodes[cp.Revision] = &HistoryNode{
		Rev:   cp.Revision,
		Model: cp,
	}
	s.current.Store(cp)
	return s, nil
}

// Snapshot returns the current immutable AircraftModel without acquiring any lock.
func (s *Store) Snapshot() *AircraftModel {
	return s.current.Load()
}

// Commit applies cmd to the current snapshot, records a new HistoryNode, and atomically swaps current.
func (s *Store) Commit(cmd Command) (*AircraftModel, DiffSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.current.Load()
	next, diff, err := cmd.Apply(prev)
	if err != nil {
		return nil, DiffSummary{}, err
	}
	next.ParentRev = prev.Revision
	if err := next.Finalize(); err != nil {
		return nil, DiffSummary{}, err
	}

	node := &HistoryNode{
		Rev:     next.Revision,
		Parent:  prev.Revision,
		Model:   next,
		Command: cmd,
		Diff:    diff,
	}
	s.nodes[next.Revision] = node
	if parentNode, ok := s.nodes[prev.Revision]; ok {
		parentNode.Children = append(parentNode.Children, next.Revision)
	}
	s.redoStack = s.redoStack[:0]
	s.current.Store(next)
	return next, diff, nil
}

// Undo steps back to the parent revision of the current snapshot.
func (s *Store) Undo() (*AircraftModel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.current.Load()
	node, ok := s.nodes[cur.Revision]
	if !ok || node.Parent == "" {
		return cur, errors.New("model: nothing to undo")
	}
	parentNode, ok := s.nodes[node.Parent]
	if !ok {
		return cur, errors.New("model: parent revision missing")
	}
	s.redoStack = append(s.redoStack, cur.Revision)
	s.current.Store(parentNode.Model)
	return parentNode.Model, nil
}

// Redo restores the most recently undone revision.
func (s *Store) Redo() (*AircraftModel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.redoStack) == 0 {
		return s.current.Load(), errors.New("model: nothing to redo")
	}
	targetRev := s.redoStack[len(s.redoStack)-1]
	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	node, ok := s.nodes[targetRev]
	if !ok {
		return s.current.Load(), errors.New("model: redo revision missing")
	}
	s.current.Store(node.Model)
	return node.Model, nil
}

// Checkout switches the active snapshot to any existing revision in the branching DAG.
func (s *Store) Checkout(rev RevisionID) (*AircraftModel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.nodes[rev]
	if !ok {
		return nil, errors.New("model: unknown revision")
	}
	s.redoStack = s.redoStack[:0]
	s.current.Store(node.Model)
	return node.Model, nil
}
