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

func (b *BatchCommand) ID() string {
	if b == nil {
		return ""
	}
	return b.BatchID
}

func (b *BatchCommand) Description() string {
	if b == nil {
		return ""
	}
	return b.Label
}

func (b *BatchCommand) Apply(prev *AircraftModel) (*AircraftModel, DiffSummary, error) {
	if b == nil {
		return nil, DiffSummary{}, errors.New("model: nil BatchCommand")
	}
	if prev == nil {
		return nil, DiffSummary{}, errors.New("model: nil AircraftModel")
	}
	cur := prev
	var paths []string
	for _, op := range b.Ops {
		if op == nil {
			return nil, DiffSummary{}, errors.New("model: nil Command in BatchCommand")
		}
		next, diff, err := op.Apply(cur)
		if err != nil {
			return nil, DiffSummary{}, err
		}
		if next == nil {
			return nil, DiffSummary{}, errors.New("model: Command returned nil AircraftModel")
		}
		cur = next
		paths = append(paths, diff.ChangedPaths...)
	}
	if cur == prev {
		cp, err := prev.Clone()
		if err != nil {
			return nil, DiffSummary{}, err
		}
		cur = cp
	}
	cur.ParentRev = prev.Revision
	if err := cur.Finalize(); err != nil {
		return nil, DiffSummary{}, err
	}
	return cur, DiffSummary{ChangedPaths: paths, HumanSummary: b.Label}, nil
}

