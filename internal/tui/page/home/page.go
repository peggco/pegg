package home

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
	"github.com/peggco/pegg/internal/tui/layout"
	"github.com/peggco/pegg/internal/tui/styles"
	pkgplugin "github.com/peggco/pegg/pkg/plugin"
)

type focusTarget int

const (
	focusInput focusTarget = iota
	focusAttachments
)

type pickKind int

const (
	pickNone pickKind = iota
	pickSkills
	pickMention
	pickHub
)

type Page struct {
	logo          *components.Logo
	input         *components.Input
	status        *components.StatusBar
	chat          *components.Chat
	attachmentBar *components.AttachmentBar
	hint          string

	skillPicker   *components.Picker
	mentionPicker *components.Picker
	hubPicker     *components.Picker
	askPicker     *components.AskPicker
	focus         focusTarget
	pickKind      pickKind

	pickDismissed bool
	pickTokenAt   int

	hubLoading   bool
	hubQuery     string
	onHubSearch  func(query string)
	onHubInstall func(source, skillID, name string)

	headerLines       []pkgplugin.ViewLine
	footerHint        string
	footerLines       []pkgplugin.ViewLine
	emptyFragments    []pkgplugin.ViewFragment
	promptPlaceholder string
	revertPanel       components.RevertPanel
	onUndoRevert      func()
	queueStrip        components.QueueStrip
	onQueueSelect     func(string)
	notices           []components.Notice
	noticeStack       components.NoticeStack
	onDismissNotice   func(uint64)

	voiceMu       sync.RWMutex
	voiceState    string
	voiceElapsed  int
	voicePreview  string
	voiceHit      layout.Region
	onVoiceToggle func()
}

func New() *Page {
	p := &Page{
		logo:          components.DefaultLogo(),
		input:         components.NewInput(),
		status:        components.NewStatusBar(),
		chat:          components.NewChat(),
		attachmentBar: components.NewAttachmentBar(),
		hint:          randomHint(),
		skillPicker:   components.NewPicker(i18n.T("home.picker.skills")),
		mentionPicker: components.NewPicker(i18n.T("home.picker.mentions")),
		hubPicker:     components.NewPicker(i18n.T("home.picker.hub")),
		askPicker:     components.NewAskPicker(),
		focus:         focusInput,
		pickTokenAt:   -1,
	}
	p.input.Focus()
	return p
}

func (p *Page) RefreshTranslations() {
	p.hint = randomHint()
	p.skillPicker.SetTitle(i18n.T("home.picker.skills"))
	p.mentionPicker.SetTitle(i18n.T("home.picker.mentions"))
	p.hubPicker.SetTitle(i18n.T("home.picker.hub"))
}

func (p *Page) SetSkills(items []components.ListItem) {
	p.skillPicker.SetAll(items)
}

func (p *Page) SetOnHubSearch(fn func(query string)) { p.onHubSearch = fn }

func (p *Page) StatusBar() *components.StatusBar { return p.status }

func (p *Page) SetViewChrome(header []pkgplugin.ViewLine, footer pkgplugin.FooterHook) {
	p.headerLines = header
	p.footerHint = footer.Hint
	p.footerLines = footer.Lines
}

func (p *Page) SetEmptyFragments(fragments []pkgplugin.ViewFragment) {
	p.emptyFragments = fragments
}

func (p *Page) SetPromptPlaceholder(placeholder string) {
	p.promptPlaceholder = placeholder
}

func (p *Page) SetOnHubInstall(fn func(source, skillID, name string)) { p.onHubInstall = fn }

func (p *Page) SetHubLoading(loading bool) {
	p.hubLoading = loading
	if loading {
		p.hubPicker.SetEmptyMessage(i18n.T("home.picker.hubSearching"))
	} else {
		p.hubPicker.SetEmptyMessage("")
	}
}

func (p *Page) SetHubItems(items []components.ListItem) {
	p.hubLoading = false
	p.hubPicker.SetEmptyMessage("")
	p.hubPicker.SetAll(items)
}

