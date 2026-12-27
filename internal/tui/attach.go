package tui

import (
	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/builtin/middlewares/compaction"
	"github.com/peggco/pegg/internal/live"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/tui/page/settings"
)

func messagesUpTo(msgs []session.Message, maxSeq int) []session.Message {
	out := make([]session.Message, 0, len(msgs))
	for _, m := range msgs {
		if m.Seq <= maxSeq {
			out = append(out, m)
		}
	}
	return out
}

func (a *App) beginSessionFollow(info settings.SessionInfo) {
	hasLive := a.deps.Live != nil
	if hasLive {
		a.followActive.Store(true)
	}
	a.stopAttachInternal(!hasLive)
	a.clearIdleQueue(info.ID)
	var (
		snapshot []live.Event
		since    int64
		active   *session.Run
	)
	if a.deps.Live != nil {
		events, seq, err := a.deps.Live.SnapshotSession(info.ID, true)
		if err == nil {
			snapshot = events
			since = seq
			for i := range events {
				if events[i].Type == live.EventRunStarted && events[i].Run.State == session.RunStateRunning {
					r := events[i].Run
					active = &r
				}
			}
		}
	}
	if active != nil {
		info.Messages = messagesUpTo(info.Messages, active.BaseSeq)
	}

	a.chatMu.Lock()
	if a.revertSessionID != "" && info.ID != a.revertSessionID {
		a.clearRevertLocked()
	}
	a.mode = agent.NormalizeMode(agent.Mode(info.Mode))
	a.reasoningEffort = info.ReasoningEffort
	if a.deps.LLM != nil && info.Provider != "" && info.Model != "" {
		if res := a.deps.LLM.SelectNow(llm.SelectRequest{
			Mode:     llm.SelectModeExact,
			Provider: info.Provider,
			Model:    info.Model,
		}); res.Err == nil {
			a.model = selectedModel{provider: res.Provider, model: res.Model}
		}
	}
	rt := a.runtimeForLocked(info.ID)
	a.session = &activeSession{info: info, viewID: info.ID}
	a.agentCancel = nil
	a.agentLease = nil
	a.running = false
	if rt != nil {
		if info.ID != "" {
			rt.agent.SetSessionID(info.ID)
		}
		rt.mode = a.mode
		rt.reasoningEffort = a.reasoningEffort
		rt.model = a.model
		a.agent = rt.agent
		a.agentCancel = rt.cancel
		a.agentLease = rt.lease
		a.running = rt.running
	}
	a.resetTranscriptsLocked()
	if a.agent != nil {
		a.viewID = a.agent.ID
	} else {
		a.viewID = ""
	}
	if a.agent != nil {
		a.agent.SetMode(a.mode)
	}
	a.loadSessionIntoChatLocked()
	if rt != nil {
		rt.history = a.history
	}
	a.refreshHomeLocked()
	a.chatMu.Unlock()

	if hasLive {
		sub := a.deps.Live.SubscribeSession(info.ID, true, since)
		a.chatMu.Lock()
		a.attachCancel = sub.Close
		a.followSessionID = info.ID
		a.followAliases = nil
		a.followGen++
		gen := a.followGen
		a.chatMu.Unlock()
		go a.consumeFollow(info.ID, gen, snapshot, sub)
	}
	a.reloadQueue(info.ID)
	a.requestRedraw()
}

func (a *App) ensureFollow(sessionID string) {
	if a.deps.Live == nil || sessionID == "" {
		return
	}
	a.chatMu.Lock()
	if a.followSessionID == sessionID && a.attachCancel != nil {
		a.chatMu.Unlock()
		a.followActive.Store(true)
		return
	}
	a.chatMu.Unlock()

	prevGate := a.followActive.Swap(true)
	snapshot, since, err := a.deps.Live.SnapshotSession(sessionID, true)
	if err != nil {
		if !prevGate {
			a.followActive.Store(false)
		}
		return
	}
	sub := a.deps.Live.SubscribeSession(sessionID, true, since)

	a.chatMu.Lock()
	old := a.attachCancel
	a.attachCancel = sub.Close
	a.followSessionID = sessionID
	a.followAliases = nil
	a.followGen++
	gen := a.followGen
	a.chatMu.Unlock()
	if old != nil {
		old()
	}
	a.followActive.Store(true)
	go a.consumeFollow(sessionID, gen, snapshot, sub)
}

