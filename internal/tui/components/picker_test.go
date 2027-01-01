package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func TestPickerFilter(t *testing.T) {
	p := NewPicker("test")
	p.SetAll([]ListItem{
		{Label: "go-development", Detail: "write Go code"},
		{Label: "websearch", Detail: "search the web"},
		{Label: "testing", Detail: "run tests"},
	})
	p.Update("go")
	if p.Count() != 1 {
		t.Fatalf("Count = %d, want 1", p.Count())
	}
	it, ok := p.Selected()
	if !ok || it.Label != "go-development" {
		t.Errorf("selected = %+v, want go-development", it)
	}
	p.Update("")
	if p.Count() != 3 {
		t.Errorf("Count after empty query = %d, want 3", p.Count())
	}
}

func TestPickerNavigation(t *testing.T) {
	p := NewPicker("test")
	p.SetAll([]ListItem{
		{Label: "a"},
		{Label: "b"},
		{Label: "c"},
	})
	p.Update("")
	p.HandleKey(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	if it, _ := p.Selected(); it.Label != "b" {
		t.Errorf("after down selected = %q, want b", it.Label)
	}
	p.HandleKey(tcell.NewEventKey(tcell.KeyUp, 0, 0))
	if it, _ := p.Selected(); it.Label != "a" {
		t.Errorf("after up selected = %q, want a", it.Label)
	}
}

func TestPickerEmptyResult(t *testing.T) {
	p := NewPicker("test")
	p.SetAll([]ListItem{{Label: "go-development"}})
	p.Update("zzz")
	if p.Count() != 0 {
		t.Errorf("Count = %d, want 0", p.Count())
	}
	if _, ok := p.Selected(); ok {
		t.Error("no selection when empty")
	}
}

func pickerScreenRow(cells []tcell.SimCell, width, y int) string {
	var b strings.Builder
	base := y * width
	for x := 0; x < width; x++ {
		cell := cells[base+x]
		if len(cell.Runes) > 0 {
			b.WriteRune(cell.Runes[0])
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func TestPickerDetailRendersInlineAfterLabel(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	th := styles.Current()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(80, 12)

	p := NewPicker("commands")
	p.SetAll([]ListItem{
		{Label: "usage", Detail: "Show token usage and context for the current session"},
		{Label: "copy", Detail: "Copy the last assistant outputs to the clipboard"},
	})
	p.Draw(screen, layout.Region{Left: 0, Top: 0, Width: 80, Height: 12})
	screen.Show()

	cells, width, _ := screen.GetContents()
	first := pickerScreenRow(cells, width, 2)
	if !strings.Contains(first, "> usage  Show token usage and context for the current session") {
		t.Fatalf("selected row = %q, want detail inline after label", first)
	}
	second := pickerScreenRow(cells, width, 3)
	if !strings.Contains(second, "  copy  Copy the last assistant outputs to the clipboard") {
		t.Fatalf("second row = %q, want detail inline after label", second)
	}

	detailX := 2 + strings.Index(first, "Show")
	fg, bg, _ := cells[2*width+detailX].Style.Decompose()
	if fg != th.TextDim || bg != th.Selection {
		t.Fatalf("selected detail colors = (%v,%v), want (%v,%v)", fg, bg, th.TextDim, th.Selection)
	}
	detailX = 2 + strings.Index(second, "Copy")
	fg, bg, _ = cells[3*width+detailX].Style.Decompose()
	if fg != th.TextDim || bg != th.InputBg {
		t.Fatalf("unselected detail colors = (%v,%v), want (%v,%v)", fg, bg, th.TextDim, th.InputBg)
	}
}

func TestPickerLongLabelReservesDetailRoom(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(32, 8)

	p := NewPicker("commands")
	p.SetAll([]ListItem{{Label: "very-long-command-name-that-fills-row", Detail: "Shows a helpful description"}})
	p.Draw(screen, layout.Region{Left: 0, Top: 0, Width: 32, Height: 8})
	screen.Show()

	cells, width, _ := screen.GetContents()
	row := pickerScreenRow(cells, width, 2)
	if strings.Contains(row, "very-long-command-name-that-fills-row") {
		t.Fatalf("label should be truncated to leave room for detail: %q", row)
	}
	if !strings.Contains(row, "  Shows") {
		t.Fatalf("detail should start right after truncated label: %q", row)
	}
	if len([]rune(row)) > width {
		t.Fatalf("row overflows width: %q", row)
	}
}