func (p *Page) HubPicker() *components.Picker { return p.hubPicker }

func (p *Page) SetMentionItems(items []components.ListItem) {
	p.mentionPicker.SetAll(items)
}

func defaultHints() []string {
	return []string{
		i18n.T("home.hint.mention"),
		i18n.T("home.hint.skill"),
		i18n.T("home.hint.init"),
		i18n.T("home.hint.rule"),
		i18n.T("home.hint.skillify"),
		i18n.T("home.hint.review"),
		i18n.T("home.hint.batch"),
		i18n.T("home.hint.settings"),
		i18n.T("home.hint.theme"),
		i18n.T("home.hint.mode"),
		i18n.T("home.hint.stop"),
		i18n.T("home.hint.attach"),
		i18n.T("home.hint.focus"),
		i18n.T("home.hint.history"),
		i18n.T("home.hint.newline"),
		i18n.T("home.hint.clear"),
	}
}

func randomHint() string {
	hints := defaultHints()
	if len(hints) == 0 {
		return ""
	}
	return hints[rand.Intn(len(hints))]
}

func (p *Page) PickOpen() bool { return p.pickKind != pickNone }

func (p *Page) PickCount() int {
	switch p.pickKind {
	case pickSkills:
		return p.skillPicker.Count()
	case pickMention:
		return p.mentionPicker.Count()
	case pickHub:
		return p.hubPicker.Count()
	}
	return 0
}

func (p *Page) SkillPicker() *components.Picker { return p.skillPicker }

func (p *Page) MentionPicker() *components.Picker { return p.mentionPicker }

func (p *Page) AskPicker() *components.AskPicker { return p.askPicker }

func (p *Page) SetOnVoiceToggle(fn func()) { p.onVoiceToggle = fn }

func (p *Page) SetOnUndoRevert(fn func()) { p.onUndoRevert = fn }

func (p *Page) SetRevertFiles(files []components.RevertFile) {
	p.revertPanel.SetFiles(files)
}

func (p *Page) ClearRevertFiles() {
	p.revertPanel.Clear()
}

func (p *Page) SetQueue(items []components.QueueStripItem) {
	p.queueStrip.SetItems(items)
}

func (p *Page) SetOnQueueSelect(fn func(string)) {
	p.onQueueSelect = fn
}

func (p *Page) QueueStrip() *components.QueueStrip { return &p.queueStrip }

func (p *Page) SetNotices(notices []components.Notice) {
	p.notices = notices
}

func (p *Page) SetOnDismissNotice(fn func(uint64)) {
	p.onDismissNotice = fn
}

func (p *Page) SetVoiceState(state string, elapsed int) {
	p.voiceMu.Lock()
	p.voiceState = state
	p.voiceElapsed = elapsed
	p.voiceMu.Unlock()
}

func (p *Page) SetVoicePreview(text string) {
	p.voiceMu.Lock()
	p.voicePreview = text
	p.voiceMu.Unlock()
}

func (p *Page) voiceSnapshot() (string, int, string) {
	p.voiceMu.RLock()
	defer p.voiceMu.RUnlock()
	return p.voiceState, p.voiceElapsed, p.voicePreview
}

func voiceButtonLabel(state string, elapsed int) string {
	switch state {
	case "recording":
		return fmt.Sprintf("[REC %d:%02d]", elapsed/60, elapsed%60)
	case "transcribing":
		return "[stt...]"
	default:
		return "[mic Ctrl+G]"
	}
}

func (p *Page) AskOpen() bool { return p.askPicker.Active() }

func (p *Page) SetAsk(items []components.AskQuestion) {
	p.askPicker.SetQuestions(items)
}

func (p *Page) ClearAsk() {
	p.askPicker.Clear()
}

func (p *Page) Input() *components.Input { return p.input }

func (p *Page) Chat() *components.Chat { return p.chat }

func (p *Page) AttachmentBar() *components.AttachmentBar { return p.attachmentBar }

