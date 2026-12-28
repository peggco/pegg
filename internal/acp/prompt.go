package acp

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	json "github.com/goccy/go-json"

	"github.com/google/uuid"
	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/agent/attach"
	"github.com/peggco/pegg/internal/builtin/tools/shell"
	"github.com/peggco/pegg/internal/command"
	"github.com/peggco/pegg/internal/llm"
	runpkg "github.com/peggco/pegg/internal/run"
	"github.com/peggco/pegg/internal/session"
)

type SessionPromptParams struct {
	Meta      Meta           `json:"_meta,omitempty"`
	SessionId SessionId      `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

type SessionPromptResult struct {
	Meta       Meta       `json:"_meta,omitempty"`
	StopReason StopReason `json:"stopReason"`
}

type AutoRevertInfo struct {
	MessageID   string           `json:"messageId,omitempty"`
	Text        string           `json:"text,omitempty"`
	Attachments []AttachmentInfo `json:"attachments,omitempty"`
	Removed     int              `json:"removed,omitempty"`
	SnapshotID  string           `json:"snapshotId,omitempty"`
}

type promptState struct {
	sessionID  string
	textIDs    map[string]string
	thoughtID  map[string]string
	oldFiles   map[string]string
	toolOutput map[string]*strings.Builder

	toolPending map[string]map[string]bool

	taskNames map[string]string
	started   map[string]time.Time
	output    bool
}

func (s *Server) handleSessionPrompt(ctx context.Context, params json.RawMessage, id any) (any, error) {
	var req SessionPromptParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid session/prompt params"}
	}

	acpSess, ok := s.getSession(string(req.SessionId))
	if !ok {
		return nil, &RPCError{Code: ErrCodeResourceNotFound, Message: "session not found", Data: map[string]any{"sessionId": req.SessionId}}
	}
	if name, args, matched := command.Parse(extractPromptText(req.Prompt)); matched {
		if _, err := s.runACPCommand(ctx, acpSess, string(req.SessionId), name, args); err != nil {
			return nil, err
		}
		return SessionPromptResult{StopReason: StopReasonEndTurn}, nil
	}
	input, attachments, err := s.preparePrompt(ctx, acpSess, req.Prompt)
	if err != nil {
		return nil, err
	}
	if input == "" && len(attachments) == 0 {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "prompt contains no text, audio, or attachments"}
	}

	promptCtx, cancel := context.WithCancel(ctx)
	if s.clientSupportsTerminal() {
		promptCtx = shell.WithTerminalRunner(promptCtx, &acpTerminalRunner{
			server:    s,
			sessionID: string(req.SessionId),
			cwd:       acpSess.Cwd,
		})
	}
	if !acpSess.StartPrompt(promptCtx, cancel, id) {
		cancel()
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "a prompt is already running for this session"}
	}
	defer acpSess.ClearPrompt()

	if acpSess.Agent != nil && acpSess.PeggSessionID != "" {
		acpSess.Agent.SetSessionID(acpSess.PeggSessionID)
	}

	history, baseSeq := s.loadPromptHistory(acpSess)
	resultOut := SessionPromptResult{StopReason: StopReasonEndTurn}
	nextInput, nextAttachments := input, attachments
	first := true

	for {
		if !first && promptCtx.Err() != nil {
			resultOut.StopReason = StopReasonCancelled
			break
		}
		startedAt := time.Now()
		curInput, curAttachments := nextInput, nextAttachments
		if acpSess.Agent != nil {
			acpSess.Agent.Attachments = nextAttachments
		}

		var lease *runpkg.Lease
		if s.runs != nil && acpSess.PeggSessionID != "" {
			var claimErr error
			lease, claimErr = s.runs.Claim(promptCtx, runpkg.ClaimRequest{
				SessionID: acpSess.PeggSessionID,
				AgentID:   acpSess.Agent.ID,
				AgentName: acpSess.Agent.Name,
				Provider:  acpSess.Provider,
				Model:     acpSess.Model,
				BaseSeq:   baseSeq,
			})
			if claimErr != nil {
				var busy *runpkg.BusyError
				if errors.As(claimErr, &busy) {
					return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "session is already running in another client"}
				}
				return nil, &RPCError{Code: ErrCodeInternal, Message: claimErr.Error()}
			}
			if lease != nil {
				acpSess.SetPromptRun(lease.ID())
			}
		}

		state := &promptState{
			sessionID:  string(req.SessionId),
			textIDs:    make(map[string]string),
			thoughtID:  make(map[string]string),
			oldFiles:   make(map[string]string),
			toolOutput: make(map[string]*strings.Builder),
		}

		eventCh := make(chan agent.StreamEvent, 256)
		streamDone := make(chan struct{})
		go func() {
			defer close(streamDone)
			for ev := range eventCh {
				s.handleStreamEvent(state, acpSess, ev)
			}
		}()

		stream := func(ev agent.StreamEvent) error {
			select {
			case eventCh <- ev:
			case <-promptCtx.Done():
				return promptCtx.Err()
			}
			return nil
		}

		var result *agent.RunResult
		var runErr error
		if s.runs != nil {
			result, runErr = s.runs.Stream(promptCtx, lease, acpSess.Agent, nextInput, history, stream)
		} else if len(history) > 0 {
			result, runErr = acpSess.Agent.ResumeStream(promptCtx, nextInput, history, stream)
		} else {
			result, runErr = acpSess.Agent.RunStream(promptCtx, nextInput, stream)
		}

		close(eventCh)
		<-streamDone
		if acpSess.Agent != nil {
			acpSess.Agent.Attachments = nil
		}

		if result != nil && result.Usage.TotalTokens > 0 {
			s.notify(state.sessionID, SessionUpdate{
				SessionUpdate: "usage_update",
				Used:          uint64(result.Usage.TotalTokens),
				Size:          s.contextSize(),
				Cost:          &Cost{Amount: result.Usage.Cost, Currency: "USD"},
			})
		}

		stopReason := StopReasonEndTurn
		if runErr != nil {
			if promptCtx.Err() != nil {
				stopReason = StopReasonCancelled
			} else {
				s.notifyNotice(state.sessionID, NoticeError, "Run failed", runErr.Error())
			}
		} else if result != nil && result.FinishReason == llm.FinishReasonLength {
			stopReason = StopReasonMaxTokens
		}

		resultOut = SessionPromptResult{StopReason: stopReason}
		if lease != nil {
			resultOut.Meta = Meta{"com.pegg/runId": lease.ID()}
		}
		cancelled := promptCtx.Err() != nil || stopReason == StopReasonCancelled
		if cancelled && session.ShouldAutoRevertInterrupt(state.output, time.Since(startedAt)) {
			if info := s.autoRevertPrompt(acpSess, baseSeq, curInput, curAttachments); info != nil {
				if resultOut.Meta == nil {
					resultOut.Meta = Meta{}
				}
				resultOut.Meta["com.pegg/autoRevert"] = info
			}
		}

		if runErr != nil || promptCtx.Err() != nil || stopReason == StopReasonCancelled {
			break
		}
		if acpSess.PeggSessionID == "" {
			break
		}
		item, popErr := s.sessions.PopQueued(acpSess.PeggSessionID)
		if popErr != nil || item == nil {
			break
		}
		blocks := parseQueueBlocks(item.Prompt)
		qInput, qAttachments, prepErr := s.preparePrompt(promptCtx, acpSess, blocks)
		if prepErr != nil || (qInput == "" && len(qAttachments) == 0) {
			s.restoreQueueItem(acpSess.PeggSessionID, item)
			if prepErr != nil {
				s.notifyNotice(state.sessionID, NoticeError, "Queued message failed", prepErr.Error())
			}
			break
		}
		s.notifyUserMessage(state.sessionID, qInput, qAttachments)
		nextInput, nextAttachments = qInput, qAttachments
		first = false
		if result != nil && len(result.History) > 0 {
			history = result.History
		}
		baseSeq = s.maxMessageSeq(acpSess.PeggSessionID)
	}
	return resultOut, nil
}

func (s *Server) autoRevertPrompt(acpSess *ACPSession, baseSeq int, text string, attachments []llm.Attachment) *AutoRevertInfo {
	if s.sessions == nil || acpSess == nil || acpSess.PeggSessionID == "" {
		return nil
	}
	info := &AutoRevertInfo{Text: text, Attachments: attachmentInfos(attachments)}
	msg, ok := s.sessions.UserMessageAfter(acpSess.PeggSessionID, baseSeq)
	if !ok {
		return info
	}
	info.MessageID = msg.ID
	snapshotID, removed, err := s.sessions.RevertFrom(acpSess.PeggSessionID, msg.ID)
	if err != nil {
		if s.log != nil {
			s.log.Fwarn("acp: auto-revert session %s message %s: %v", acpSess.PeggSessionID, msg.ID, err)
		}
		return info
	}
	info.SnapshotID = snapshotID
	info.Removed = len(removed)
	if s.log != nil {
		s.log.Finfo("acp: auto-reverted session %s from message %s (%d removed)", acpSess.PeggSessionID, msg.ID, len(removed))
	}
	return info
}

func (s *Server) loadPromptHistory(acpSess *ACPSession) ([]llm.Message, int) {
	if acpSess == nil || acpSess.PeggSessionID == "" || s.sessions == nil {
		return nil, 0
	}
	msgs, err := s.sessions.Messages(acpSess.PeggSessionID)
	if err != nil || len(msgs) == 0 {
		return nil, 0
	}
	baseSeq := 0
	for _, m := range msgs {
		if m.Seq > baseSeq {
			baseSeq = m.Seq
		}
	}
	var history []llm.Message
	if acpSess.Agent != nil && acpSess.Agent.SystemPrompt != "" {
		history = append(history, llm.SystemMessage(acpSess.Agent.SystemPrompt))
	}
	history = append(history, session.MessagesToLLM(msgs)...)
	if acpSess.Agent != nil {
		s.bus.Publish(session.TopicSessionResume, session.SessionResume{
			AgentID:   acpSess.Agent.ID,
			SessionID: acpSess.PeggSessionID,
		})
	}
	return history, baseSeq
}

func (s *Server) maxMessageSeq(sessionID string) int {
	if s.sessions == nil || sessionID == "" {
		return 0
	}
	msgs, err := s.sessions.Messages(sessionID)
	if err != nil {
		return 0
	}
	max := 0
	for _, m := range msgs {
		if m.Seq > max {
			max = m.Seq
		}
	}
	return max
}

func (s *Server) notifyUserMessage(sessionID, text string, attachments []llm.Attachment) {
	atts := attachmentInfos(attachments)
	m := Meta{}
	if len(atts) > 0 {
		m["com.pegg/attachments"] = atts
	}
	s.notify(sessionID, SessionUpdate{
		SessionUpdate: "user_message_chunk",
		MessageID:     MessageId(uuid.NewString()),
		Content:       &ContentBlock{Type: "text", Text: text},
		Meta:          m,
	})
}

func (s *Server) contextSize() uint64 {
	return 200000
}

func (s *Server) preparePrompt(ctx context.Context, acpSess *ACPSession, blocks []ContentBlock) (string, []llm.Attachment, error) {
	var parts []string
	var attachments []llm.Attachment

	for _, b := range blocks {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		case "image":
			if strings.TrimSpace(b.Data) == "" {
				continue
			}
			mediaType := defaultMime(b.MimeType, "image/png")
			att, err := attach.FromBase64Media(blockFileName(b, attach.NameForMediaType(mediaType)), mediaType, b.Data)
			if err != nil {
				return "", nil, err
			}
			attachments = append(attachments, att)
		case "audio":
			if b.Data != "" {
				mediaType := defaultMime(b.MimeType, "audio/webm")
				att, err := attach.FromBase64Media(blockFileName(b, attach.NameForMediaType(mediaType)), mediaType, b.Data)
				if err != nil {
					return "", nil, err
				}
				attachments = append(attachments, att)
				continue
			}
			text, err := s.transcribeAudioBlocks(ctx, []ContentBlock{b})
			if err != nil {
				return "", nil, err
			}
			if strings.TrimSpace(text) != "" {
				parts = append(parts, text)
			}
		case "resource":
			if b.Resource == nil {
				continue
			}
			r := b.Resource
			name := blockFileName(b, resourceName(r.URI))
			mediaType := defaultMime(r.MimeType, b.MimeType)
			switch {
			case r.Blob != "":
				att, err := attach.FromBase64Media(name, mediaType, r.Blob)
				if err != nil {
					return "", nil, err
				}
				attachments = append(attachments, att)
			case r.Text != "":
				att, err := attach.FromBytesMedia(name, mediaType, []byte(r.Text))
				if err != nil {
					return "", nil, err
				}
				attachments = append(attachments, att)
			}
		case "resource_link":
			if att, ok := attachmentFromLink(b); ok {
				attachments = append(attachments, att)
				continue
			}
			if b.URI != "" {
				parts = append(parts, fmt.Sprintf("Referenced file: %s", b.URI))
			}
		}
	}

	return strings.Join(parts, "\n\n"), attachments, nil
}

func blockFileName(b ContentBlock, fallback string) string {
	if name := strings.TrimSpace(b.Name); name != "" {
		return filepath.Base(name)
	}
	return fallback
}

func attachmentFromLink(b ContentBlock) (llm.Attachment, bool) {
	path := localPath(b.URI)
	if path == "" {
		return llm.Attachment{}, false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return llm.Attachment{}, false
	}
	att, err := attach.FromPath(path)
	if err != nil {
		return llm.Attachment{}, false
	}
	if name := strings.TrimSpace(b.Name); name != "" {
		att.FileName = filepath.Base(name)
	}
	if mt := strings.TrimSpace(b.MimeType); mt != "" {
		att.MediaType = mt
		att.Type = attach.Kind(mt)
	}
	return att, true
}

func localPath(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	if strings.HasPrefix(uri, "file://") {
		parsed, err := url.Parse(uri)
		if err != nil {
			return ""
		}
		path := parsed.Path
		if path == "" {
			path = parsed.Opaque
		}
		if runtime.GOOS == "windows" && len(path) > 2 && path[0] == '/' && path[2] == ':' {
			path = path[1:]
		}
		return path
	}
	if strings.Contains(uri, "://") {
		return ""
	}
	if filepath.IsAbs(uri) {
		return uri
	}
	return ""
}

func defaultMime(got, fallback string) string {
	if strings.TrimSpace(got) == "" {
		return fallback
	}
	return got
}

func resourceName(uri string) string {
	if uri == "" {
		return "attachment"
	}
	name := filepath.Base(uri)
	if name == "." || name == "/" {
		return "attachment"
	}
	return name
}

func (s *Server) handleStreamEvent(st *promptState, acpSess *ACPSession, ev agent.StreamEvent) {
	agentID := ev.AgentID
	agentName := ev.AgentName
	if agentID == "" {
		agentID = "orchestrator"
	}
	meta := Meta{"com.pegg/agentId": agentID}
	if agentName != "" {
		meta["com.pegg/agentName"] = agentName
	}

	switch ev.Type {
	case agent.StreamReasoning:
		if strings.TrimSpace(ev.Reasoning) == "" {
			return
		}
		st.output = true
		id := st.thoughtID[agentID]
		if id == "" {
			id = "thought-" + uuid.NewString()
			st.thoughtID[agentID] = id
		}
		s.notify(st.sessionID, SessionUpdate{
			SessionUpdate: "agent_thought_chunk",
			MessageID:     MessageId(id),
			Content:       &ContentBlock{Type: "text", Text: ev.Reasoning},
			Meta:          meta,
		})
	case agent.StreamToken:
		if ev.Content == "" {
			return
		}
		st.output = true
		id := st.textIDs[agentID]
		if id == "" {
			id = uuid.NewString()
			st.textIDs[agentID] = id
		}
		s.notify(st.sessionID, SessionUpdate{
			SessionUpdate: "agent_message_chunk",
			MessageID:     MessageId(id),
			Content:       &ContentBlock{Type: "text", Text: ev.Content},
			Meta:          meta,
		})
	case agent.StreamUserMessage:
		if strings.TrimSpace(ev.Content) == "" && len(ev.Attachments) == 0 {
			return
		}
		s.notifyUserMessage(st.sessionID, ev.Content, ev.Attachments)
	case agent.StreamToolCall:
		if ev.ToolCall == nil {
			return
		}
		st.output = true
		call := ev.ToolCall
		args := parseArgs(call.Function.Arguments)
		delete(st.textIDs, agentID)
		delete(st.thoughtID, agentID)
		if path, ok := toolPath(args); ok && isEditTool(call.Function.Name) {
			if content, err := os.ReadFile(absPath(acpSess.Cwd, path)); err == nil {
				st.oldFiles[call.ID] = string(content)
			}
		}
		s.notify(st.sessionID, SessionUpdate{
			SessionUpdate: "tool_call",
			ToolCallID:    ToolCallId(call.ID),
			Title:         toolTitle(call.Function.Name, args),
			Name:          call.Function.Name,
			Kind:          toolKind(call.Function.Name),
			Status:        string(ToolCallPending),
			RawInput:      args,
			Locations:     toolLocations(acpSess.Cwd, args),
			Meta:          meta,
		})
		if call.Function.Name == "todowrite" {
			if entries, ok := planEntries(args); ok {
				s.notify(st.sessionID, SessionUpdate{
					SessionUpdate: "plan",
					Entries:       entries,
					Meta:          meta,
				})
			}
		}
	case agent.StreamToolOutput:
		if ev.ToolCallID == "" || ev.ToolChunk == "" {
			return
		}
		st.output = true
		buf := st.toolOutput[ev.ToolCallID]
		if buf == nil {
			buf = &strings.Builder{}
			st.toolOutput[ev.ToolCallID] = buf
		}
		buf.WriteString(ev.ToolChunk)
		s.notify(st.sessionID, SessionUpdate{
			SessionUpdate: "tool_call_update",
			ToolCallID:    ToolCallId(ev.ToolCallID),
			Name:          ev.ToolName,
			Status:        string(ToolCallInProgress),
			RawOutput:     truncate(buf.String(), 128*1024),
			Meta:          meta,
		})
	case agent.StreamToolResult:
		if ev.ToolCall == nil {
			return
		}
		st.output = true
		call := ev.ToolCall
		args := parseArgs(call.Function.Arguments)
		status := ToolCallCompleted
		errText := ""
		if ev.ToolErr != nil {
			status = ToolCallFailed
			errText = ev.ToolErr.Error()
		}
		m := Meta{"com.pegg/agentId": agentID}
		if agentName != "" {
			m["com.pegg/agentName"] = agentName
		}
		if errText != "" {
			m["com.pegg/error"] = errText
		}
		if atts := fileAttachments(ev.ToolAttachments); len(atts) > 0 {
			m["com.pegg/attachments"] = atts
		}
		update := SessionUpdate{
			SessionUpdate: "tool_call_update",
			ToolCallID:    ToolCallId(call.ID),
			Name:          call.Function.Name,
			Status:        string(status),
			RawOutput:     truncate(ev.ToolOutput, 128*1024),
			Meta:          m,
		}
		if status == ToolCallCompleted {
			if path, ok := toolPath(args); ok && isEditTool(call.Function.Name) {
				newContent, _ := os.ReadFile(absPath(acpSess.Cwd, path))
				oldContent, hadOld := st.oldFiles[call.ID]
				if hadOld || len(newContent) > 0 {
					old := truncate(oldContent, 2*1024*1024)
					update.Content = []ToolCallContent{{
						Type: "diff",
						Diff: &Diff{
							Path:    path,
							OldText: &old,
							NewText: truncate(string(newContent), 2*1024*1024),
						},
					}}
					update.Locations = []ToolCallLocation{{Path: absPath(acpSess.Cwd, path)}}
				}
			}
		}
		s.notify(st.sessionID, update)
		delete(st.toolOutput, call.ID)
	case agent.StreamCompaction:
		s.emitCompaction(st.sessionID, meta, ev)
	}
}

func (s *Server) emitCompaction(sessionID string, meta Meta, ev agent.StreamEvent) {
	summary := fmt.Sprintf("[Context compacted (%s) — %d messages, %d tokens]", ev.Strategy, ev.Messages, ev.Tokens)
	if s.clientSupportsCompaction() {
		id := CompactionId("cmp-" + uuid.NewString())
		s.notify(sessionID, SessionUpdate{
			SessionUpdate: "compaction_update",
			CompactionId:  id,
			Status:        string(CompactionCompleted),
			Summary:       []ContentBlock{{Type: "text", Text: summary}},
			Meta:          meta,
		})
		return
	}
	s.notify(sessionID, SessionUpdate{
		SessionUpdate: "agent_message_chunk",
		MessageID:     MessageId(uuid.NewString()),
		Content:       &ContentBlock{Type: "text", Text: summary},
		Meta:          meta,
	})
}

func (s *Server) clientSupportsCompaction() bool {
	caps := s.clientCapabilities()
	return caps != nil && caps.Session != nil && caps.Session.Compaction != nil
}

func (s *Server) clientSupportsNotices() bool {
	caps := s.clientCapabilities()
	return caps != nil && caps.Session != nil && caps.Session.Notices != nil
}

func (s *Server) notifyNotice(sessionID string, severity NoticeSeverity, title, description string) {
	if s.clientSupportsNotices() {
		s.notify(sessionID, SessionUpdate{
			SessionUpdate: "notice",
			Severity:      severity,
			Title:         title,
			Description:   description,
		})
		return
	}
	text := title
	if description != "" {
		text += ": " + description
	}
	s.notify(sessionID, SessionUpdate{
		SessionUpdate: "agent_message_chunk",
		MessageID:     MessageId(uuid.NewString()),
		Content:       &ContentBlock{Type: "text", Text: text},
	})
}

func extractPromptText(blocks []ContentBlock) string {
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			return b.Text
		}
	}
	return ""
}

func parseArgs(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return map[string]any{"raw": raw}
	}
	return out
}

func stringArg(args map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := args[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func toolPath(args map[string]any) (string, bool) {
	p := stringArg(args, "filePath", "file_path", "path", "file", "target")
	if p == "" {
		return "", false
	}
	return p, true
}

func absPath(cwd, p string) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if cwd == "" {
		return filepath.Clean(p)
	}
	return filepath.Join(cwd, p)
}

func isEditTool(name string) bool {
	switch name {
	case "write", "edit":
		return true
	default:
		return false
	}
}

func toolKind(name string) ToolKind {
	switch name {
	case "read", "list":
		return ToolKindRead
	case "write", "edit":
		return ToolKindEdit
	case "glob", "grep", "searchskill":
		return ToolKindSearch
	case "bash":
		return ToolKindExecute
	case "webfetch", "websearch":
		return ToolKindFetch
	case "task", "taskstatus", "todowrite", "todoread":
		return ToolKindThink
	case "enterplanmode", "exitplanmode":
		return ToolKindSwitchMode
	default:
		return ToolKindOther
	}
}

func toolTitle(name string, args map[string]any) string {
	switch name {
	case "bash":
		if cmd := stringArg(args, "command"); cmd != "" {
			return "bash: " + truncate(cmd, 120)
		}
	case "read", "write", "edit", "list":
		if p := stringArg(args, "filePath", "file_path", "path"); p != "" {
			return name + ": " + p
		}
	case "grep", "glob", "searchskill":
		if p := stringArg(args, "pattern", "query"); p != "" {
			return name + ": " + p
		}
	case "task":
		if p := stringArg(args, "name", "description"); p != "" {
			return "task: " + p
		}
	case "webfetch", "websearch":
		if p := stringArg(args, "url", "query"); p != "" {
			return name + ": " + truncate(p, 120)
		}
	}
	return name
}

func toolLocations(cwd string, args map[string]any) []ToolCallLocation {
	p, ok := toolPath(args)
	if !ok {
		return nil
	}
	line := 0
	if v, ok := args["line"].(float64); ok {
		line = int(v)
	}
	loc := ToolCallLocation{Path: absPath(cwd, p)}
	if line > 0 {
		loc.Line = &line
	}
	return []ToolCallLocation{loc}
}

func planEntries(args map[string]any) ([]PlanEntry, bool) {
	raw, ok := args["todos"]
	if !ok {
		return nil, false
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]PlanEntry, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		title, _ := m["title"].(string)
		status, _ := m["status"].(string)
		priority, _ := m["priority"].(string)
		if title == "" {
			continue
		}
		out = append(out, PlanEntry{Content: title, Status: status, Priority: priority})
	}
	return out, true
}

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "\n…[truncated]"
}
