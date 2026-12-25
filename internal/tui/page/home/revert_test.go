package home

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func TestHomeDrawsRevertPanelAboveComposer(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	p := New()
	p.SetRevertFiles([]components.RevertFile{
		{Path: "main.go", Additions: 3, Deletions: 1},
		{Path: "old.txt", Deletions: 2},
	})
	undo := false
	p.SetOnUndoRevert(func() { undo = true })

	s := drawScreen(t, 100, 30)
	p.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 30}, true)
	text := screenText(s, 100, 30)
	for _, want := range []string{"Reverted changes", "main.go", "+3", "-1", "old.txt", "-2", "[undo revert]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("revert panel missing %q:\n%s", want, text)
		}
	}
	rows := strings.Split(text, "\n")
	panelRow, inputRow := -1, -1
	for i, row := range rows {
		if strings.Contains(row, "Reverted changes") {
			panelRow = i
		}
		if strings.Contains(row, "┌") {
			inputRow = i
		}
	}
	if panelRow < 0 || inputRow < 0 || panelRow >= inputRow {
		t.Fatalf("revert panel row=%d, input row=%d\n%s", panelRow, inputRow, text)
	}

	// Click the undo button rendered at the top-right of the panel.
	x, y, ok := revertUndoPoint(t, p, 100, 30)
	if !ok || !p.HandleMouse(x, y, 100, 30, tcell.ButtonPrimary) {
		t.Fatalf("undo click at %d,%d was not handled", x, y)
	}
	if !undo {
		t.Fatal("undo callback was not invoked")
	}
}

func revertUndoPoint(t *testing.T, p *Page, w, h int) (int, int, bool) {
	t.Helper()
	_, _, revertRegion, _, _ := p.composerRegions(layout.Region{Left: 0, Top: 0, Width: w, Height: h})
	s := drawScreen(t, w, h)
	p.Draw(s, layout.Region{Left: 0, Top: 0, Width: w, Height: h}, true)
	y := revertRegion.Top + 1
	for x := revertRegion.Left; x < revertRegion.Right(); x++ {
		for i := 0; i < len("[undo revert]"); i++ {
			r, _, _, _ := s.GetContent(x+i, y)
			if string(r) != string("[undo revert]"[i]) {
				break
			}
			if i == len("[undo revert]")-1 {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}