func (a *App) consumeFollow(sessionID string, gen int, snapshot []live.Event, sub *live.Subscription) {
	defer sub.Close()
	for i := range snapshot {
		if a.ctx.Err() != nil {
			return
		}
		a.handleFollowEvent(sessionID, gen, snapshot[i])
	}
	for {
		select {
		case <-a.ctx.Done():
			return
		case e, ok := <-sub.C:
			if !ok {
				return
			}
			a.handleFollowEvent(sessionID, gen, e)
		}
	}
}

func (a *App) handleFollowEvent(sessionID string, gen int, e live.Event) {
	a.chatMu.Lock()
	current := a.followSessionID == sessionID && a.followGen == gen
	a.chatMu.Unlock()
	if !current {
		return
	}
	switch e.Type {
	case live.EventRunStarted:
		a.beginAttachedRun(e.Run)
	case live.EventRunEvent:
		a.handleAttachedEvent(e.Journal, e.Run.AgentID)
	case live.EventRunFinished:
		a.finishAttach(e.Run.SessionID, e.Run.ID)
	}
}

func (a *App) beginAttachedRun(r session.Run) {
	a.chatMu.Lock()
	if a.main != nil {
		a.main.assistant = nil
		a.main.thinking = nil
		a.main.done = false
		a.main.err = ""
	}
	a.attachRunID = r.ID
	a.attachAgentID = r.AgentID
	a.attachOwner = r.OwnerInstance
	a.running = true
	a.refreshHomeLocked()
	a.chatMu.Unlock()
	a.requestRedraw()
}

func (a *App) stopAttach() {
	a.followActive.Store(true)
	a.stopAttachInternal(true)
}

func (a *App) stopAttachInternal(clearGate bool) {
	a.chatMu.Lock()
	cancel := a.attachCancel
	wasAttached := a.attachRunID != ""
	a.attachCancel = nil
	a.attachRunID = ""
	a.attachAgentID = ""
	a.attachOwner = ""
	a.followSessionID = ""
	a.followAliases = nil
	a.followGen++
	if wasAttached {
		a.running = false
	}
	a.refreshHomeLocked()
	a.chatMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if wasAttached {
		a.requestRedraw()
	}
	if clearGate {
		a.followActive.Store(false)
	}
}

func (a *App) finishAttach(sessionID, runID string) {
	if a.deps.Sessions == nil || sessionID == "" {
		return
	}
	sess, err := a.deps.Sessions.LatestInChain(sessionID)
	if err != nil {
		sess, err = a.deps.Sessions.Get(sessionID)
		if err != nil {
			return
		}
	}
	msgs, err := a.deps.Sessions.Messages(sess.ID)
	if err != nil {
		return
	}

	newRunActive := false
	if a.deps.Runs != nil {
		for _, id := range []string{sessionID, sess.ID} {
			if id == "" {
				continue
			}
			if active, aerr := a.deps.Runs.Active(id); aerr == nil && active != nil &&
				active.State == session.RunStateRunning && active.ID != runID {
				newRunActive = true
				break
			}
		}
	}

	a.chatMu.Lock()
	reloadID := ""
	finishedAttached := a.attachRunID == runID
	if finishedAttached {
		a.attachRunID = ""
		a.attachAgentID = ""
		a.attachOwner = ""
	}
	if a.session != nil && a.session.info.ID == sessionID {
		oldID := a.session.info.ID
		a.session.info.ID = sess.ID
		reloadID = sess.ID
		agentID := ""
		if a.agent != nil {
			agentID = a.agent.ID
		}
		a.remapRuntimeLocked(oldID, sess.ID, agentID)
		a.session.info.CompactionParentID = sess.CompactionParentID
		a.session.viewID = sess.ID
		a.session.info.Title = sess.Title
		a.session.info.Provider = sess.Provider
		a.session.info.Model = sess.Model
		a.session.info.Mode = sess.Mode
		a.session.info.ReasoningEffort = sess.ReasoningEffort
		a.session.info.Usage = sess.Usage
		a.session.info.Messages = msgs
		if newRunActive {
			a.seedHistoryFromSessionLocked()
		} else {
			a.running = false
			a.loadSessionIntoChatLocked()
		}
	} else if !newRunActive {
		a.running = false
	}
	if finishedAttached || reloadID != "" {
		a.reconcileSubTranscriptsLocked()
	}
	a.refreshHomeLocked()
	a.chatMu.Unlock()
	if reloadID != "" {
		a.reloadQueue(reloadID)
	}
	a.requestRedraw()
}

