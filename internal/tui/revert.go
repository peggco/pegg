package tui

import (
	"github.com/peggco/pegg/internal/changejournal"
	"github.com/peggco/pegg/internal/tui/components"
	"github.com/peggco/pegg/internal/tui/i18n"
)

func revertFiles(res changejournal.Result) []components.RevertFile {
	files := make([]components.RevertFile, 0, len(res.Files))
	byPath := make(map[string]int, len(res.Files))
	for _, change := range res.Files {
		if change.Status != changejournal.StatusRestored && change.Status != changejournal.StatusDeleted {
			continue
		}
		if idx, ok := byPath[change.Path]; ok {
			files[idx].Additions += change.Additions
			files[idx].Deletions += change.Deletions
			continue
		}
		byPath[change.Path] = len(files)
		files = append(files, components.RevertFile{
			Path:      change.Path,
			Additions: change.Additions,
			Deletions: change.Deletions,
		})
	}
	return files
}

func (a *App) onChangesReverted(res changejournal.Result) {
	files := revertFiles(res)
	if len(files) == 0 {
		a.postUI(func() {
			a.chatMu.Lock()
			defer a.chatMu.Unlock()
			if a.session != nil && a.session.info.ID != "" && res.SessionID != "" && a.session.info.ID != res.SessionID {
				return
			}
			a.clearRevertLocked()
			a.refreshHomeLocked()
			a.requestRedraw()
		})
		return
	}
	a.postUI(func() {
		a.chatMu.Lock()
		defer a.chatMu.Unlock()
		if a.home == nil {
			return
		}
		if a.session != nil && a.session.info.ID != "" && res.SessionID != "" && a.session.info.ID != res.SessionID {
			return
		}
		a.revertID = res.RevertID
		a.revertSessionID = res.SessionID
		a.home.SetRevertFiles(files)
		a.refreshHomeLocked()
		a.requestRedraw()
	})
}

func (a *App) onChangesRestored(res changejournal.Result) {
	a.postUI(func() {
		a.chatMu.Lock()
		defer a.chatMu.Unlock()
		if a.session != nil && a.session.info.ID != "" && res.SessionID != "" && a.session.info.ID != res.SessionID {
			return
		}
		a.clearRevertLocked()
		a.refreshHomeLocked()
		a.requestRedraw()
	})
}

func (a *App) clearRevertLocked() {
	a.revertID = ""
	a.revertSessionID = ""
	a.revertPrompt = ""
	if a.home != nil {
		a.home.ClearRevertFiles()
	}
}

func (a *App) undoRevert() {
	if a.deps.Sessions == nil {
		return
	}
	a.chatMu.Lock()
	sid, rid := a.revertSessionID, a.revertID
	prompt := a.revertPrompt
	running := a.running
	a.chatMu.Unlock()
	if sid == "" || rid == "" {
		return
	}
	if running {
		a.showError(i18n.Tf("chat.error.undoRevert", "wait for Pegg to finish"))
		return
	}
	if err := a.deps.Sessions.UndoRevert(sid, rid); err != nil {
		a.showError(i18n.Tf("chat.error.undoRevert", err.Error()))
		return
	}
	info, ok := a.sessionInfoFor(sid)
	if !ok {
		return
	}
	a.activateSession(info)
	a.chatMu.Lock()
	if a.home != nil && prompt != "" && a.home.Input().Value() == prompt {
		a.home.Input().SetValue("")
		a.linkInputTokensLocked()
	}
	a.clearRevertLocked()
	a.refreshHomeLocked()
	a.chatMu.Unlock()
	a.requestRedraw()
}