func (p *Page) Logo() *components.Logo { return p.logo }

func (p *Page) SetModel(m string) {
	if m == "" {
		p.status.SetModelName("")
		p.status.SetProvider("")
		return
	}
	if i := strings.Index(m, "/"); i > 0 {
		p.status.SetProvider(m[:i])
		p.status.SetModelName(m[i+1:])
	} else {
		p.status.SetModelName(m)
		p.status.SetProvider("")
	}
}

func (p *Page) SetRunning(r bool)           { p.status.SetRunning(r) }
func (p *Page) SetReasoningEffort(e string) { p.status.SetReasoningEffort(e) }
func (p *Page) SetMode(m string)            { p.status.SetMode(m) }
func (p *Page) SetUsage(u llm.Usage)        { p.status.SetUsage(u) }
func (p *Page) SetMaxInputTokens(n int)     { p.status.SetMaxInputTokens(n) }

func (p *Page) HandleScroll(delta int) bool {
	if !p.chat.HasItems() {
		return false
	}
	p.chat.ScrollBy(delta)
	return true
}

func (p *Page) HandleChatWheel(x, y, w, h, delta int) bool {
	if !p.chat.HasItems() {
		return false
	}
	chatRegion := p.chatBounds(layout.Region{Left: 0, Top: 0, Width: w, Height: h})
	if x < chatRegion.Left || x >= chatRegion.Right() || y < chatRegion.Top || y >= chatRegion.Bottom() {
		return false
	}
	return p.chat.HandleWheel(x, y, chatRegion.Top, chatRegion.Left, delta)
}

func (p *Page) HandleClick(x, y, w, h int) bool {
	if !p.chat.HasItems() {
		return false
	}
	chatRegion := p.chatBounds(layout.Region{Left: 0, Top: 0, Width: w, Height: h})
	if x < chatRegion.Left || x >= chatRegion.Right() || y < chatRegion.Top || y >= chatRegion.Bottom() {
		return false
	}
	return p.chat.HandleClick(x, y, chatRegion.Top)
}

func (p *Page) HandleMouse(x, y, w, h int, buttons tcell.ButtonMask) bool {
	if buttons&tcell.ButtonPrimary != 0 {
		if id, dismissed, consumed := p.noticeStack.HandleClick(x, y); consumed {
			if dismissed && p.onDismissNotice != nil {
				p.onDismissNotice(id)
			}
			return true
		}
	}
	if buttons&tcell.ButtonPrimary != 0 && p.status.HandleClick(x, y) {
		return true
	}
	if buttons&tcell.ButtonPrimary != 0 && p.voiceHit.Width > 0 &&
		x >= p.voiceHit.Left && x < p.voiceHit.Right() &&
		y >= p.voiceHit.Top && y < p.voiceHit.Bottom() {
		if p.onVoiceToggle != nil {
			p.onVoiceToggle()
		}
		return true
	}
	if p.revertPanel.Count() > 0 {
		_, _, revertRegion, _, _, _ := p.composerRegions(layout.Region{Left: 0, Top: 0, Width: w, Height: h})
		if buttons&tcell.ButtonPrimary != 0 && p.revertPanel.HandleUndoClick(x, y) {
			if p.onUndoRevert != nil {
				p.onUndoRevert()
			}
			return true
		}
		if x >= revertRegion.Left && x < revertRegion.Right() && y >= revertRegion.Top && y < revertRegion.Bottom() {
			return true
		}
	}
	if p.queueStrip.Count() > 0 {
		_, _, _, queueRegion, _, _ := p.composerRegions(layout.Region{Left: 0, Top: 0, Width: w, Height: h})
		if buttons&tcell.ButtonPrimary != 0 {
			if id, ok := p.queueStrip.HandleClick(x, y); ok {
				if p.onQueueSelect != nil {
					p.onQueueSelect(id)
				}
				return true
			}
		}
		if x >= queueRegion.Left && x < queueRegion.Right() && y >= queueRegion.Top && y < queueRegion.Bottom() {
			return true
		}
	}
	if !p.chat.HasItems() {
		return false
	}
	chatRegion := p.chatBounds(layout.Region{Left: 0, Top: 0, Width: w, Height: h})
	inside := x >= chatRegion.Left && x < chatRegion.Right() && y >= chatRegion.Top && y < chatRegion.Bottom()
	horizontalWheel := buttons&(tcell.WheelLeft|tcell.WheelRight) != 0
	if !inside && (buttons&tcell.ButtonPrimary != 0 || horizontalWheel) {
		return false
	}
	return p.chat.HandleMouse(x, y, chatRegion.Top, chatRegion.Left, buttons)
}