func (a *App) handleAttachedEvent(e session.RunEvent, mainAgentID string) {
	if a.agent == nil {
		return
	}
	if e.Type == session.RunEventAskResolved {
		a.postUI(a.resetAsk)
		return
	}
	ev, ok := live.DecodeAgentEvent(e)
	if !ok {
		return
	}
	if ev.AgentID == mainAgentID {
		ev.AgentID = a.agent.ID
	}
	if ev.ParentAgentID == mainAgentID {
		ev.ParentAgentID = a.agent.ID
	}

	switch ev.Type {
	case session.AgentEventInput:
		a.onAgentInput(agent.AgentInput{
			AgentID:     ev.AgentID,
			AgentName:   ev.AgentName,
			Input:       ev.Input,
			Attachments: ev.Attachments,
		}, true)
	case session.AgentEventStarted:
		a.onAgentStarted(agent.AgentStarted{
			AgentID:         ev.AgentID,
			AgentName:       ev.AgentName,
			DisplayName:     ev.DisplayName,
			ParentAgentID:   ev.ParentAgentID,
			Model:           llm.Model{ID: ev.Model},
			ReasoningEffort: ev.ReasoningEffort,
		}, true)
	case session.AgentEventToken:
		a.onAgentToken(agent.AgentToken{
			AgentID:   ev.AgentID,
			AgentName: ev.AgentName,
			Content:   ev.Content,
			Reasoning: ev.Reasoning,
		}, true)
	case session.AgentEventMessage:
		a.onAgentMessage(agent.AgentMessage{
			AgentID:   ev.AgentID,
			AgentName: ev.AgentName,
			Message:   ev.Message,
		}, true)
	case session.AgentEventToolCall:
		a.onAgentToolCall(agent.AgentToolCall{
			AgentID:   ev.AgentID,
			AgentName: ev.AgentName,
			Call:      ev.ToolCall,
		}, true)
	case session.AgentEventToolResult:
		toolErr := error(nil)
		if ev.ToolError != "" {
			toolErr = errString(ev.ToolError)
		}
		a.onAgentToolResult(agent.AgentToolResult{
			AgentID:   ev.AgentID,
			AgentName: ev.AgentName,
			CallID:    ev.CallID,
			ToolName:  ev.ToolName,
			Output:    ev.ToolOutput,
			Err:       toolErr,
			Duration:  ev.ToolDuration,
		}, true)
	case session.AgentEventUsage:
		a.onAgentUsage(agent.AgentUsage{AgentID: ev.AgentID, AgentName: ev.AgentName, Usage: ev.Usage}, true)
	case session.AgentEventAsk:
		a.onAgentAsk(agent.AgentAsk{
			AgentID:   ev.AgentID,
			AgentName: ev.AgentName,
			RequestID: ev.RequestID,
			Questions: ev.Questions,
		}, true)
	case session.AgentEventFinished:
		a.onAgentFinished(agent.AgentFinished{
			AgentID:      ev.AgentID,
			AgentName:    ev.AgentName,
			Output:       ev.Output,
			Usage:        ev.Usage,
			Iterations:   ev.Iterations,
			FinishReason: ev.FinishReason,
		}, true)
	case session.AgentEventError:
		if ev.ToolError != "" {
			a.onAgentError(agent.AgentError{
				AgentID:   ev.AgentID,
				AgentName: ev.AgentName,
				Err:       errString(ev.ToolError),
			}, true)
		}
	case session.AgentEventErrorMessage:
		a.onErrorMessage(agent.ErrorMessage{AgentID: ev.AgentID, AgentName: ev.AgentName, Message: ev.ToolError}, true)
	case session.AgentEventCompaction:
		a.onCompactionFinished(compaction.Event{
			AgentID:   ev.AgentID,
			AgentName: ev.AgentName,
			Strategy:  ev.Strategy,
			Messages:  ev.Messages,
			Tokens:    ev.Tokens,
		}, true)
	}
}

type stringError string

func (e stringError) Error() string { return string(e) }

func errString(s string) error { return stringError(s) }
