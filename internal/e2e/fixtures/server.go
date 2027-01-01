package fixtures

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/decision"
)

type RequestRecord struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body"`
}

type Server struct {
	state *serverState
	ts    *httptest.Server
}

func NewServer() *Server {
	state := newState(nil)
	ts := httptest.NewServer(state)
	return &Server{state: state, ts: ts}
}

func NewHandler() http.Handler {
	return newState(nil)
}

func NewHandlerWithLog(w io.Writer) http.Handler {
	return newState(w)
}

func (s *Server) URL() string {
	if s == nil || s.ts == nil {
		return ""
	}
	return s.ts.URL
}

func (s *Server) Close() {
	if s == nil || s.ts == nil {
		return
	}
	s.ts.Close()
}

func (s *Server) Requests() []RequestRecord {
	if s == nil || s.state == nil {
		return []RequestRecord{}
	}
	return s.state.Requests()
}

func (s *Server) ResetRequests() {
	if s == nil || s.state == nil {
		return
	}
	s.state.ResetRequests()
}

type serverState struct {
	mu         sync.Mutex
	requests   []RequestRecord
	logWriter  io.Writer
	errorCount atomic.Int64
}

func newState(logWriter io.Writer) *serverState {
	return &serverState{requests: make([]RequestRecord, 0, 8), logWriter: logWriter}
}

func (s *serverState) Requests() []RequestRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RequestRecord, len(s.requests))
	copy(out, s.requests)
	return out
}

func (s *serverState) ResetRequests() {
	s.mu.Lock()
	s.requests = make([]RequestRecord, 0, 8)
	s.mu.Unlock()
}

func rawBody(data []byte) json.RawMessage {
	if len(data) == 0 || !json.Valid(data) {
		return nil
	}
	out := make(json.RawMessage, len(data))
	copy(out, data)
	return out
}

func (s *serverState) record(rec RequestRecord) {
	s.mu.Lock()
	s.requests = append(s.requests, rec)
	var line []byte
	if s.logWriter != nil {
		line, _ = json.Marshal(rec)
	}
	w := s.logWriter
	if w != nil && len(line) > 0 {
		line = append(line, '\n')
		_, _ = w.Write(line)
	}
	s.mu.Unlock()
}

func (s *serverState) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	if path == "/__requests" {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, s.Requests())
		case http.MethodDelete:
			s.ResetRequests()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		default:
			methodNotAllowed(w)
		}
		return
	}

	if path == "/health" && r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	if (path == "/models.json" || path == "/models-v2.json") && r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}

	var bodyBytes []byte
	if r.Body != nil {
		bodyBytes, _ = io.ReadAll(io.LimitReader(r.Body, 16<<20))
		_ = r.Body.Close()
		r.Body = io.NopCloser(strings.NewReader(string(bodyBytes)))
	}
	s.record(RequestRecord{Method: r.Method, Path: path, Body: rawBody(bodyBytes)})

	switch {
	case (path == "/v1/models" || path == "/models") && r.Method == http.MethodGet:
		s.handleModels(w, r)
	case (path == "/v1/chat/completions" || path == "/chat/completions") && r.Method == http.MethodPost:
		s.handleChat(w, r, bodyBytes)
	case (path == "/decisions" || path == "/v1/decisions") && r.Method == http.MethodPost:
		s.handleDecisions(w, bodyBytes)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": map[string]any{"message": "unknown fixture endpoint: " + r.Method + " " + path},
		})
	}
}

func methodNotAllowed(w http.ResponseWriter) {
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
		"error": map[string]any{"message": "method not allowed"},
	})
}

func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func displayModelName(id string) string {
	switch id {
	case ModelEcho:
		return "E2E Echo"
	case ModelTools:
		return "E2E Tools"
	case ModelEdit:
		return "E2E Edit"
	case ModelShell:
		return "E2E Shell"
	case ModelPermission:
		return "E2E Permission"
	case ModelAsk:
		return "E2E Ask"
	case ModelSubagent:
		return "E2E Subagent"
	case ModelFullTools:
		return "E2E Full Tools"
	case ModelMCP:
		return "E2E MCP"
	case ModelLSP:
		return "E2E LSP"
	case ModelWeb:
		return "E2E Web"
	case ModelSlow:
		return "E2E Slow"
	case ModelError:
		return "E2E Error"
	case ModelDecisionAllow:
		return "E2E Decision Allow"
	case ModelDecisionDeny:
		return "E2E Decision Deny"
	default:
		return id
	}
}

