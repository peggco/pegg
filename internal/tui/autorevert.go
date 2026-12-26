package tui

import (
	"time"

	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
)

func (a *App) takeAutoRevert(cancelled bool) (string, int, bool) {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	pending := a.pendingAutoRevert
	sid := a.pendingAutoRevertSession
	baseSeq := a.pendingAutoRevertBaseSeq
	if cancelled && !pending && a.runSessionID != "" &&
		session.ShouldAutoRevertInterrupt(a.runOutput, time.Since(a.runStartedAt)) {
		pending = true
		sid = a.runSessionID
		baseSeq = a.runBaseSeq
	}
	a.pendingAutoRevert = false
	a.pendingAutoRevertSession = ""
	a.pendingAutoRevertBaseSeq = 0
	if !cancelled || !pending {
		return "", 0, false
	}
	if sid == "" {
		sid = a.runSessionID
	}
	return sid, baseSeq, sid != ""
}

func (a *App) autoRevertRun(sid string, baseSeq int) {
	if a.deps.Sessions == nil || sid == "" {
		return
	}
	msg, ok := a.deps.Sessions.UserMessageAfter(sid, baseSeq)
	if !ok {
		return
	}
	item := a.lastMainUserItem()
	if item == nil || (item.MsgID != "" && msg.ID != "" && item.MsgID != msg.ID) {
		item = &components.ChatItem{
			Kind:         components.ItemUser,
			Text:         messageText(msg),
			Attachments:  messageAttachments(msg),
			MsgID:        msg.ID,
			MsgSessionID: msg.SessionID,
		}
	}
	a.revertUserMessage(sid, msg.ID, item)
}

func (a *App) lastMainUserItem() *components.ChatItem {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	if a.main == nil {
		return nil
	}
	for i := len(a.main.items) - 1; i >= 0; i-- {
		it := a.main.items[i]
		if it == nil || it.Kind != components.ItemUser {
			continue
		}
		cp := *it
		if len(it.Attachments) > 0 {
			cp.Attachments = append([]llm.Attachment(nil), it.Attachments...)
		}
		return &cp
	}
	return nil
}

func (a *App) revertUserMessage(sid, mid string, it *components.ChatItem) bool {
	if a.deps.Sessions == nil {
		return false
	}
	if _, _, err := a.deps.Sessions.RevertFrom(sid, mid); err != nil {
		a.showError(i18n.Tf("chat.error.revert", err.Error()))
		return false
	}
	info, ok := a.sessionInfoFor(sid)
	if !ok {
		return false
	}
	a.activateSession(info)
	if it == nil {
		it = &components.ChatItem{}
	}
	a.restoreToInput(it)
	a.chatMu.Lock()
	a.revertPrompt = it.Text
	a.chatMu.Unlock()
	return true
}