func (p *Page) composerRegions(bounds layout.Region) (inputRegion, attachRegion, revertRegion, queueRegion, statusRegion layout.Region, chatBottom int) {
	statusRegion = layout.BottomAligned(bounds, 1)
	innerW := bounds.Width - 4
	if innerW < 1 {
		innerW = 1
	}
	p.input.SetInnerWidth(innerW)
	inputH := p.input.VisibleRows() + 2
	if p.askPicker.Active() {
		inputH = p.askPicker.Height()
	}
	inputRegion = layout.Region{
		Left:   bounds.Left + 2,
		Top:    statusRegion.Top - inputH - 1,
		Width:  bounds.Width - 4,
		Height: inputH,
	}.Clamp(bounds)

	attachH := p.attachmentBar.RequiredHeightFor(bounds.Width - 4)
	if p.askPicker.Active() {
		attachH = 0
	}
	prevTop := inputRegion.Top
	if attachH > 0 {
		attachRegion = layout.Region{
			Left:   bounds.Left + 2,
			Top:    inputRegion.Top - attachH - 1,
			Width:  bounds.Width - 4,
			Height: attachH,
		}.Clamp(bounds)
		prevTop = attachRegion.Top
	}
	revertH := p.revertPanel.RequiredHeight()
	if revertH > 0 {
		revertRegion = layout.Region{
			Left:   bounds.Left + 2,
			Top:    prevTop - revertH - 1,
			Width:  bounds.Width - 4,
			Height: revertH,
		}.Clamp(bounds)
		prevTop = revertRegion.Top
	}
	queueH := p.queueStrip.RequiredHeight()
	if p.askPicker.Active() {
		queueH = 0
	}
	if queueH > 0 {
		queueRegion = layout.Region{
			Left:   bounds.Left + 2,
			Top:    prevTop - queueH - 1,
			Width:  bounds.Width - 4,
			Height: queueH,
		}.Clamp(bounds)
		prevTop = queueRegion.Top
	}
	chatBottom = prevTop - 1
	return
}

func (p *Page) chatBounds(bounds layout.Region) layout.Region {
	_, _, _, _, _, chatBottom := p.composerRegions(bounds)
	return layout.Region{
		Left:   bounds.Left + 1,
		Top:    bounds.Top + 1,
		Width:  bounds.Width - 2,
		Height: chatBottom - bounds.Top - 1,
	}
}

