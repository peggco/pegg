package home

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func TestHomeDrawsDismissibleNotices(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	p := New()
	p.SetNotices([]components.Notice{
		{ID: 1, Level: components.NoticeError, Text: "Request failed: connection reset — retrying in 10s"},
		{ID: 2, Level: components.NoticeWarning, Text: "Short warning"},
	})
	var dismissed uint64
	p.SetOnDismissNotice(func(id uint64) { dismissed = id })

	s := drawScreen(t, 100, 30)
	p.Draw(s, layout.Region{Left: 0, Top: 0, Width: 100, Height: 30}, true)
	text := screenText(s, 100, 30)
	for _, want := range []string{"Request failed: connection reset", "Short warning", "×"} {
		if !strings.Contains(text, want) {
			t.Fatalf("notice stack missing %q:\n%s", want, text)
		}
	}

	// Find the close button on the newest card and click it.
	x, y, ok := noticeClosePoint(s, text, 100, 30)
	if !ok || !p.HandleMouse(x, y, 100, 30, tcell.ButtonPrimary) {
		t.Fatalf("notice dismiss click at %d,%d was not handled", x, y)
	}
	if dismissed != 2 {
		t.Fatalf("dismissed notice = %d, want 2", dismissed)
	}
}

func noticeClosePoint(s tcell.Screen, text string, w, h int) (int, int, bool) {
	rows := strings.Split(text, "\n")
	for y := len(rows) - 1; y >= 0; y-- {
		for x := w - 1; x >= 0; x-- {
			r, _, _, _ := s.GetContent(x, y)
			if r == '×' {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}
