package components

import (
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

const maxVisibleQueueItems = 3

type QueueStripItem struct {
	ID          string
	Text        string
	Attachments int
}

type queueHit struct {
	id     string
	region layout.Region
}

type QueueStrip struct {
	items []QueueStripItem
	hits  []queueHit
}

func (q *QueueStrip) SetItems(items []QueueStripItem) {
	q.items = append(q.items[:0], items...)
}

func (q *QueueStrip) Count() int { return len(q.items) }

func (q *QueueStrip) RequiredHeight() int {
	if len(q.items) == 0 {
		return 0
	}
	shown := len(q.items)
	if shown > maxVisibleQueueItems {
		shown = maxVisibleQueueItems
	}
	height := 3 + shown
	if len(q.items) > maxVisibleQueueItems {
		height++
	}
	return height
}

func queueItemLabel(it QueueStripItem) string {
	text := strings.TrimSpace(strings.ReplaceAll(it.Text, "\n", " "))
	if text == "" {
		text = i18n.T("queue.attachment")
	}
	if it.Attachments == 1 {
		text += " " + i18n.T("queue.file")
	} else if it.Attachments > 1 {
		text += " " + i18n.Tf("queue.files", it.Attachments)
	}
	return text
}

func (q *QueueStrip) Draw(s tcell.Screen, region layout.Region) {
	q.hits = q.hits[:0]
	if len(q.items) == 0 || region.Width < 10 || region.Height < 3 {
		return
	}
	th := styles.Current()
	bg := th.Base().Foreground(th.Foreground).Background(th.Surface)
	border := th.Base().Foreground(th.Border).Background(th.Surface)
	dim := th.Base().Foreground(th.Muted).Background(th.Surface)
	titleStyle := bg.Bold(true)
	idxStyle := th.Base().Foreground(th.Accent).Background(th.Surface).Bold(true)

	FillRegion(s, region, ' ', bg)
	DrawBox(s, region, border)

	innerLeft := region.Left + 2
	innerRight := region.Right() - 2
	innerW := innerRight - innerLeft
	if innerW <= 0 {
		return
	}
	headerY := region.Top + 1

	title := i18n.Tf("queue.title", len(q.items))
	DrawLine(s, innerLeft, headerY, TruncateLine(LineFromSegments([]Segment{{Text: title, Style: titleStyle}}, innerW), innerW))
	hint := i18n.T("queue.hint")
	hintW := DisplayWidth(hint)
	if hintW > 0 && hintW+2 < innerW {
		DrawLine(s, innerRight-hintW+1, headerY, LineFromSegments([]Segment{{Text: hint, Style: dim}}, hintW))
	}

	shown := len(q.items)
	if shown > maxVisibleQueueItems {
		shown = maxVisibleQueueItems
	}
	for i := 0; i < shown; i++ {
		it := q.items[i]
		y := headerY + 1 + i
		idx := i18n.Tf("queue.index", i+1) + " "
		segs := []Segment{
			{Text: idx, Style: idxStyle},
			{Text: queueItemLabel(it), Style: bg},
		}
		DrawLine(s, innerLeft, y, TruncateLine(LineFromSegments(segs, innerW), innerW))
		q.hits = append(q.hits, queueHit{
			id:     it.ID,
			region: layout.Region{Left: innerLeft, Top: y, Width: innerW, Height: 1},
		})
	}
	if len(q.items) > maxVisibleQueueItems {
		more := i18n.Tf("queue.more", len(q.items)-maxVisibleQueueItems)
		y := headerY + 1 + shown
		DrawLine(s, innerLeft, y, LineFromSegments([]Segment{{Text: more, Style: dim}}, innerW))
	}
}

func (q *QueueStrip) HandleClick(x, y int) (string, bool) {
	for _, h := range q.hits {
		r := h.region
		if x >= r.Left && x < r.Right() && y >= r.Top && y < r.Bottom() {
			return h.id, true
		}
	}
	return "", false
}
