package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/styles"
)

func setupUsageCard(t *testing.T) *Chat {
	t.Helper()
	styles.RegisterDefaults()
	styles.Set("dark")
	prev := i18n.Current()
	if !i18n.Set("en") {
		t.Fatalf("failed to switch i18n to en")
	}
	t.Cleanup(func() { i18n.Set(prev) })
	return NewChat()
}

func usageCardItem() *ChatItem {
	return &ChatItem{
		Kind: ItemUsage,
		ID:   "usage",
		Usage: &UsageCard{
			Provider:       "anthropic",
			Model:          "claude-sonnet-4-5",
			InputTokens:    8100,
			OutputTokens:   4400,
			TotalTokens:    12500,
			Cost:           0.0123,
			ContextWindow:  200000,
			ContextPercent: 6.25,
		},
	}
}

func usageBarLine(lines []Line) (Line, bool) {
	for _, l := range lines {
		for _, c := range l {
			if c.R == '█' || c.R == '░' {
				return l, true
			}
		}
	}
	return nil, false
}

func usageRuneCount(l Line, r rune) int {
	n := 0
	for _, c := range l {
		if c.R == r {
			n++
		}
	}
	return n
}

func usageFindCell(t *testing.T, l Line, r rune) Cell {
	t.Helper()
	for _, c := range l {
		if c.R == r {
			return c
		}
	}
	t.Fatalf("rune %q not found in line %q", r, flattenLines([]Line{l}))
	return Cell{}
}

