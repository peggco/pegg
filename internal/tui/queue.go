package tui

import (
	"strings"

	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
)

func (a *App) currentQueueSessionID() string {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	if a.session != nil && a.session.info.ID != "" {
		return a.session.info.ID
	}
	return a.followSessionID
}

func (a *App) clearIdleQueue(sid string) {
	if a.deps.Sessions == nil || sid == "" {
		return
	}
	_ = a.deps.Sessions.ClearQueueIfIdle(sid)
}

func (a *App) reloadQueue(sid string) {
	if a.deps.Sessions == nil || sid == "" {
		a.clearQueue()
		return
	}
	items, err := a.deps.Sessions.Queue(sid)
	if err != nil {
		return
	}
	strip := make([]components.QueueStripItem, 0, len(items))
	for _, it := range items {
		strip = append(strip, components.QueueStripItem{
			ID:          it.ID,
			Text:        it.Text,
			Attachments: len(it.Attachments),
		})
	}
	a.chatMu.Lock()
	if a.home != nil {
		a.home.SetQueue(strip)
	}
	a.chatMu.Unlock()
	a.requestRedraw()
}

func (a *App) clearQueue() {
	a.chatMu.Lock()
	if a.home != nil {
		a.home.SetQueue(nil)
	}
	a.chatMu.Unlock()
	a.requestRedraw()
}

func (a *App) onSessionQueueChanged(e session.SessionQueueChanged) {
	a.chatMu.Lock()
	sid := ""
	if a.session != nil {
		sid = a.session.info.ID
	}
	follow := a.followSessionID
	a.chatMu.Unlock()
	if sid == "" {
		sid = follow
	}
	if sid == "" {
		return
	}
	if e.SessionID != "" && e.SessionID != sid && e.SessionID != follow {
		return
	}
	a.reloadQueue(sid)
}

func (a *App) popQueuedRun() (string, []llm.Attachment, bool) {
	if a.deps.Sessions == nil {
		return "", nil, false
	}
	sid := a.currentQueueSessionID()
	if sid == "" {
		return "", nil, false
	}
	for {
		item, err := a.deps.Sessions.PopQueued(sid)
		if err != nil || item == nil {
			return "", nil, false
		}
		text, atts := queueInputFromItem(*item)
		if strings.TrimSpace(text) != "" || len(atts) > 0 {
			return text, atts, true
		}
	}
}

func (a *App) queueSendNow(id string) {
	a.closeMenu()
	if a.deps.Sessions == nil || id == "" {
		return
	}
	sid := a.currentQueueSessionID()
	if sid == "" {
		return
	}
	item, err := a.deps.Sessions.RemoveQueued(sid, id)
	if err != nil || item == nil {
		return
	}
	text, atts := queueInputFromItem(*item)
	if strings.TrimSpace(text) == "" && len(atts) == 0 {
		a.showError(i18n.T("queue.empty"))
		return
	}
	injected := false
	if a.deps.Runs != nil {
		if err := a.deps.Runs.Inject(sid, text, atts); err == nil {
			injected = true
		}
	}
	if !injected {
		a.chatMu.Lock()
		ag := a.agent
		running := a.running
		a.chatMu.Unlock()
		if running && ag != nil {
			ag.InjectUserMessage(text, atts)
			injected = true
		}
	}
	if !injected {
		_, _ = a.deps.Sessions.Enqueue(sid, *item)
		a.showError(i18n.T("queue.noActiveRun"))
	}
}

func (a *App) queueCancel(id string) {
	a.closeMenu()
	if a.deps.Sessions == nil || id == "" {
		return
	}
	sid := a.currentQueueSessionID()
	if sid == "" {
		return
	}
	item, err := a.deps.Sessions.RemoveQueued(sid, id)
	if err != nil || item == nil {
		return
	}
	text, atts := queueInputFromItem(*item)
	a.chatMu.Lock()
	if a.home != nil {
		if strings.TrimSpace(text) != "" || a.home.Input().Empty() {
			a.home.Input().SetValue(text)
		}
		for _, att := range atts {
			a.home.AttachmentBar().Add(att)
		}
		a.home.Input().Focus()
		a.refreshMentionItemsLocked()
		a.refreshHomeLocked()
	}
	a.chatMu.Unlock()
	a.requestRedraw()
}

func (a *App) openQueueMenu(id string) {
	if a.deps.Sessions == nil {
		return
	}
	sid := a.currentQueueSessionID()
	if sid == "" {
		return
	}
	items, err := a.deps.Sessions.Queue(sid)
	if err != nil || len(items) == 0 {
		return
	}
	menuItems := a.queueMenuItems(items, id)
	if len(menuItems) == 0 {
		return
	}
	a.showMenuAt(menuItems, a.mouseX, a.mouseY)
}

func (a *App) queueMenuItems(items []session.QueueItem, targetID string) []components.MenuItem {
	label := func(it session.QueueItem) string {
		text := strings.TrimSpace(strings.ReplaceAll(it.Text, "\n", " "))
		if text == "" {
			text = i18n.T("queue.attachment")
		}
		if len([]rune(text)) > 40 {
			text = string([]rune(text)[:39]) + "…"
		}
		return text
	}
	build := func(it session.QueueItem) []components.MenuItem {
		id := it.ID
		lbl := label(it)
		return []components.MenuItem{
			{Label: i18n.T("queue.sendNow") + " · " + lbl, OnSelect: func() { a.queueSendNow(id) }},
			{Label: i18n.T("queue.cancelEdit") + " · " + lbl, OnSelect: func() { a.queueCancel(id) }},
		}
	}
	if targetID != "" {
		for _, it := range items {
			if it.ID == targetID {
				return build(it)
			}
		}
		return nil
	}
	out := make([]components.MenuItem, 0, len(items)*2)
	for _, it := range items {
		out = append(out, build(it)...)
	}
	return out
}

func (a *App) migrateQueue(parentID, newID string) {
	if newID == "" {
		return
	}
	if a.deps.Sessions == nil || parentID == "" || parentID == newID {
		a.reloadQueue(newID)
		return
	}
	items, err := a.deps.Sessions.Queue(parentID)
	if err != nil {
		a.reloadQueue(newID)
		return
	}
	for _, item := range items {
		if _, err := a.deps.Sessions.Enqueue(newID, session.QueueItem{
			ID:          item.ID,
			Text:        item.Text,
			Attachments: item.Attachments,
			Prompt:      item.Prompt,
			CreatedAt:   item.CreatedAt,
		}); err == nil {
			_, _ = a.deps.Sessions.RemoveQueued(parentID, item.ID)
		}
	}
	a.reloadQueue(newID)
}
