package tui

import (
	"reflect"
	"testing"

	"github.com/peggco/pegg/internal/changejournal"
	"github.com/peggco/pegg/internal/tui/components"
)

func TestRevertFilesMergesDuplicatePaths(t *testing.T) {
	res := changejournal.Result{Files: []changejournal.Change{
		{Path: "a.go", Status: changejournal.StatusRestored, Additions: 3, Deletions: 4},
		{Path: "b.go", Status: changejournal.StatusDeleted, Deletions: 2},
		{Path: "a.go", Status: changejournal.StatusRestored, Additions: 1, Deletions: 2},
		{Path: "a.go", Status: changejournal.StatusConflict, Additions: 99, Deletions: 99},
		{Path: "a.go", Status: changejournal.StatusAlreadyReverted, Additions: 50},
	}}
	got := revertFiles(res)
	want := []components.RevertFile{
		{Path: "a.go", Additions: 4, Deletions: 6},
		{Path: "b.go", Deletions: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("revertFiles = %+v, want %+v", got, want)
	}
}