func (p *Page) HandleKey(ev *tcell.EventKey) bool {
	if isTypingKey(ev) {
		p.logo.Typed(time.Now())
	}
	if p.askPicker.Active() {
		return p.askPicker.HandleKey(ev)
	}
	if ev.Key() == tcell.KeyBacktab || (ev.Key() == tcell.KeyTab && ev.Modifiers()&tcell.ModShift != 0) {
		if p.attachmentBar.Count() > 0 {
			switch p.focus {
			case focusInput:
				p.focus = focusAttachments
				p.attachmentBar.Focus()
				p.input.Blur()
			case focusAttachments:
				p.focus = focusInput
				p.attachmentBar.Blur()
				p.input.Focus()
			}
			return true
		}
		if p.focus == focusAttachments {
			p.attachmentBar.Blur()
			p.focus = focusInput
			p.input.Focus()
		}
		return true
	}
	if ev.Key() == tcell.KeyEsc {
		if p.chat.HasBack() && p.chat.HandleKey(ev) {
			return true
		}
		if p.focus == focusAttachments {
			p.attachmentBar.Blur()
			p.focus = focusInput
			p.input.Focus()
			return true
		}
	}
	if p.focus == focusAttachments {
		handled := p.attachmentBar.HandleKey(ev)
		if p.attachmentBar.Count() == 0 {
			p.attachmentBar.Blur()
			p.focus = focusInput
			p.input.Focus()
		}
		return handled
	}

	atTokAt, _, atActive := p.input.AtToken()

	if atActive && len(p.mentionPicker.All()) > 0 && !p.pickDismissed && p.pickKind != pickSkills {
		p.pickKind = pickMention
		switch ev.Key() {
		case tcell.KeyUp, tcell.KeyDown:
			return p.mentionPicker.HandleKey(ev)
		case tcell.KeyEnter, tcell.KeyTab:
			if it, ok := p.mentionPicker.Selected(); ok {
				p.input.ReplaceMention(it.Label)
				p.pickKind = pickNone
				p.pickDismissed = true
				p.pickTokenAt = atTokAt
				return true
			}
			p.pickKind = pickNone
			p.pickDismissed = true
			p.pickTokenAt = atTokAt
			return true
		case tcell.KeyEsc:
			p.pickKind = pickNone
			p.pickDismissed = true
			p.pickTokenAt = atTokAt
			return true
		case tcell.KeyRune:
			if ev.Rune() == ' ' {
				p.pickKind = pickNone
				p.pickDismissed = true
				p.pickTokenAt = atTokAt
			}
		}
		handled := p.input.HandleKey(ev)
		_, q, _ := p.input.AtToken()
		p.mentionPicker.Update(q)
		return handled
	}

	slashTokAt, _, slashActive := p.input.SlashToken()
	if slashActive && !p.pickDismissed && p.pickKind != pickMention && (len(p.skillPicker.All()) > 0 || len(p.hubPicker.All()) > 0 || p.hubLoading) {
		p.syncPickers()
		switch p.pickKind {
		case pickHub:
			switch ev.Key() {
			case tcell.KeyUp, tcell.KeyDown:
				return p.hubPicker.HandleKey(ev)
			case tcell.KeyEnter, tcell.KeyTab:
				if it, ok := p.hubPicker.Selected(); ok {
					source, skillID := splitHubItem(it)
					if p.onHubInstall != nil {
						p.onHubInstall(source, skillID, it.Label)
					}
					return true
				}
			case tcell.KeyEsc:
				p.pickKind = pickNone
				p.pickDismissed = true
				p.pickTokenAt = slashTokAt
				return true
			case tcell.KeyRune:
				if ev.Rune() == ' ' {
					p.pickKind = pickNone
					p.pickDismissed = true
					p.pickTokenAt = slashTokAt
				}
			}
			handled := p.input.HandleKey(ev)
			_, q, _ := p.input.SlashToken()
			p.skillPicker.Update(q)
			if p.skillPicker.Count() > 0 {
				p.pickKind = pickSkills
			} else {
				p.requestHub(q)
			}
			return handled
		case pickSkills:
			switch ev.Key() {
			case tcell.KeyUp, tcell.KeyDown:
				return p.skillPicker.HandleKey(ev)
			case tcell.KeyEnter, tcell.KeyTab:
				if it, ok := p.skillPicker.Selected(); ok {
					p.input.ReplaceSkill(it.Label)
					p.pickKind = pickNone
					p.pickDismissed = true
					p.pickTokenAt = slashTokAt
					return true
				}
				p.pickKind = pickNone
				p.pickDismissed = true
				p.pickTokenAt = slashTokAt
				return true
			case tcell.KeyEsc:
				p.pickKind = pickNone
				p.pickDismissed = true
				p.pickTokenAt = slashTokAt
				return true
			case tcell.KeyRune:
				if ev.Rune() == ' ' {
					p.pickKind = pickNone
					p.pickDismissed = true
					p.pickTokenAt = slashTokAt
				}
			}
			handled := p.input.HandleKey(ev)
			_, q, _ := p.input.SlashToken()
			p.skillPicker.Update(q)
			if p.skillPicker.Count() == 0 && len([]rune(strings.TrimSpace(q))) >= 2 {
				p.pickKind = pickHub
				p.requestHub(q)
			}
			return handled
		}
	}
	p.syncPickers()

	switch ev.Key() {
	case tcell.KeyPgUp:
		if p.chat.HasItems() {
			p.chat.ScrollUp(15)
			return true
		}
	case tcell.KeyPgDn:
		if p.chat.HasItems() {
			p.chat.ScrollDown(15)
			return true
		}
	}
	if (ev.Key() == tcell.KeyLeft || ev.Key() == tcell.KeyRight) &&
		ev.Modifiers()&tcell.ModShift != 0 && p.input.Empty() {
		if p.chat.HandleKey(ev) {
			return true
		}
	}
	return p.input.HandleKey(ev)
}