func (s *serverState) handleModels(w http.ResponseWriter, r *http.Request) {
	decisionURL := baseURL(r) + "/decisions"
	data := make([]map[string]any, 0, len(scenarioModels)+len(decisionModelIDs))
	for _, id := range scenarioModels {
		data = append(data, map[string]any{
			"id":       id,
			"name":     displayModelName(id),
			"object":   "model",
			"created":  int64(1700000000),
			"owned_by": "e2e",
		})
	}
	for _, id := range decisionModelIDs {
		data = append(data, map[string]any{
			"id":       id,
			"name":     displayModelName(id),
			"object":   "model",
			"created":  int64(1700000000),
			"owned_by": "e2e",
			"base_url": decisionURL,
			"config":   map[string]any{"base_url": decisionURL},
			"api": map[string]any{
				"decisions": map[string]any{"base_url": decisionURL},
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Tools    []chatTool    `json:"tools"`
	Stream   bool          `json:"stream"`
}

type chatMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	Name       string          `json:"name,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolCalls  []chatToolCall  `json:"tool_calls,omitempty"`
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name string `json:"name"`
	} `json:"function"`
}

type chatToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type wireUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func defaultUsage() wireUsage {
	return wireUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}
}

func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err == nil {
		var b strings.Builder
		for _, blk := range blocks {
			if blk.Text != "" && (blk.Type == "" || blk.Type == "text") {
				b.WriteString(blk.Text)
			}
		}
		return b.String()
	}
	var obj struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.Text
	}
	return ""
}

func lastUserText(req chatRequest) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			return strings.TrimSpace(contentText(req.Messages[i].Content))
		}
	}
	return ""
}

func hasToolResult(req chatRequest) bool {
	for _, m := range req.Messages {
		if m.Role == "tool" {
			return true
		}
	}
	return false
}

func toolResultCount(req chatRequest) int {
	n := 0
	for _, m := range req.Messages {
		if m.Role == "tool" {
			n++
		}
	}
	return n
}

func lastToolResult(req chatRequest) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "tool" {
			return contentText(req.Messages[i].Content)
		}
	}
	return ""
}

func hasTool(req chatRequest, name string) bool {
	for _, t := range req.Tools {
		if t.Function.Name == name {
			return true
		}
	}
	return false
}

func findMCPToolName(req chatRequest) string {
	names := make([]string, 0, 1)
	for _, t := range req.Tools {
		name := t.Function.Name
		if name == MCPToolName || strings.HasSuffix(name, "__"+MCPToolName) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return MCPFullToolName
	}
	sort.Strings(names)
	return names[0]
}

type toolCallSpec struct {
	ID        string
	Name      string
	Arguments string
}

type reply struct {
	text      string
	reasoning string
	tool      *toolCallSpec
	finish    string
	slow      bool
}

func textReply(text string) reply {
	return reply{text: text, finish: "stop"}
}

func toolReply(id, name string, args map[string]any) reply {
	raw, _ := json.Marshal(args)
	if string(raw) == "null" {
		raw = []byte("{}")
	}
	return reply{
		tool:   &toolCallSpec{ID: id, Name: name, Arguments: string(raw)},
		finish: "tool_calls",
	}
}

var webURLPattern = regexp.MustCompile(`https?://[^\s"'<>]+`)

func extractWebURL(text string) string {
	matches := webURLPattern.FindAllString(text, -1)
	for _, candidate := range matches {
		trimmed := strings.TrimRight(candidate, ".,;:)]}\"'")
		if trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type fullToolsStep struct {
	name string
	args map[string]any
}

func fullToolsSteps() []fullToolsStep {
	return []fullToolsStep{
		{
			name: "todowrite",
			args: map[string]any{
				"todos": []map[string]any{
					{
						"id":       "e2e-1",
						"title":    "Exercise E2E full tools",
						"status":   "in_progress",
						"priority": "high",
					},
				},
			},
		},
		{name: "glob", args: map[string]any{"pattern": "*.txt"}},
		{name: "grep", args: map[string]any{"pattern": "probe", "mode": "content"}},
		{name: "read", args: map[string]any{"filePath": ProbeFileName}},
		{name: "write", args: map[string]any{"filePath": FullToolsFile, "content": FullToolsContent}},
		{name: "bash", args: map[string]any{"command": FullToolsBashCommand, "description": "Print full tools marker"}},
		{name: "loadskill", args: map[string]any{"name": FullToolsSkill}},
	}
}

func planReply(req chatRequest) reply {
	switch req.Model {
	case ModelEcho:
		return reply{
			text:      "E2E echo: " + lastUserText(req),
			reasoning: EchoReasoning,
			finish:    "stop",
		}
	case ModelTools:
		if !hasToolResult(req) {
			return toolReply("call_e2e_read", "read", map[string]any{"filePath": ProbeFileName})
		}
		return textReply("E2E tools read: " + lastToolResult(req))
	case ModelEdit:
		if !hasToolResult(req) {
			return toolReply("call_e2e_write", "write", map[string]any{
				"filePath": EditedFileName,
				"content":  EditedContent,
			})
		}
		return textReply("E2E edit complete: " + lastToolResult(req))
	case ModelShell:
		if !hasToolResult(req) {
			return toolReply("call_e2e_shell", "bash", map[string]any{
				"command":     ShellBashCommand,
				"description": "Print the deterministic E2E shell marker",
			})
		}
		return textReply("E2E shell output: " + lastToolResult(req))
	case ModelPermission:
		if !hasToolResult(req) {
			return toolReply("call_e2e_permission", "bash", map[string]any{
				"command":     PermissionBashCommand,
				"description": "Write the E2E permission probe file",
			})
		}
		return textReply("E2E permission output: " + lastToolResult(req))
	case ModelAsk:
		if !hasToolResult(req) {
			return toolReply("call_e2e_ask", "askuserquestion", map[string]any{
				"questions": []map[string]any{
					{
						"id":       AskQuestionID,
						"question": AskQuestionText,
						"type":     "text",
						"required": true,
					},
				},
			})
		}
		return textReply("E2E ask answer: " + lastToolResult(req))
	case ModelSubagent:
		if !hasTool(req, "task") {
			return textReply(SubagentFinding)
		}
		if !hasToolResult(req) {
			return toolReply("call_e2e_task", "task", map[string]any{
				"name":          SubagentName,
				"subagent_type": SubagentType,
				"prompt":        "Find the deterministic E2E finding.",
				"background":    false,
			})
		}
		return textReply("E2E subagent result: " + lastToolResult(req))
	case ModelFullTools:
		steps := fullToolsSteps()
		valid := make([]fullToolsStep, 0, len(steps))
		for _, step := range steps {
			if hasTool(req, step.name) {
				valid = append(valid, step)
			}
		}
		completed := toolResultCount(req)
		if completed >= len(valid) {
			return textReply("E2E full tools complete: " + lastToolResult(req))
		}
		step := valid[completed]
		return toolReply("call_e2e_full_"+step.name, step.name, step.args)
	case ModelMCP:
		if !hasToolResult(req) {
			return toolReply("call_e2e_mcp", findMCPToolName(req), map[string]any{"text": MCPInput})
		}
		return textReply("E2E mcp result: " + lastToolResult(req))
	case ModelLSP:
		if !hasToolResult(req) {
			return toolReply("call_e2e_lsp", "write", map[string]any{
				"filePath": LSPProbeFileName,
				"content":  LSPProbeContent,
			})
		}
		return textReply("E2E lsp complete: " + lastToolResult(req))
	case ModelWeb:
		if !hasToolResult(req) {
			url := extractWebURL(lastUserText(req))
			if url == "" {
				return textReply("E2E web: no url found")
			}
			return toolReply("call_e2e_web", "webfetch", map[string]any{"url": url, "format": "text"})
		}
		return textReply("E2E web result: " + lastToolResult(req))
	case ModelSlow:
		return reply{text: SlowFinalContent, finish: "stop", slow: true}
	case ModelError:
		return textReply(RetrySuccessText)
	default:
		return textReply("E2E decision model: " + req.Model)
	}
}

func (s *serverState) handleChat(w http.ResponseWriter, r *http.Request, body []byte) {
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]any{"message": "invalid chat request: " + err.Error()},
		})
		return
	}

	if req.Model == ModelError && s.errorCount.Add(1) == 1 {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": map[string]any{"message": ErrorStatusMessage},
		})
		return
	}

	rep := planReply(req)
	if rep.slow {
		writeSlowReply(w, r, req.Model, req.Stream)
		return
	}
	writeReply(w, r, req.Model, req.Stream, rep)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func waitContext(ctx interface{ Done() <-chan struct{} }, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *serverState) handleDecisions(w http.ResponseWriter, body []byte) {
	var req decision.Request
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]any{"message": "invalid decision request: " + err.Error()},
		})
		return
	}

	deny := strings.Contains(strings.ToLower(req.Model), "deny")
	answers := make(map[string]decision.Answer, len(req.Questions))
	for name, q := range req.Questions {
		ans := decision.Answer{Type: q.Type}
		switch q.Type {
		case decision.QuestionChoice:
			ans.Choice = firstCriterionKey(q.Criteria)
		case decision.QuestionScore:
			score := 0.9
			if deny {
				score = 0.1
			}
			ans.Score = &score
			conf := 0.95
			ans.Confidence = &conf
		case decision.QuestionNoul:
			p := 0.95
			if deny {
				p = 0.05
			}
			ans.Noul = &p
			ans.Probabilities = map[string]float64{"true": p, "false": 1 - p}
			conf := 0.95
			ans.Confidence = &conf
		default:
			p := 0.95
			if deny {
				p = 0.05
			}
			ans.Noul = &p
			ans.Probabilities = map[string]float64{"true": p, "false": 1 - p}
			conf := 0.95
			ans.Confidence = &conf
		}
		answers[name] = ans
	}

	resp := decision.Response{
		ID:       "decision-e2e",
		Model:    req.Model,
		Provider: "e2e",
		Answers:  answers,
		Usage: decision.Usage{
			InputTokens:  10,
			OutputTokens: 5,
		},
	}
	writeJSON(w, http.StatusOK, resp)
}

