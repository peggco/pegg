//go:build e2e

package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
)

func TestHTTPServeEndpointsAndAuth(t *testing.T) {
	ws := newWorkspace(t, func(cfg *config.Config) {
		cfg.Server.RequiredHeaders = map[string]string{"Authorization": "Bearer secret"}
	})
	base := startHTTPServer(t, ws)
	auth := map[string]string{"Authorization": "Bearer secret"}

	status, body := httpJSON(t, http.MethodGet, base+"/api/health", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("health without auth status = %d, want 401: %s", status, body)
	}
	assertContains(t, "missing auth error", string(body), "missing required header: Authorization")

	status, body = httpJSON(t, http.MethodGet, base+"/api/health", map[string]string{"Authorization": "Bearer wrong"}, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("health wrong auth status = %d, want 401: %s", status, body)
	}
	assertContains(t, "invalid auth error", string(body), "invalid header: Authorization")

	status, body = httpJSON(t, http.MethodGet, base+"/api/health", map[string]string{"Authorization": "bearer secret"}, nil)
	if status != http.StatusOK {
		t.Fatalf("health with case-insensitive scheme status = %d, want 200: %s", status, body)
	}
	var health struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &health); err != nil {
		t.Fatalf("parse health: %v (%s)", err, body)
	}
	if health.Status != "ok" || health.Version != config.AppVersion {
		t.Fatalf("health = %+v", health)
	}

	status, body = httpJSON(t, http.MethodGet, base+"/api/models", auth, nil)
	if status != http.StatusOK {
		t.Fatalf("models status = %d: %s", status, body)
	}
	assertContains(t, "models response", string(body), fixtures.ModelTools, fixtures.ModelEcho)
	assertNotContains(t, "models response decision filter", string(body), fixtures.ModelDecisionAllow, fixtures.ModelDecisionDeny)

	status, body = httpJSON(t, http.MethodPost, base+"/api/run", auth, map[string]any{
		"message":  "edit via http",
		"provider": "e2e",
		"model":    fixtures.ModelEdit,
	})
	if status != http.StatusOK {
		t.Fatalf("run status = %d: %s", status, body)
	}
	var runRes struct {
		Output       string `json:"output"`
		Iterations   int    `json:"iterations"`
		FinishReason string `json:"finish_reason"`
	}
	if err := json.Unmarshal(body, &runRes); err != nil {
		t.Fatalf("parse run response: %v (%s)", err, body)
	}
	assertContains(t, "run output", runRes.Output, "E2E edit complete")
	if runRes.Iterations < 1 || runRes.FinishReason == "" {
		t.Fatalf("run result = %s", body)
	}
	if got := ws.ReadFile(fixtures.EditedFileName); got != fixtures.EditedContent {
		t.Fatalf("%s = %q, want %q", fixtures.EditedFileName, got, fixtures.EditedContent)
	}

	status, body = httpJSON(t, http.MethodGet, base+"/api/sessions", auth, nil)
	if status != http.StatusOK {
		t.Fatalf("sessions status = %d: %s", status, body)
	}
	var sessionsRes struct {
		Sessions []struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			Model      string `json:"model"`
			Mode       string `json:"mode"`
			ProjectDir string `json:"project_dir"`
		} `json:"sessions"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(body, &sessionsRes); err != nil {
		t.Fatalf("parse sessions: %v (%s)", err, body)
	}
	var sessionID string
	for _, sess := range sessionsRes.Sessions {
		if sess.Model == fixtures.ModelEdit && sess.ProjectDir == ws.Root {
			sessionID = sess.ID
		}
	}
	if sessionID == "" || sessionsRes.Total < 1 {
		t.Fatalf("session created by /api/run not listed: %s", body)
	}

	status, body = httpJSON(t, http.MethodGet, base+"/api/sessions/"+sessionID, auth, nil)
	if status != http.StatusOK {
		t.Fatalf("get session status = %d: %s", status, body)
	}
	assertContains(t, "get session", string(body), sessionID, fixtures.ModelEdit)

	status, body = httpJSON(t, http.MethodGet, base+"/api/sessions/"+sessionID+"/messages", auth, nil)
	if status != http.StatusOK {
		t.Fatalf("messages status = %d: %s", status, body)
	}
	assertContains(t, "session messages", string(body), "edit via http", "E2E edit complete")

	status, body = httpJSON(t, http.MethodPut, base+"/api/sessions/"+sessionID+"/mode", auth, map[string]any{"mode": "plan"})
	if status != http.StatusOK {
		t.Fatalf("set mode status = %d: %s", status, body)
	}
	assertContains(t, "set mode response", string(body), `"mode":"plan"`)

	status, body = httpJSON(t, http.MethodPut, base+"/api/sessions/"+sessionID+"/mode", auth, map[string]any{"mode": "bogus"})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid mode status = %d, want 400: %s", status, body)
	}

	status, body = httpJSON(t, http.MethodDelete, base+"/api/sessions/"+sessionID, auth, nil)
	if status != http.StatusOK {
		t.Fatalf("delete status = %d: %s", status, body)
	}
	assertContains(t, "delete response", string(body), `"status":"deleted"`)

	status, body = httpJSON(t, http.MethodGet, base+"/api/sessions/"+sessionID, auth, nil)
	if status != http.StatusNotFound {
		t.Fatalf("get deleted session status = %d, want 404: %s", status, body)
	}
	status, body = httpJSON(t, http.MethodDelete, base+"/api/sessions/"+sessionID, auth, nil)
	if status != http.StatusNotFound {
		t.Fatalf("delete missing session status = %d, want 404: %s", status, body)
	}
}

func TestHTTPServeSSEStreaming(t *testing.T) {
	ws := newWorkspace(t, nil)
	base := startHTTPServer(t, ws)

	payload, err := json.Marshal(map[string]any{
		"message":  "read the probe over sse",
		"provider": "e2e",
		"model":    fixtures.ModelTools,
		"stream":   true,
	})
	if err != nil {
		t.Fatalf("marshal SSE run request: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/run", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new SSE run request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := (&http.Client{Timeout: 0}).Do(req)
	if err != nil {
		t.Fatalf("SSE run request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE run status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("SSE Content-Type = %q, want text/event-stream", ct)
	}

	type sseEvent struct {
		Type       string `json:"type"`
		Content    string `json:"content"`
		ToolName   string `json:"tool_name"`
		ToolArgs   string `json:"tool_args"`
		ToolOutput string `json:"tool_output"`
		Error      string `json:"error"`
		Done       bool   `json:"done"`
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	var frames []string
	var curEvent, curData string
	var sawToolCall, sawToolResult, sawFinalToken, sawDone bool
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "event:"):
			curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if curData == "" {
				curData = data
			} else {
				curData += "\n" + data
			}
		case trimmed == "":
			if curEvent == "" && curData == "" {
				continue
			}
			frame := curEvent + ": " + curData
			frames = append(frames, frame)
			var ev sseEvent
			if err := json.Unmarshal([]byte(curData), &ev); err != nil {
				t.Fatalf("parse SSE frame %q: %v (frames=%v)", frame, err, frames)
			}
			switch curEvent {
			case "error":
				t.Fatalf("SSE error event: %s", curData)
			case "agent":
				switch ev.Type {
				case "tool_call":
					if ev.ToolName == "read" && strings.Contains(ev.ToolArgs, fixtures.ProbeFileName) {
						if sawToolResult {
							t.Fatalf("tool_call arrived after tool_result: %v", frames)
						}
						sawToolCall = true
					}
				case "tool_result":
					if ev.ToolName == "read" && strings.Contains(ev.ToolOutput, fixtures.ProbeContent) {
						if !sawToolCall {
							t.Fatalf("tool_result arrived before tool_call: %v", frames)
						}
						if sawFinalToken {
							t.Fatalf("tool_result arrived after final token: %v", frames)
						}
						sawToolResult = true
					}
				case "token":
					if strings.Contains(ev.Content, fixtures.ProbeContent) && strings.Contains(ev.Content, "E2E tools read:") {
						if !sawToolResult {
							t.Fatalf("final token arrived before tool_result: %v", frames)
						}
						sawFinalToken = true
					}
				}
			case "done":
				if ev.Type != "done" || !ev.Done {
					t.Fatalf("terminal SSE event missing done=true: %s", curData)
				}
				sawDone = true
			}
			curEvent, curData = "", ""
			if sawDone {
				goto doneReading
			}
		}
	}
doneReading:
	if err := scanner.Err(); err != nil {
		t.Fatalf("read SSE stream: %v (done=%v frames=%v)", err, sawDone, frames)
	}
	if !sawDone {
		t.Fatalf("SSE stream ended without terminal done event (frames=%v)", frames)
	}
	if !sawToolCall {
		t.Fatalf("SSE stream missing read tool_call event: %v", frames)
	}
	if !sawToolResult {
		t.Fatalf("SSE stream missing read tool_result with probe content: %v", frames)
	}
	if !sawFinalToken {
		t.Fatalf("SSE stream missing final token with probe content: %v", frames)
	}
}
