package tui

import (
	"sort"
	"strings"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/tui/components"
)

type activeWorkKind int

const (
	activeWorkShell activeWorkKind = iota
	activeWorkTask
)

type activeWorkEntry struct {
	kind      activeWorkKind
	item      *components.ChatItem
	agentID   string
	name      string
	agentType string
	activity  string
	source    string
}

func isActiveShellItem(it *components.ChatItem) bool {
	if it == nil || it.Kind != components.ItemTool {
		return false
	}
	if it.ToolTaskName != "" || it.ToolDone || it.ToolErr != "" {
		return false
	}
	return it.ToolName == "bash" || strings.HasPrefix(it.ToolName, "bash:")
}

func (a *App) activeWorkEntriesLocked() []activeWorkEntry {
	var entries []activeWorkEntry
	seen := make(map[*components.ChatItem]bool)
	seenKeys := make(map[string]bool)
	addTranscript := func(t *agentTranscript) {
		if t == nil || t.done || t.err != "" {
			return
		}
		source := t.name
		if source == "" && t == a.main && a.agent != nil {
			source = a.agent.Name
		}
		for _, it := range t.items {
			if it == nil || seen[it] {
				continue
			}
			if it.Kind == components.ItemTool && it.ID != "" {
				if seenKeys[it.ID] {
					continue
				}
				seenKeys[it.ID] = true
			}
			switch {
			case isActiveShellItem(it):
				seen[it] = true
				entries = append(entries, activeWorkEntry{
					kind:   activeWorkShell,
					item:   it,
					source: source,
				})
			case it.Kind == components.ItemTool && it.ToolTaskName != "" && it.ToolTaskStatus == "running" && !it.ToolDone:
				seen[it] = true
				name := it.ToolTaskName
				if name == "" {
					name = it.ToolName
				}
				activity := it.Activity
				if activity == "" {
					activity = strings.TrimSpace(it.ToolTaskPrompt)
				}
				entries = append(entries, activeWorkEntry{
					kind:      activeWorkTask,
					item:      it,
					agentID:   it.ToolTaskAgentID,
					name:      name,
					agentType: it.ToolTaskType,
					activity:  activity,
					source:    source,
				})
			case it.Kind == components.ItemSubagent && it.SubagentStatus == "running":
				seen[it] = true
				name := it.SubagentName
				if name == "" {
					name = it.AgentID
				}
				entries = append(entries, activeWorkEntry{
					kind:     activeWorkTask,
					item:     it,
					agentID:  it.AgentID,
					name:     name,
					activity: it.SubagentActivity,
					source:   source,
				})
			}
		}
	}
	addTranscript(a.main)
	subs := make([]*agentTranscript, 0, len(a.subs))
	for _, t := range a.subs {
		if t != nil && t != a.main {
			subs = append(subs, t)
		}
	}
	sort.Slice(subs, func(i, j int) bool {
		if subs[i].name != subs[j].name {
			return subs[i].name < subs[j].name
		}
		return subs[i].id < subs[j].id
	})
	for _, t := range subs {
		addTranscript(t)
	}
	return entries
}

func (a *App) refreshActiveWorkLocked() {
	if a.home == nil {
		return
	}
	entries := a.activeWorkEntriesLocked()
	shells := 0
	subagents := 0
	for _, e := range entries {
		if e.kind == activeWorkShell {
			shells++
		} else {
			subagents++
		}
	}
	a.home.StatusBar().SetActiveWork(shells, subagents)
	changed := shells != a.activeWorkShells || subagents != a.activeWorkTasks
	a.activeWorkShells = shells
	a.activeWorkTasks = subagents
	overlayOpen := a.activeWorkOverlayOpen()
	if overlayOpen {
		if m, ok := a.getOverlay().(*activeWorkModal); ok {
			if m.detail == nil && len(entries) == 0 {
				a.setOverlay(nil)
				changed = true
			}
		}
	}
	if changed || overlayOpen {
		a.requestRedraw()
	}
}

func (a *App) openActiveWorkModal() {
	a.chatMu.Lock()
	has := len(a.activeWorkEntriesLocked()) > 0
	a.chatMu.Unlock()
	if !has || a.getOverlay() != nil {
		return
	}
	a.setOverlay(newActiveWorkModal(a))
	a.requestRedraw()
}

func (a *App) activeWorkOverlayOpen() bool {
	_, ok := a.getOverlay().(*activeWorkModal)
	return ok
}

func (a *App) openActiveTaskTranscript(agentID string) {
	if agentID == "" {
		return
	}
	a.chatMu.Lock()
	t := a.subs[agentID]
	if t != nil {
		a.showTranscript(t)
		a.chat.SetBack(true)
	}
	a.chatMu.Unlock()
	if t != nil {
		a.setOverlay(nil)
		a.requestRedraw()
	}
}

func shellFullCommand(it *components.ChatItem) string {
	if it == nil {
		return ""
	}
	if it.ToolArgs != "" {
		var p struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal([]byte(it.ToolArgs), &p); err == nil && p.Command != "" {
			return p.Command
		}
	}
	cmd := it.ToolName
	if idx := strings.Index(cmd, ":"); idx >= 0 {
		cmd = cmd[idx+1:]
	}
	return cmd
}

func collapseActiveText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
