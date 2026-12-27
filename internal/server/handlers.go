package server

import (
	"context"
	"errors"
	"fmt"
	json "github.com/goccy/go-json"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/agent/agents"
	"github.com/peggco/pegg/internal/agent/attach"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/llm"
	runpkg "github.com/peggco/pegg/internal/run"
	"github.com/peggco/pegg/internal/session"
	"github.com/peggco/pegg/internal/utils/query"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{
		Status:  "ok",
		Version: config.AppVersion,
	})
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	s.llmMgr.WaitUntilReady()

	cfg := s.cfg
	if fresh, err := config.Load(); err == nil {
		cfg = fresh
	}
	s.llmMgr.EnsureProviders(r.Context(), cfg.Providers)

	type modelEntry struct {
		Provider string `json:"provider"`
		Model    any    `json:"model"`
	}

	var entries []modelEntry
	for _, p := range cfg.Providers {
		name := p.Provider
		if name == "" {
			name = p.Driver
		}
		if name == "" {
			continue
		}
		models, err := s.llmMgr.Models(name)
		if err != nil {
			continue
		}
		for _, m := range models {
			entries = append(entries, modelEntry{
				Provider: name,
				Model:    m,
			})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"models": entries,
	})
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	var req RunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Message == "" {
		writeError(w, http.StatusBadRequest, "message is required")
		return
	}

	orch, err := agents.New("orchestrator")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create agent")
		return
	}
	orch.Bus = s.bus

	prov, mdl, err := s.resolveModel(req.Provider, req.Model)
	if err != nil {
		writeError(w, http.StatusBadRequest, "model selection failed: "+err.Error())
		return
	}
	orch.SetModelProvider(mdl, prov)

	mode := agent.NormalizeMode(agent.Mode(req.Mode))
	if req.Mode == "" && req.SessionID != "" {
		if sess, err := s.sessions.Get(req.SessionID); err == nil {
			mode = agent.NormalizeMode(agent.Mode(sess.Mode))
		}
	}
	orch.SetMode(mode)
	if req.Mode != "" && req.SessionID != "" {
		_ = s.sessions.SetMode(req.SessionID, string(mode))
	}

	if len(req.Files) > 0 {
		atts, err := loadAttachments(req.Files)
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to load attachments: "+err.Error())
			return
		}
		orch.Attachments = atts
	}

	ctx, stop := signal.NotifyContext(r.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var history []llm.Message
	if req.SessionID == "" {
		dir, _ := os.Getwd()
		if s.fs != nil && s.fs.Root() != "" {
			dir = s.fs.Root()
		}
		sess, cerr := s.sessions.Create(session.CreateOptions{
			Provider:        prov.Name(),
			Model:           mdl.ID,
			ReasoningEffort: orch.ReasoningEffort,
			Mode:            string(mode),
			ProjectDir:      dir,
		})
		if cerr != nil {
			writeError(w, http.StatusInternalServerError, "create session: "+cerr.Error())
			return
		}
		req.SessionID = sess.ID
	}
	orch.SetSessionID(req.SessionID)
	msgs, err := s.sessions.Messages(req.SessionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if orch.SystemPrompt != "" {
		history = append(history, llm.SystemMessage(orch.SystemPrompt))
	}
	history = append(history, session.MessagesToLLM(msgs)...)
	s.bus.Publish(session.TopicSessionResume, session.SessionResume{
		AgentID:   orch.ID,
		SessionID: req.SessionID,
	})

	var lease *runpkg.Lease
	if s.runs != nil {
		baseSeq := 0
		if len(msgs) > 0 {
			for _, m := range msgs {
				if m.Seq > baseSeq {
					baseSeq = m.Seq
				}
			}
		}
		lease, err = s.runs.Claim(ctx, runpkg.ClaimRequest{
			SessionID: req.SessionID,
			AgentID:   orch.ID,
			AgentName: orch.Name,
			Provider:  prov.Name(),
			Model:     mdl.ID,
			BaseSeq:   baseSeq,
		})
		if err != nil {
			var busy *runpkg.BusyError
			if errors.As(err, &busy) {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error": "session is already running in another client",
					"run":   runInfo(busy.Run),
				})
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if req.Stream {
		s.handleRunStream(w, ctx, lease, orch, req.Message, history)
	} else {
		s.handleRunSync(w, ctx, lease, orch, req.Message, history)
	}
}

func runInfo(r *session.Run) map[string]any {
	if r == nil {
		return nil
	}
	return map[string]any{
		"id":             r.ID,
		"session_id":     r.SessionID,
		"state":          string(r.State),
		"agent_id":       r.AgentID,
		"agent_name":     r.AgentName,
		"provider":       r.Provider,
		"model":          r.Model,
		"base_seq":       r.BaseSeq,
		"owner_instance": r.OwnerInstance,
		"started_at":     r.StartedAt.Unix(),
	}
}

func (s *Server) handleRunStream(w http.ResponseWriter, ctx context.Context, lease *runpkg.Lease, orch *agent.Agent, message string, history []llm.Message) {
	sse, err := NewSSEWriter(w)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sse not supported")
		return
	}
	defer sse.Close()

	eventCh := make(chan agent.StreamEvent, 64)
	unsubscribed := make(chan struct{})

	go func() {
		defer close(unsubscribed)
		for ev := range eventCh {
			sseEvent := SSEEvent{Type: string(ev.Type)}
			switch ev.Type {
			case agent.StreamToken:
				sseEvent.Content = ev.Content
				sseEvent.Reasoning = ev.Reasoning
			case agent.StreamToolCall:
				if ev.ToolCall != nil {
					sseEvent.ToolName = ev.ToolCall.Function.Name
					sseEvent.ToolArgs = ev.ToolCall.Function.Arguments
				}
			case agent.StreamToolResult:
				if ev.ToolCall != nil {
					sseEvent.ToolName = ev.ToolCall.Function.Name
				}
				sseEvent.ToolOutput = ev.ToolOutput
			case agent.StreamToolOutput:
				sseEvent.ToolName = ev.ToolName
				sseEvent.ToolOutput = ev.ToolChunk
			case agent.StreamCompaction:
				sseEvent.Strategy = ev.Strategy
				sseEvent.Messages = ev.Messages
				sseEvent.Tokens = ev.Tokens
			case agent.StreamDone:
				sseEvent.Done = true
				if ev.Usage != nil {
					sseEvent.Usage = ev.Usage
				}
			}
			if err := sse.WriteEvent("agent", sseEvent); err != nil {
				return
			}
		}
	}()

	var result *agent.RunResult
	if s.runs != nil {
		result, err = s.runs.Stream(ctx, lease, orch, message, history, func(ev agent.StreamEvent) error {
			select {
			case eventCh <- ev:
			default:
			}
			return nil
		})
	} else if len(history) > 0 {
		result, err = orch.ResumeStream(ctx, message, history, func(ev agent.StreamEvent) error {
			select {
			case eventCh <- ev:
			default:
			}
			return nil
		})
	} else {
		result, err = orch.RunStream(ctx, message, func(ev agent.StreamEvent) error {
			select {
			case eventCh <- ev:
			default:
			}
			return nil
		})
	}

	close(eventCh)
	<-unsubscribed

	if err != nil {
		sse.WriteEvent("error", SSEEvent{Error: err.Error()})
		return
	}

	finalEvent := SSEEvent{Type: "done", Done: true}
	if result != nil {
		finalEvent.Usage = result.Usage
	}
	sse.WriteEvent("done", finalEvent)
}

func (s *Server) handleRunSync(w http.ResponseWriter, ctx context.Context, lease *runpkg.Lease, orch *agent.Agent, message string, history []llm.Message) {
	var result *agent.RunResult
	var err error

	if s.runs != nil {
		result, err = s.runs.Stream(ctx, lease, orch, message, history, func(ev agent.StreamEvent) error { return nil })
	} else if len(history) > 0 {
		result, err = orch.ResumeStream(ctx, message, history, func(ev agent.StreamEvent) error { return nil })
	} else {
		result, err = orch.RunStream(ctx, message, func(ev agent.StreamEvent) error { return nil })
	}

	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"output":        result.Output,
		"usage":         result.Usage,
		"iterations":    result.Iterations,
		"finish_reason": result.FinishReason,
	})
}

