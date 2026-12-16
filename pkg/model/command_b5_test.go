package model

import (
	"fmt"
	"strings"
	"testing"
)

func TestStoreHistoryCap128(t *testing.T) {
	base := &AircraftModel{
		Schema: SchemaAircraft,
		Meta:   AircraftMetadata{ID: "cap-test", Name: "Cap Test 0"},
	}
	store, err := NewStore(base)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	const totalCommits = 160
	for i := 1; i <= totalCommits; i++ {
		idx := i
		cmd := &FuncCommand{
			CmdID: fmt.Sprintf("rename-%d", idx),
			Desc:  fmt.Sprintf("Rename %d", idx),
			DoFn: func(m *AircraftModel) error {
				m.Meta.Name = fmt.Sprintf("Cap Test %d", idx)
				return nil
			},
			UndoFn: func(m *AircraftModel) error {
				m.Meta.Name = fmt.Sprintf("Cap Test %d", idx-1)
				return nil
			},
		}
		if _, _, err := store.Commit(cmd); err != nil {
			t.Fatalf("Commit %d: %v", idx, err)
		}
	}

	if got := store.HistoryLen(); got != MaxHistorySteps {
		t.Fatalf("HistoryLen = %d, want %d", got, MaxHistorySteps)
	}
	if snap := store.Snapshot(); snap.Meta.Name != fmt.Sprintf("Cap Test %d", totalCommits) {
		t.Fatalf("active snapshot name = %q, want Cap Test %d", snap.Meta.Name, totalCommits)
	}

	// Undo must walk back cleanly through all retained nodes and stop with "nothing to undo"
	// (never "parent revision missing").
	undoCount := 0
	for {
		_, err := store.Undo()
		if err != nil {
			if !strings.Contains(err.Error(), "nothing to undo") {
				t.Fatalf("unexpected undo stop error after %d steps: %v", undoCount, err)
			}
			break
		}
		undoCount++
	}
	if undoCount != MaxHistorySteps-1 {
		t.Fatalf("undoCount = %d, want %d", undoCount, MaxHistorySteps-1)
	}

	// Redo all the way back to the latest revision.
	for i := 0; i < undoCount; i++ {
		if _, err := store.Redo(); err != nil {
			t.Fatalf("Redo step %d: %v", i, err)
		}
	}
	if snap := store.Snapshot(); snap.Meta.Name != fmt.Sprintf("Cap Test %d", totalCommits) {
		t.Fatalf("after redo snapshot name = %q, want Cap Test %d", snap.Meta.Name, totalCommits)
	}
}
