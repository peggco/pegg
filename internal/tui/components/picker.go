package components

import (
	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
	"github.com/peggco/pegg/internal/utils/search"
)

type Picker struct {
	title     string
	empty     string
	all       []ListItem
	filtered  []ListItem
	index     int
	scroll    int
	lastQuery string
	dirty     bool
}

func NewPicker(title string) *Picker {
	return &Picker{title: title}
}

func (p *Picker) SetTitle(title string) { p.title = title }

func (p *Picker) SetEmptyMessage(message string) { p.empty = message }

func (p *Picker) SetAll(items []ListItem) {
	p.all = items
	p.dirty = true
	p.Update("")
}

func (p *Picker) All() []ListItem { return p.all }

func (p *Picker) Count() int { return len(p.filtered) }

func (p *Picker) Update(query string) {
	if !p.dirty && query == p.lastQuery {
		return
	}
	p.dirty = false
	p.lastQuery = query
	p.filtered = search.Filter(query, p.all, func(it ListItem) []string {
		return []string{it.Label, it.Detail}
	})
	p.index = 0
	p.scroll = 0
}

func (p *Picker) Selected() (ListItem, bool) {
	if len(p.filtered) == 0 {
		return ListItem{}, false
	}
	return p.filtered[p.index], true
}

func (p *Picker) MoveUp() {
	if p.index > 0 {
		p.index--
	}
}

func (p *Picker) MoveDown() {
	if p.index < len(p.filtered)-1 {
		p.index++
	}
}

func (p *Picker) HandleKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyUp:
		p.MoveUp()
		return true
	case tcell.KeyDown:
		p.MoveDown()
		return true
	}
	return false
}

func (p *Picker) Draw(s tcell.Screen, bounds layout.Region) {
	th := styles.Current()
	bg := th.Base().Background(th.InputBg)

	inner := DrawCenteredBox(s, bounds, bounds.Width, bounds.Height, p.title)
	if len(p.filtered) == 0 {
		message := p.empty
		if message == "" {
			message = i18n.T("common.noMatching")
		}
		DrawText(s, inner.Left+1, inner.Top+1, TruncateTo(message, inner.Width-2), th.Base().Foreground(th.Placeholder).Background(th.InputBg))
		return
	}

	visible := inner.Height - 2
	if p.index < p.scroll {
		p.scroll = p.index
	}
	if p.index >= p.scroll+visible {
		p.scroll = p.index - visible + 1
	}

	for i := 0; i < visible; i++ {
		idx := p.scroll + i
		if idx >= len(p.filtered) {
			break
		}
		it := p.filtered[idx]
		y := inner.Top + 1 + i
		style := bg
		detailStyle := th.Base().Foreground(th.TextDim).Background(th.InputBg)
		marker := "  "
		if idx == p.index {
			style = th.Base().Foreground(th.InputText).Background(th.Selection)
			detailStyle = th.Base().Foreground(th.TextDim).Background(th.Selection)
			marker = "> "
		}
		textX := inner.Left + 1
		textW := inner.Width - 2
		avail := textW - DisplayWidth(marker)
		if avail < 1 {
			avail = 1
		}
		labelW := avail
		if it.Detail != "" && avail > 10 {
			reserve := avail / 3
			if reserve > 10 {
				reserve = 10
			}
			labelW = avail - 2 - reserve
			if labelW < 4 {
				labelW = 4
			}
		}
		labelText := truncateToDisplayWidth(it.Label, labelW)
		row := marker + labelText
		gap := ""
		detail := ""
		if it.Detail != "" {
			remaining := avail - DisplayWidth(labelText)
			if remaining > 2 {
				gap = "  "
				detail = truncateToDisplayWidth(it.Detail, remaining-2)
			}
		}
		DrawText(s, textX, y, row+gap, style)
		if detail != "" {
			DrawText(s, textX+DisplayWidth(row+gap), y, detail, detailStyle)
		}
	}
}