func TestUsageCardSnapshot(t *testing.T) {
	c := setupUsageCard(t)
	c.now = time.Second
	got := flattenLines(c.usageCardLines(usageCardItem(), 40))
	want := strings.Join([]string{
		"╭─ USAGE ─ anthropic/claude-sonnet-4-5 ╮",
		"│ Context          12.5K / 200.0K (6%) │",
		"│ ██░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░░ │",
		"├──────────────────────────────────────┤",
		"│ Input 8.1K · Output 4.4K             │",
		"│ Total 12.5K · Cost $0.0123           │",
		"╰──────────────────────────────────────╯",
	}, "\n")
	if got != want {
		t.Fatalf("unexpected usage card layout:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestUsageCardFitsEveryWidth(t *testing.T) {
	c := setupUsageCard(t)
	c.now = time.Second
	it := usageCardItem()

	for w := 12; w <= 120; w++ {
		lines := c.usageCardLines(it, w)
		if len(lines) == 0 {
			t.Fatalf("width %d: expected lines, got none", w)
		}
		for i, l := range lines {
			if lw := l.Width(); lw > w {
				t.Fatalf("width %d: line %d is %d cells wide: %q", w, i, lw, flattenLines([]Line{l}))
			}
		}
	}

	if lines := c.usageCardLines(it, 11); lines != nil {
		t.Fatalf("narrow widths should render nothing, got:\n%s", flattenLines(lines))
	}
}

func TestUsageCardOmitsBarWithoutWindow(t *testing.T) {
	c := setupUsageCard(t)
	c.now = time.Second
	it := usageCardItem()
	it.Usage.ContextWindow = 0
	it.Usage.ContextPercent = 0

	lines := c.usageCardLines(it, 40)
	out := flattenLines(lines)
	if strings.ContainsAny(out, "█░") {
		t.Fatalf("card without window should not draw a bar:\n%s", out)
	}
	if strings.Contains(out, " / ") {
		t.Fatalf("card without window should show used tokens only:\n%s", out)
	}
	if !strings.Contains(out, "12.5K") {
		t.Fatalf("card without window missing token count:\n%s", out)
	}
}

func TestUsageCardThresholdColors(t *testing.T) {
	c := setupUsageCard(t)
	c.now = time.Second
	th := styles.Current()
	cases := []struct {
		pct  float64
		want tcell.Color
	}{
		{60, th.Success},
		{75, th.Warning},
		{95, th.Error},
	}
	for _, tc := range cases {
		it := usageCardItem()
		it.Usage.ContextPercent = tc.pct
		lines := c.usageCardLines(it, 40)
		bar, ok := usageBarLine(lines)
		if !ok {
			t.Fatalf("pct %.0f: bar line missing:\n%s", tc.pct, flattenLines(lines))
		}
		found := false
		for _, cell := range bar {
			if cell.R == '█' {
				if got := styleFG(cell.S); got != tc.want {
					t.Fatalf("pct %.0f: fill color = %v, want %v", tc.pct, got, tc.want)
				}
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("pct %.0f: bar has no filled cells:\n%s", tc.pct, flattenLines(lines))
		}
	}
}

func TestUsageCardAnimatesBarAndFade(t *testing.T) {
	c := setupUsageCard(t)
	th := styles.Current()
	it := usageCardItem()
	it.Usage.ContextPercent = 60
	it.Usage.AnimationStart = 0

	c.now = 0
	lines := c.usageCardLines(it, 40)
	if got := styleFG(usageFindCell(t, lines[0], 'U').S); got != th.Background {
		t.Fatalf("initial header color = %v, want background %v", got, th.Background)
	}
	bar, ok := usageBarLine(lines)
	if !ok {
		t.Fatalf("bar line missing:\n%s", flattenLines(lines))
	}
	if got := usageRuneCount(bar, '█'); got != 0 {
		t.Fatalf("initial filled cells = %d, want 0", got)
	}
	if got := usageRuneCount(bar, '░'); got != 36 {
		t.Fatalf("initial track cells = %d, want 36", got)
	}

	c.now = 300 * time.Millisecond
	lines = c.usageCardLines(it, 40)
	if got := styleFG(usageFindCell(t, lines[0], 'U').S); got != th.Accent {
		t.Fatalf("faded header color = %v, want accent %v", got, th.Accent)
	}
	bar, ok = usageBarLine(lines)
	if !ok {
		t.Fatalf("bar line missing while animating:\n%s", flattenLines(lines))
	}
	if got := usageRuneCount(bar, '█'); got != 19 {
		t.Fatalf("mid-animation filled cells = %d, want 19", got)
	}

	c.now = 600 * time.Millisecond
	lines = c.usageCardLines(it, 40)
	bar, ok = usageBarLine(lines)
	if !ok {
		t.Fatalf("bar line missing at end:\n%s", flattenLines(lines))
	}
	if got := usageRuneCount(bar, '█'); got != 22 {
		t.Fatalf("final filled cells = %d, want 22", got)
	}
}

func TestUsageCardLiveAndAnimate(t *testing.T) {
	c := setupUsageCard(t)
	it := usageCardItem()
	it.Usage.AnimationStart = 0
	c.AppendItem(it)

	if !c.isLiveItem(it) {
		t.Fatal("usage card should start live")
	}
	c.rebuildFlat(80)
	if !c.hasLiveItems() {
		t.Fatal("chat should report live usage item")
	}

	now := time.Now()
	if c.Animate(now) {
		t.Fatal("first Animate call should establish the baseline")
	}
	cur := now.Add(16 * time.Millisecond)
	if !c.Animate(cur) {
		t.Fatal("usage card should animate on the next high-fps frame")
	}
	if !c.dirty {
		t.Fatal("Animate should dirty the chat")
	}
	for i := 0; i < 10; i++ {
		cur = cur.Add(100 * time.Millisecond)
		c.Animate(cur)
	}
	if c.isLiveItem(it) {
		t.Fatalf("usage card still live after %s", c.now)
	}
	c.rebuildFlat(80)
	if c.hasLiveItems() {
		t.Fatal("chat should have no live items after animation")
	}
	if c.cache[0] == nil {
		t.Fatal("final usage card should be cached")
	}
	if c.Animate(cur.Add(100 * time.Millisecond)) {
		t.Fatal("finished usage card should not animate")
	}

	c.StartUsageAnimation(it)
	if it.Usage.AnimationStart != c.now {
		t.Fatalf("AnimationStart = %s, want %s", it.Usage.AnimationStart, c.now)
	}
	if c.hasLiveValid {
		t.Fatal("StartUsageAnimation should invalidate live cache")
	}
	if !c.isLiveItem(it) {
		t.Fatal("StartUsageAnimation should restart the animation")
	}
}

func TestUsageCardWithPeggLimits(t *testing.T) {
	c := setupUsageCard(t)
	c.now = time.Second
	it := usageCardItem()
	it.Usage.Limits = []UsageLimitWindow{
		{Window: "5h", Percent: 50},
		{Window: "1w", Percent: 12.5},
		{Window: "1m", Percent: 80},
	}

	out := flattenLines(c.usageCardLines(it, 40))
	for _, want := range []string{
		"│ 5h                               50% │",
		"│ Weekly                         12.5% │",
		"│ Monthly                          80% │",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("usage card missing %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "█") + strings.Count(out, "░"); got != 36*4 {
		t.Fatalf("bar cells = %d, want context + 3 limit bars (%d)", got, 36*4)
	}
}

func TestUsageCardPeggLimitsFitEveryWidth(t *testing.T) {
	c := setupUsageCard(t)
	c.now = time.Second
	it := usageCardItem()
	it.Usage.Limits = []UsageLimitWindow{
		{Window: "5h", Percent: 50},
		{Window: "1w", Percent: 12.5},
		{Window: "1m", Percent: 80},
	}
	for w := 12; w <= 120; w++ {
		lines := c.usageCardLines(it, w)
		for i, l := range lines {
			if lw := l.Width(); lw > w {
				t.Fatalf("width %d: line %d is %d cells wide: %q", w, i, lw, flattenLines([]Line{l}))
			}
		}
	}
}

func TestUsageCardPeggLimitThresholdColors(t *testing.T) {
	c := setupUsageCard(t)
	c.now = time.Second
	th := styles.Current()
	cases := []struct {
		pct  float64
		want tcell.Color
	}{
		{60, th.Success},
		{75, th.Warning},
		{95, th.Error},
	}
	for _, tc := range cases {
		it := usageCardItem()
		it.Usage.ContextWindow = 0
		it.Usage.ContextPercent = 0
		it.Usage.Limits = []UsageLimitWindow{{Window: "5h", Percent: tc.pct}}
		lines := c.usageCardLines(it, 40)
		bar, ok := usageBarLine(lines)
		if !ok {
			t.Fatalf("pct %.0f: limit bar missing:\n%s", tc.pct, flattenLines(lines))
		}
		found := false
		for _, cell := range bar {
			if cell.R == '█' {
				if got := styleFG(cell.S); got != tc.want {
					t.Fatalf("pct %.0f: limit fill color = %v, want %v", tc.pct, got, tc.want)
				}
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("pct %.0f: limit bar has no filled cells:\n%s", tc.pct, flattenLines(lines))
		}
	}
}