func (s *Server) resolveModel(provider, model string) (llm.Provider, llm.Model, error) {
	if s.llmMgr == nil {
		return nil, llm.Model{}, errors.New("llm manager unavailable")
	}
	s.llmMgr.WaitUntilReady()

	mode := llm.SelectModePreferred
	if model != "" {
		mode = llm.SelectModeExact
	}
	res := s.llmMgr.Select(llm.SelectRequest{
		Mode:     mode,
		Provider: provider,
		Model:    model,
	})
	if res.Err != nil {
		return nil, llm.Model{}, fmt.Errorf("model selection failed: %w", res.Err)
	}
	prov, err := s.llmMgr.Provider(res.Provider)
	if err != nil {
		return nil, llm.Model{}, fmt.Errorf("model selection failed: %w", err)
	}
	return prov, res.Model, nil
}

func loadAttachments(paths []string) ([]llm.Attachment, error) {
	var out []llm.Attachment
	for _, p := range paths {
		att, err := attach.FromPath(p)
		if err != nil {
			return nil, err
		}
		out = append(out, att)
	}
	return out, nil
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	page := 1
	size := 20
	if p := r.URL.Query().Get("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			page = v
		}
	}
	if sz := r.URL.Query().Get("size"); sz != "" {
		if v, err := strconv.Atoi(sz); err == nil && v > 0 && v <= 100 {
			size = v
		}
	}

	q := query.Query{
		Page: query.Page{Number: page, Size: size},
		Sort: []query.Sort{{Column: "updated_at", Dir: query.Desc}},
		Filters: []query.Filter{
			session.MainSessionsFilter(),
			{Column: "compaction_parent_id", Operator: query.OpEqual, Value: ""},
		},
		ExcludeEmpty: true,
	}

	sessions, total, err := s.sessions.List(q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list sessions")
		return
	}

	resp := ListSessionsResponse{
		Sessions: make([]SessionResponse, len(sessions)),
		Total:    total,
	}
	for i, sess := range sessions {
		resp.Sessions[i] = toSessionResponse(&sess)
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "session id is required")
		return
	}

	sess, err := s.sessions.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	writeJSON(w, http.StatusOK, toSessionResponse(sess))
}

func (s *Server) handleGetSessionMessages(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "session id is required")
		return
	}

	msgs, err := s.sessions.Messages(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	maxSeq := 0
	if raw := r.URL.Query().Get("max_seq"); raw != "" {
		if n, perr := strconv.Atoi(raw); perr == nil {
			maxSeq = n
		}
	}
	resp := make([]MessageResponse, 0, len(msgs))
	for i := range msgs {
		if maxSeq > 0 && msgs[i].Seq > maxSeq {
			continue
		}
		resp = append(resp, toMessageResponse(&msgs[i]))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"messages": resp,
	})
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "session id is required")
		return
	}

	if err := s.sessions.Delete(id); err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleSetSessionMode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "session id is required")
		return
	}

	var req SetModeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !agent.Mode(req.Mode).Valid() {
		writeError(w, http.StatusBadRequest, "invalid mode (want build, plan or auto)")
		return
	}

	if err := s.sessions.SetMode(id, string(agent.NormalizeMode(agent.Mode(req.Mode)))); err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	sess, err := s.sessions.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, toSessionResponse(sess))
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}
