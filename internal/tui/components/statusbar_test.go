package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

func drawStatusBar(t *testing.T, sb *StatusBar) (string, []tcell.Style) {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(80, 1)
	sb.Draw(s, layout.Region{Left: 0, Top: 0, Width: 80, Height: 1}, false)
	var b strings.Builder
	stylesOut := make([]tcell.Style, 0, 80)
	for x := 0; x < 80; x++ {
		r, _, st, _ := s.GetContent(x, 0)
		if r == 0 {
			r = ' '
		}
		b.WriteRune(r)
		stylesOut = append(stylesOut, st)
	}
	return b.String(), stylesOut
}

func TestStatusBarRunningUsesAnimatedLoader(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	sb := NewStatusBar()
	sb.SetRunning(true)
	now := time.Now()
	if sb.Animate(now) {
		t.Fatal("first Animate call should establish the baseline")
	}
	if !sb.Animate(now.Add(16 * time.Millisecond)) {
		t.Fatal("running status bar should animate on every high-fps frame")
	}
	out, _ := drawStatusBar(t, sb)
	if strings.Contains(out, "●") {
		t.Fatalf("status bar should no longer draw a dot:\n%s", out)
	}
	runes := []rune(out)
	seg := string(runes[1:8])
	for _, r := range seg {
		if !strings.ContainsRune("·▪■▊", r) {
			t.Fatalf("loader cell %q is not a valid morph glyph (segment %q)", r, seg)
		}
	}
	if !strings.Contains(seg, "·") || !strings.Contains(seg, "▊") {
		t.Fatalf("loader should mix dots, squares and blocks, got %q", seg)
	}

	sb.now += 425 * time.Millisecond
	out2, _ := drawStatusBar(t, sb)
	seg2 := string([]rune(out2)[1:8])
	if seg2 == seg {
		t.Fatalf("loader waveform did not move: %q -> %q", seg, seg2)
	}
}

func TestStatusBarShowsActiveWorkAndClicks(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	sb := NewStatusBar()
	sb.SetActiveWork(2, 1)
	now := time.Now()
	if sb.Animate(now) {
		t.Fatal("first Animate call should establish the baseline")
	}
	if !sb.Animate(now.Add(16 * time.Millisecond)) {
		t.Fatal("active work should animate shimmer even when the main agent is idle")
	}
	out, _ := drawStatusBar(t, sb)
	if !strings.Contains(out, "1 subagent · 2 shells") {
		t.Fatalf("status bar missing active work text:\n%s", out)
	}
	if !sb.activeVisible {
		t.Fatal("active work region should be visible")
	}
	clicked := false
	sb.SetOnActiveClick(func() { clicked = true })
	if !sb.HandleClick(sb.activeX0, sb.activeY) {
		t.Fatal("clicking active work text should be handled")
	}
	if !clicked {
		t.Fatal("active work click callback was not invoked")
	}

	sb.SetActiveWork(0, 0)
	out, _ = drawStatusBar(t, sb)
	if strings.Contains(out, "shell") || sb.activeVisible {
		t.Fatalf("zero active work should be hidden:\n%s", out)
	}
}

func TestStatusBarIdleBarsAreMuted(t *testing.T) {
	styles.RegisterDefaults()
	styles.Set("dark")
	sb := NewStatusBar()
	now := time.Now()
	if sb.Animate(now) || sb.Animate(now.Add(16*time.Millisecond)) {
		t.Fatal("idle status bar should not animate")
	}
	out, cellStyles := drawStatusBar(t, sb)
	if !strings.Contains(out, "·······") {
		t.Fatalf("status bar should draw 7 idle dots:\n%s", out)
	}
	th := styles.Current()
	fg, _, _ := cellStyles[1].Decompose()
	if fg != th.Muted {
		t.Fatalf("idle bar color = %v, want muted %v", fg, th.Muted)
	}
}
