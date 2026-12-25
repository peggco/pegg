package components

import (
	"fmt"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
)

const maxVisibleRevertFiles = 4

// RevertFile is one reverted file entry shown above the composer.
type RevertFile struct {
	Path      string
	Additions int
	Deletions int
}

// RevertPanel lists the file changes rolled back by the latest revert and
// offers a button to undo that revert.
type RevertPanel struct {
	files   []RevertFile
	undoHit layout.Region
}

func (p *RevertPanel) SetFiles(files []RevertFile) {
	p.files = append(p.files[:0], files...)
}

func (p *RevertPanel) Clear() {
	p.files = nil
	p.undoHit = layout.Region{}
}

func (p *RevertPanel) Count() int { return len(p.files) }

func (p *RevertPanel) RequiredHeight() int {
	if len(p.files) == 0 {
		return 0
	}
	shown := len(p.files)
	if shown > maxVisibleRevertFiles {
		shown = maxVisibleRevertFiles
	}
	height := 3 + shown // top border, header, files, bottom border
	if len(p.files) > maxVisibleRevertFiles {
		height++
	}
	return height
}

func (p *RevertPanel) totals() (add, del int) {
	for _, file := range p.files {
		add += file.Additions
		del += file.Deletions
	}
	return add, del
}

func (p *RevertPanel) Draw(s tcell.Screen, region layout.Region) {
	p.undoHit = layout.Region{}
	if len(p.files) == 0 || region.Width < 8 || region.Height < 3 {
		return
	}
	th := styles.Current()
	bg := th.Base().Foreground(th.Foreground).Background(th.Surface)
	border := th.Base().Foreground(th.Border).Background(th.Surface)
	dim := th.Base().Foreground(th.Muted).Background(th.Surface)
	addStyle := th.Base().Foreground(th.Success).Background(th.Surface)
	delStyle := th.Base().Foreground(th.Error).Background(th.Surface)
	titleStyle := bg.Bold(true)
	buttonStyle := th.Base().Foreground(th.Accent).Background(th.Surface).Bold(true)

	FillRegion(s, region, ' ', bg)
	DrawBox(s, region, border)

	innerLeft := region.Left + 2
	innerRight := region.Right() - 2
	innerW := innerRight - innerLeft
	if innerW <= 0 {
		return
	}
	headerY := region.Top + 1

	buttonText := "[" + i18n.T("revert.undo") + "]"
	buttonW := DisplayWidth(buttonText)
	buttonX := innerRight - buttonW + 1
	showButton := buttonX > innerLeft+8

	leftW := innerW
	if showButton {
		leftW = buttonX - innerLeft - 2
		if leftW < 1 {
			leftW = 1
		}
	}
	segs := []Segment{{Text: i18n.T("revert.changes"), Style: titleStyle}}
	add, del := p.totals()
	if add > 0 {
		segs = append(segs, Segment{Text: fmt.Sprintf(" +%d", add), Style: addStyle})
	}
	if del > 0 {
		segs = append(segs, Segment{Text: fmt.Sprintf(" -%d", del), Style: delStyle})
	}
	DrawLine(s, innerLeft, headerY, TruncateLine(LineFromSegments(segs, innerW+16), leftW))

	if showButton {
		buttonLine := LineFromSegments([]Segment{{Text: buttonText, Style: buttonStyle}}, buttonW)
		DrawLine(s, buttonX, headerY, buttonLine)
		p.undoHit = layout.Region{Left: buttonX, Top: headerY, Width: buttonW, Height: 1}
	}

	shown := len(p.files)
	if shown > maxVisibleRevertFiles {
		shown = maxVisibleRevertFiles
	}
	for i := 0; i < shown; i++ {
		file := p.files[i]
		y := headerY + 1 + i
		statsSegs := make([]Segment, 0, 2)
		if file.Additions > 0 {
			statsSegs = append(statsSegs, Segment{Text: fmt.Sprintf("+%d", file.Additions), Style: addStyle})
		}
		if file.Deletions > 0 {
			if len(statsSegs) > 0 {
				statsSegs = append(statsSegs, Segment{Text: " ", Style: dim})
			}
			statsSegs = append(statsSegs, Segment{Text: fmt.Sprintf("-%d", file.Deletions), Style: delStyle})
		}
		stats := LineFromSegments(statsSegs, innerW)
		statsW := stats.Width()
		pathAvail := innerW - statsW
		if statsW > 0 {
			pathAvail--
		}
		if pathAvail < 1 {
			pathAvail = 1
		}
		pathLine := TruncateLine(
			LineFromSegments([]Segment{{Text: file.Path, Style: dim}}, DisplayWidth(file.Path)+1),
			pathAvail,
		)
		DrawLine(s, innerLeft, y, pathLine)
		if statsW > 0 {
			DrawLine(s, innerRight-statsW+1, y, stats)
		}
	}
	if len(p.files) > maxVisibleRevertFiles {
		more := i18n.Tf("revert.more", len(p.files)-maxVisibleRevertFiles)
		y := headerY + 1 + shown
		DrawLine(s, innerLeft, y, LineFromSegments([]Segment{{Text: more, Style: dim}}, innerW))
	}
}

func (p *RevertPanel) HandleUndoClick(x, y int) bool {
	if p.undoHit.Width == 0 || p.undoHit.Height == 0 {
		return false
	}
	return x >= p.undoHit.Left && x < p.undoHit.Right() && y >= p.undoHit.Top && y < p.undoHit.Bottom()
}