func firstCriterionKey(criteria any) string {
	var keys []string
	switch c := criteria.(type) {
	case map[string]string:
		for k := range c {
			keys = append(keys, k)
		}
	case map[string]any:
		for k := range c {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	return keys[0]
}

func writeReply(w http.ResponseWriter, r *http.Request, model string, stream bool, rep reply) {
	if !stream {
		msg := map[string]any{
			"role":    "assistant",
			"content": rep.text,
		}
		if rep.reasoning != "" {
			msg["reasoning_content"] = rep.reasoning
		}
		if rep.tool != nil {
			msg["content"] = ""
			msg["tool_calls"] = []map[string]any{
				{
					"id":   rep.tool.ID,
					"type": "function",
					"function": map[string]any{
						"name":      rep.tool.Name,
						"arguments": rep.tool.Arguments,
					},
				},
			}
		}
		finish := rep.finish
		if finish == "" {
			if rep.tool != nil {
				finish = "tool_calls"
			} else {
				finish = "stop"
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      "chatcmpl-e2e",
			"object":  "chat.completion",
			"created": int64(1700000000),
			"model":   model,
			"choices": []map[string]any{
				{
					"index":         0,
					"message":       msg,
					"finish_reason": finish,
				},
			},
			"usage": defaultUsage(),
		})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	if rep.reasoning != "" {
		writeSSE(w, flusher, streamChunk(model, map[string]any{
			"role":              "assistant",
			"reasoning_content": rep.reasoning,
		}, nil, nil))
	}
	if rep.tool != nil {
		writeSSE(w, flusher, streamChunk(model, map[string]any{
			"role": "assistant",
			"tool_calls": []map[string]any{
				{
					"index": 0,
					"id":    rep.tool.ID,
					"type":  "function",
					"function": map[string]any{
						"name":      rep.tool.Name,
						"arguments": rep.tool.Arguments,
					},
				},
			},
		}, nil, nil))
	} else if rep.text != "" {
		writeSSE(w, flusher, streamChunk(model, map[string]any{"content": rep.text}, nil, nil))
	}

	if r.Context().Err() != nil {
		return
	}
	finish := rep.finish
	if finish == "" {
		if rep.tool != nil {
			finish = "tool_calls"
		} else {
			finish = "stop"
		}
	}
	usage := defaultUsage()
	writeSSE(w, flusher, streamChunk(model, map[string]any{}, finish, &usage))
	fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

func streamChunk(model string, delta map[string]any, finish any, usage *wireUsage) map[string]any {
	choice := map[string]any{
		"index": 0,
		"delta": delta,
	}
	if finish != nil {
		choice["finish_reason"] = finish
	}
	chunk := map[string]any{
		"id":      "chatcmpl-e2e",
		"object":  "chat.completion.chunk",
		"created": int64(1700000000),
		"model":   model,
		"choices": []map[string]any{choice},
	}
	if usage != nil {
		chunk["usage"] = *usage
	}
	return chunk
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, payload any) {
	raw, _ := json.Marshal(payload)
	fmt.Fprintf(w, "data: %s\n\n", raw)
	if flusher != nil {
		flusher.Flush()
	}
}

func writeSlowReply(w http.ResponseWriter, r *http.Request, model string, stream bool) {
	if !stream {
		if !waitContext(r.Context(), SlowDelay) {
			return
		}
		writeReply(w, r, model, false, textReply(SlowInitialContent+" "+SlowFinalContent))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)

	if r.Context().Err() != nil {
		return
	}
	writeSSE(w, flusher, streamChunk(model, map[string]any{
		"role":    "assistant",
		"content": SlowInitialContent,
	}, nil, nil))
	if !waitContext(r.Context(), SlowDelay) {
		return
	}
	writeSSE(w, flusher, streamChunk(model, map[string]any{
		"content": " " + SlowFinalContent,
	}, nil, nil))
	usage := defaultUsage()
	writeSSE(w, flusher, streamChunk(model, map[string]any{}, "stop", &usage))
	fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