func (b *BatchCommand) Inverse() Command {
	if b == nil {
		return nil
	}
	inv := make([]Command, 0, len(b.Ops))
	for i := len(b.Ops) - 1; i >= 0; i-- {
		if b.Ops[i] != nil {
			inv = append(inv, b.Ops[i].Inverse())
		}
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

func (f *FuncCommand) ID() string {
	if f == nil {
		return ""
	}
	return f.CmdID
}

func (f *FuncCommand) Description() string {
	if f == nil {
		return ""
	}
	return f.Desc
}

func (f *FuncCommand) Apply(prev *AircraftModel) (*AircraftModel, DiffSummary, error) {
	if f == nil || f.DoFn == nil {
		return nil, DiffSummary{}, errors.New("model: nil FuncCommand or DoFn")
	}
	if prev == nil {
		return nil, DiffSummary{}, errors.New("model: nil AircraftModel")
	}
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
	var paths []string
	if len(f.Paths) > 0 {
		paths = make([]string, len(f.Paths))
		copy(paths, f.Paths)
	}
	return cp, DiffSummary{ChangedPaths: paths, HumanSummary: f.Desc}, nil
}

func (f *FuncCommand) Inverse() Command {
	if f == nil {
		return nil
	}
	var paths []string
	if len(f.Paths) > 0 {
		paths = make([]string, len(f.Paths))
		copy(paths, f.Paths)
	}
	return &FuncCommand{
		CmdID:  f.CmdID + ":inv",
		Desc:   "Undo: " + f.Desc,
		Paths:  paths,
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

// MaxHistorySteps is the hard default cap on retained revisions in Store.
const MaxHistorySteps = 128

// Store holds the active immutable AircraftModel snapshot (lock-free reads) and
// a branching command-sourced undo/redo history (mutex-protected writes).
type Store struct {
	current    atomic.Pointer[AircraftModel]
	mu         sync.Mutex
	nodes      map[RevisionID]*HistoryNode
	order      []RevisionID
	redoStack  []RevisionID
	maxHistory int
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
		nodes:      make(map[RevisionID]*HistoryNode),
		order:      []RevisionID{cp.Revision},
		maxHistory: MaxHistorySteps,
	}
	s.nodes[cp.Revision] = &HistoryNode{
		Rev:   cp.Revision,
		Model: cp,
	}
	s.current.Store(cp)
	return s, nil
}

// Reset atomically replaces the store's active model and clears its history DAG
// in-place under lock, keeping concurrent lock-free Snapshot() callers race-free.
// All prior undo/redo history nodes are discarded cleanly.
func (s *Store) Reset(initial *AircraftModel) error {
	if s == nil {
		return errors.New("model: cannot reset nil Store")
	}
	if initial == nil {
		return errors.New("model: cannot reset with nil initial model")
	}
	cp, err := initial.Clone()
	if err != nil {
		return err
	}
	if err := cp.Finalize(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.maxHistory <= 0 {
		s.maxHistory = MaxHistorySteps
	}
	s.nodes = map[RevisionID]*HistoryNode{
		cp.Revision: {
			Rev:   cp.Revision,
			Model: cp,
		},
	}
	s.order = []RevisionID{cp.Revision}
	s.redoStack = s.redoStack[:0]
	s.current.Store(cp)
	s.mu.Unlock()
	return nil
}

// SetMaxHistory overrides the maximum retained history nodes (clamped to [1, MaxHistorySteps]).
func (s *Store) SetMaxHistory(n int) {
	if s == nil {
		return
	}
	if n < 1 {
		n = 1
	} else if n > MaxHistorySteps {
		n = MaxHistorySteps
	}
	s.mu.Lock()
	s.maxHistory = n
	if cur := s.current.Load(); cur != nil {
		s.pruneHistoryLocked(cur.Revision)
	}
	s.mu.Unlock()
}

// HistoryLen returns the number of revision nodes currently retained in Store.
func (s *Store) HistoryLen() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	n := len(s.nodes)
	s.mu.Unlock()
	return n
}

func (s *Store) pruneHistoryLocked(activeRev RevisionID) {
	limit := s.maxHistory
	if limit <= 0 {
		limit = MaxHistorySteps
	}
	if len(s.nodes) <= limit {
		return
	}
	protected := make(map[RevisionID]bool, len(s.redoStack)+1)
	if activeRev != "" {
		protected[activeRev] = true
	}
	for _, r := range s.redoStack {
		protected[r] = true
	}
	for len(s.nodes) > limit && len(s.order) > 0 {
		victimIdx := -1
		for i, rev := range s.order {
			if !protected[rev] {
				victimIdx = i
				break
			}
		}
		if victimIdx < 0 {
			break
		}
		victimRev := s.order[victimIdx]
		s.order = append(s.order[:victimIdx], s.order[victimIdx+1:]...)
		victim, ok := s.nodes[victimRev]
		if !ok {
			continue
		}
		delete(s.nodes, victimRev)
		for _, childRev := range victim.Children {
			if child, exists := s.nodes[childRev]; exists && child.Parent == victimRev {
				child.Parent = ""
			}
		}
		if parent, exists := s.nodes[victim.Parent]; exists {
			filtered := parent.Children[:0]
			for _, cr := range parent.Children {
				if cr != victimRev {
					filtered = append(filtered, cr)
				}
			}
			parent.Children = filtered
		}
	}
}

// Snapshot returns the current immutable AircraftModel without acquiring any lock.
func (s *Store) Snapshot() *AircraftModel {
	if s == nil {
		return nil
	}
	return s.current.Load()
}

// Commit applies cmd to the current snapshot, records a new HistoryNode, and atomically swaps current.
func (s *Store) Commit(cmd Command) (*AircraftModel, DiffSummary, error) {
	if s == nil {
		return nil, DiffSummary{}, errors.New("model: nil Store")
	}
	if cmd == nil {
		return nil, DiffSummary{}, errors.New("model: nil Command")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.current.Load()
	if prev == nil {
		return nil, DiffSummary{}, errors.New("model: uninitialized Store")
	}
	next, diff, err := cmd.Apply(prev)
	if err != nil {
		return nil, DiffSummary{}, err
	}
	if next == nil {
		return nil, DiffSummary{}, errors.New("model: Command returned nil AircraftModel")
	}
	if next == prev {
		cp, err := prev.Clone()
		if err != nil {
			return nil, DiffSummary{}, err
		}
		next = cp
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
	// Move or append next.Revision to the most-recent end of s.order.
	for i, r := range s.order {
		if r == next.Revision {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	s.order = append(s.order, next.Revision)
	s.redoStack = s.redoStack[:0]
	s.pruneHistoryLocked(next.Revision)
	s.current.Store(next)
	return next, diff, nil
}

// Undo steps back to the parent revision of the current snapshot.
func (s *Store) Undo() (*AircraftModel, error) {
	if s == nil {
		return nil, errors.New("model: nil Store")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.current.Load()
	if cur == nil {
		return nil, errors.New("model: nothing to undo")
	}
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
	if s == nil {
		return nil, errors.New("model: nil Store")
	}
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
	if s == nil {
		return nil, errors.New("model: nil Store")
	}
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