func (p *Page) syncPickers() {
	atAt, _, atActive := p.input.AtToken()
	slashAt, _, slashActive := p.input.SlashToken()

	if !atActive && !slashActive {
		p.pickKind = pickNone
		p.pickDismissed = false
		p.pickTokenAt = -1
		p.hubQuery = ""
		p.hubLoading = false
		return
	}
	var newKind pickKind
	var tokAt int
	if atActive {
		newKind = pickMention
		tokAt = atAt
	} else {
		newKind = pickSkills
		tokAt = slashAt
	}

	if tokAt != p.pickTokenAt {
		p.pickDismissed = false
		p.pickTokenAt = tokAt
	}

	if p.pickDismissed || p.pickKind != pickNone {
		return
	}

	switch newKind {
	case pickMention:
		if len(p.mentionPicker.All()) > 0 {
			p.pickKind = pickMention
			_, q, _ := p.input.AtToken()
			p.mentionPicker.Update(q)
		}
	case pickSkills:
		_, q, _ := p.input.SlashToken()
		p.skillPicker.Update(q)
		if p.skillPicker.Count() > 0 {
			p.pickKind = pickSkills
			return
		}
		if len([]rune(strings.TrimSpace(q))) >= 2 {
			p.pickKind = pickHub
			p.requestHub(q)
		}
	}
}

func (p *Page) requestHub(query string) {
	query = strings.TrimSpace(query)
	if query == "" || query == p.hubQuery {
		return
	}
	p.hubQuery = query
	p.hubLoading = true
	p.hubPicker.SetEmptyMessage(i18n.T("home.picker.hubSearching"))
	if p.onHubSearch != nil {
		p.onHubSearch(query)
	}
}

func splitHubItem(it components.ListItem) (string, string) {
	data, _ := it.Data.(string)
	parts := strings.SplitN(data, "|", 3)
	if len(parts) != 3 || parts[0] != "hub" {
		return "", ""
	}
	return parts[1], parts[2]
}

func (p *Page) DismissPickers() {
	atAt, _, atActive := p.input.AtToken()
	slashAt, _, slashActive := p.input.SlashToken()
	switch {
	case atActive:
		p.pickKind = pickNone
		p.pickDismissed = true
		p.pickTokenAt = atAt
	case slashActive:
		p.pickKind = pickNone
		p.pickDismissed = true
		p.pickTokenAt = slashAt
	default:
		p.pickKind = pickNone
		p.pickDismissed = false
		p.pickTokenAt = -1
	}
}

func (p *Page) OnTick(blinkOn bool) {
	p.input.SetBlink(blinkOn)
	p.chat.OnTick(blinkOn)
	p.askPicker.OnTick(blinkOn)
}

func (p *Page) Animate(now time.Time) bool {
	changed := p.status.Animate(now)
	if p.chat.HasItems() {
		if p.chat.Animate(now) {
			changed = true
		}
		return changed
	}
	if p.logo.Animate(now) {
		changed = true
	}
	return changed
}

