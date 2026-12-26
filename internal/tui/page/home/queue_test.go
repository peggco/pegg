package home

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func TestHomeDrawsQueueStripAboveComposer(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	p := New()
	p.SetQueue([]components.QueueStripItem{
		{ID: "q1", Text: "second message", Attachments: 1},
		{ID: "q2", Text: "third message"},
	})
	selected := ""
	p.SetOnQueueSelect(func(id string) { selected = id })

	s := drawScreen(t, 100, 30)
	p.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 30}, true)
	text := screenText(s, 100, 30)
	for _, want := range []string{"Queued (2)", "second message", "third message", "Alt+Q"} {
		if !strings.Contains(text, want) {
			t.Fatalf("queue strip missing %q:\n%s", want, text)
		}
	}
	rows := strings.Split(text, "\n")
	queueRow := -1
	for i, row := range rows {
		if strings.Contains(row, "Queued (2)") {
			queueRow = i
			break
		}
	}
	inputRegion, _, _, queueRegion, _, _ := p.composerRegions(layout.Region{Left: 0, Top: 0, Width: 100, Height: 30})
	if queueRow < 0 || queueRegion.Height == 0 || queueRegion.Bottom() >= inputRegion.Top {
		t.Fatalf("queue row=%d, queueRegion=%+v, inputRegion=%+v\n%s", queueRow, queueRegion, inputRegion, text)
	}

	if !p.HandleMouse(queueRegion.Left+3, queueRegion.Top+2, 100, 30, tcell.ButtonPrimary) {
		t.Fatal("queue row click was not handled")
	}
	if selected != "q1" {
		t.Fatalf("selected = %q, want q1", selected)
	}
}
