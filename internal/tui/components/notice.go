package components

import (
	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

// NoticeLevel controls the visual weight and title of a transient notice.
type NoticeLevel int

const (
	NoticeInfo NoticeLevel = iota
	NoticeWarning
	NoticeError
)

// Notice is one transient UI notification.
type Notice struct {
	ID    uint64
	Level NoticeLevel
	Text  string
}

type noticeHit struct {
	id    uint64
	card  layout.Region
	close layout.Region
}

// NoticeStack renders transient notifications over the lower chat area and
// tracks their close buttons for mouse input.
type NoticeStack struct {
	hits []noticeHit
}

func (ns *NoticeStack) Draw(s tcell.Screen, area layout.Region, notices []Notice) {
	ns.hits = ns.hits[:0]
	if len(notices) == 0 || area.Width < 16 || area.Height < 3 {
		return
	}
	th := styles.Current()
	maxW := area.Width - 4
	if maxW > 96 {
		maxW = 96
	}
	if maxW < 12 {
		maxW = area.Width
	}
	cardX := area.Left + (area.Width-maxW)/2
	bottom := area.Bottom()
	shown := 0
	for i := len(notices) - 1; i >= 0 && shown < 2; i-- {
		notice := notices[i]
		levelColor := th.Accent
		icon := "i"
		switch notice.Level {
		case NoticeWarning:
			levelColor = th.Warning
			icon = "!"
		case NoticeError:
			levelColor = th.Error
			icon = "✖"
		}
		textStyle := th.Base().Foreground(th.Foreground).Background(th.Surface)
		textW := maxW - 8
		if textW < 4 {
			textW = 4
		}
		lines := WrapText(notice.Text, textStyle, textW)
		if len(lines) == 0 {
			lines = []Line{{}}
		}
		if len(lines) > 4 {
			lines = lines[:4]
		}
		cardH := len(lines) + 2
		if cardH > area.Height || bottom-cardH < area.Top {
			break
		}
		top := bottom - cardH
		card := layout.Region{Left: cardX, Top: top, Width: maxW, Height: cardH}
		borderStyle := th.Base().Foreground(levelColor).Background(th.Surface)
		FillRegion(s, card, ' ', textStyle)
		DrawBox(s, card, borderStyle)

		iconStyle := th.Base().Foreground(levelColor).Background(th.Surface).Bold(true)
		iconLine := LineFromSegments([]Segment{{Text: icon, Style: iconStyle}}, 2)
		DrawLine(s, card.Left+2, top+1, iconLine)
		for j, ln := range lines {
			DrawLineBounded(s, card.Left+4, top+1+j, card.Right()-3, ln)
		}
		closeX := card.Right() - 3
		closeY := top + 1
		closeStyle := th.Base().Foreground(th.Muted).Background(th.Surface).Bold(true)
		s.SetContent(closeX, closeY, '×', nil, closeStyle)
		ns.hits = append(ns.hits, noticeHit{
			id:    notice.ID,
			card:  card,
			close: layout.Region{Left: closeX - 1, Top: closeY, Width: 3, Height: 1},
		})
		bottom = top - 1
		shown++
	}
}

// HandleClick reports whether the click hit a notice card and whether it
// activated a notice's close button.
func (ns *NoticeStack) HandleClick(x, y int) (id uint64, dismissed bool, consumed bool) {
	for _, hit := range ns.hits {
		if x >= hit.close.Left && x < hit.close.Right() && y >= hit.close.Top && y < hit.close.Bottom() {
			return hit.id, true, true
		}
	}
	for _, hit := range ns.hits {
		if x >= hit.card.Left && x < hit.card.Right() && y >= hit.card.Top && y < hit.card.Bottom() {
			return 0, false, true
		}
	}
	return 0, false, false
}