func isTypingKey(ev *tcell.EventKey) bool {
	switch ev.Key() {
	case tcell.KeyBackspace, tcell.KeyBackspace2, tcell.KeyDelete:
		return true
	case tcell.KeyRune:
		return ev.Rune() != 0 && ev.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) == 0
	}
	return false
}

func (p *Page) Draw(s tcell.Screen, bounds layout.Region, focused bool) {
	th := styles.Current()
	Fill(s, bounds, th)

	inputRegion, attachRegion, revertRegion, queueRegion, statusRegion, chatBottom := p.composerRegions(bounds)

	topArea := layout.Region{
		Left:   bounds.Left,
		Top:    bounds.Top,
		Width:  bounds.Width,
		Height: chatBottom - bounds.Top,
	}

	headerH := len(p.headerLines)
	if headerH > 0 && headerH < topArea.Height {
		base := th.Base().Background(th.Background)
		components.DrawViewLines(s, bounds.Left+2, bounds.Top, bounds.Width-4, headerH, p.headerLines, base)
		topArea.Top += headerH
		topArea.Height -= headerH
	}

	if p.chat.HasItems() {
		chatRegion := layout.Region{
			Left:   topArea.Left + 1,
			Top:    topArea.Top + 1,
			Width:  topArea.Width - 2,
			Height: topArea.Height - 2,
		}
		p.chat.Draw(s, chatRegion, false)
	} else {
		logoRegion := layout.CenterIn(topArea, p.logo.Width, p.logo.Height)
		p.logo.Draw(s, logoRegion, false)
		p.drawEmptyFragments(s, topArea, logoRegion)
	}

	if attachRegion.Height > 0 {
		p.attachmentBar.Draw(s, attachRegion, focused && p.focus == focusAttachments)
	}
	if revertRegion.Height > 0 && p.revertPanel.Count() > 0 {
		p.revertPanel.Draw(s, revertRegion)
	}
	if queueRegion.Height > 0 && p.queueStrip.Count() > 0 {
		p.queueStrip.Draw(s, queueRegion)
	}

	if p.askPicker.Active() {
		p.askPicker.Draw(s, inputRegion)
	} else {
		p.input.Placeholder = p.promptPlaceholder
		p.input.Draw(s, inputRegion, focused && p.focus == focusInput)
		p.drawVoiceButton(s, inputRegion)
	}

	p.drawHint(s, bounds, inputRegion)

	p.syncPickers()
	if p.pickKind != pickNone && !p.askPicker.Active() {
		var count int
		switch p.pickKind {
		case pickSkills:
			count = p.skillPicker.Count()
		case pickMention:
			count = p.mentionPicker.Count()
		case pickHub:
			count = p.hubPicker.Count()
		}
		pickH := count + 4
		if pickH > 13 {
			pickH = 13
		}
		if count == 0 {
			pickH = 4
		}
		pickW := inputRegion.Width
		if pickW < 24 {
			pickW = 24
		}
		pickRegion := layout.Region{
			Left:   bounds.Left + 2,
			Top:    inputRegion.Top - pickH - 1,
			Width:  pickW,
			Height: pickH,
		}.Clamp(bounds)
		if pickRegion.Top >= bounds.Top {
			switch p.pickKind {
			case pickSkills:
				p.skillPicker.Draw(s, pickRegion)
			case pickMention:
				p.mentionPicker.Draw(s, pickRegion)
			case pickHub:
				p.hubPicker.Draw(s, pickRegion)
			}
		}
	}
	p.status.Draw(s, statusRegion, true)

	anchorY := inputRegion.Top
	if attachRegion.Height > 0 {
		anchorY = attachRegion.Top
	}
	if revertRegion.Height > 0 {
		anchorY = revertRegion.Top
	}
	if queueRegion.Height > 0 {
		anchorY = queueRegion.Top
	}
	noticeArea := layout.Region{
		Left:   bounds.Left + 2,
		Top:    bounds.Top,
		Width:  bounds.Width - 4,
		Height: anchorY - bounds.Top - 1,
	}
	p.noticeStack.Draw(s, noticeArea, p.notices)
}

func (p *Page) drawVoiceButton(s tcell.Screen, inputRegion layout.Region) {
	state, elapsed, preview := p.voiceSnapshot()
	label := voiceButtonLabel(state, elapsed)
	th := styles.Current()
	style := th.Base().Foreground(th.Hint).Background(th.InputBg)
	switch state {
	case "recording":
		style = th.Base().Foreground(tcell.ColorRed).Background(th.InputBg).Bold(true)
	case "transcribing":
		style = th.Base().Foreground(th.Accent).Background(th.InputBg)
	}
	x := inputRegion.Right() - len(label) - 2
	if x < inputRegion.Left+1 {
		p.voiceHit = layout.Region{}
		return
	}
	components.DrawText(s, x, inputRegion.Top, label, style)
	p.voiceHit = layout.Region{Left: x, Top: inputRegion.Top, Width: len(label), Height: 1}

	if preview != "" {
		y := inputRegion.Top - 1
		if y >= 0 {
			text := components.TruncateTo("[stt] "+preview, inputRegion.Width-2)
			components.DrawText(s, inputRegion.Left+1, y, text, th.Base().Foreground(th.Accent).Background(th.Background))
		}
	}
}

func (p *Page) drawHint(s tcell.Screen, bounds, inputRegion layout.Region) {
	hint := p.hint
	if p.footerHint != "" {
		hint = p.footerHint
	}
	p.drawFooterLines(s, bounds, inputRegion)
	if hint == "" || !p.input.Empty() || p.chat.HasItems() || p.attachmentBar.Count() > 0 || p.askPicker.Active() || p.revertPanel.Count() > 0 || p.queueStrip.Count() > 0 {
		return
	}
	y := inputRegion.Top - 1
	if y < bounds.Top || y >= bounds.Bottom() {
		return
	}
	const bullet = "• "
	textW := components.DisplayWidth(bullet) + components.DisplayWidth(p.hint)
	if textW > bounds.Width {
		return
	}
	x := bounds.Left + (bounds.Width-textW)/2
	th := styles.Current()
	components.DrawText(s, x, y, bullet, th.Base().Foreground(th.AccentDim).Background(th.Background))
	components.DrawText(s, x+components.DisplayWidth(bullet), y, hint, th.Base().Foreground(th.Muted).Background(th.Background))
}

func (p *Page) drawFooterLines(s tcell.Screen, bounds, inputRegion layout.Region) {
	if len(p.footerLines) == 0 {
		return
	}
	height := len(p.footerLines)
	y := inputRegion.Top - 1 - height
	if y < bounds.Top {
		return
	}
	width := bounds.Width - 4
	if width < 1 {
		return
	}
	components.DrawViewLines(s, bounds.Left+2, y, width, height, p.footerLines, styles.Current().Base().Background(styles.Current().Background))
}

func (p *Page) drawEmptyFragments(s tcell.Screen, topArea, logoRegion layout.Region) {
	if len(p.emptyFragments) == 0 {
		return
	}
	height := components.ViewFragmentsHeight(p.emptyFragments)
	if height == 0 {
		return
	}
	y := logoRegion.Bottom() + 1
	if y+height > topArea.Bottom() {
		return
	}
	width := topArea.Width - 8
	if width < 10 {
		return
	}
	if width > 72 {
		width = 72
	}
	x := topArea.Left + (topArea.Width-width)/2
	base := styles.Current().Base().Background(styles.Current().Background)
	for _, fragment := range p.emptyFragments {
		y += components.DrawViewFragment(s, x, y, width, fragment, base)
	}
}

func Fill(s tcell.Screen, bounds layout.Region, th styles.Theme) {
	components.FillRegion(s, bounds, ' ', th.Base().Background(th.Background))
}
