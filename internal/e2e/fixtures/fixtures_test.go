package fixtures_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/decision"
	"github.com/peggco/pegg/internal/e2e/fixtures"
	"github.com/peggco/pegg/internal/llm"
	"github.com/peggco/pegg/internal/llm/drivers/openai"
)

func TestHealthModelsAndRequestLog(t *testing.T) {
	srv := fixtures.NewServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL() + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}
	var health struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if !health.OK {
		t.Fatal("health ok = false")
	}

	modelsResp, err := http.Get(srv.URL() + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer modelsResp.Body.Close()
	if modelsResp.StatusCode != http.StatusOK {
		t.Fatalf("models status = %d", modelsResp.StatusCode)
	}
	var listed struct {
		Object string `json:"object"`
		Data   []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Object  string `json:"object"`
			Created int64  `json:"created"`
			OwnedBy string `json:"owned_by"`
			BaseURL string `json:"base_url"`
			Config  struct {
				BaseURL string `json:"base_url"`
			} `json:"config"`
		} `json:"data"`
	}
	if err := json.NewDecoder(modelsResp.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if listed.Object != "list" {
		t.Fatalf("models object = %q", listed.Object)
	}
	seen := make(map[string]bool)
	for _, m := range listed.Data {
		seen[m.ID] = true
		if m.Name == "" || m.Object != "model" || m.Created == 0 || m.OwnedBy == "" {
			t.Fatalf("model missing metadata: %+v", m)
		}
		if strings.Contains(m.ID, "decision") {
			want := srv.URL() + "/decisions"
			if m.Config.BaseURL != want || m.BaseURL != want {
				t.Fatalf("decision model %s base URLs = config:%q base:%q, want %q", m.ID, m.Config.BaseURL, m.BaseURL, want)
			}
		}
	}
	for _, id := range fixtures.ModelNames() {
		if !seen[id] {
			t.Fatalf("models missing %q", id)
		}
	}

	if got := len(srv.Requests()); got != 1 {
		t.Fatalf("recorded requests = %d, want 1 (/v1/models only)", got)
	}
	if srv.Requests()[0].Path != "/v1/models" {
		t.Fatalf("recorded path = %q", srv.Requests()[0].Path)
	}

	req, err := http.NewRequest(http.MethodDelete, srv.URL()+"/__requests", nil)
	if err != nil {
		t.Fatal(err)
	}
	delResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete requests status = %d", delResp.StatusCode)
	}
	if got := len(srv.Requests()); got != 0 {
		t.Fatalf("requests after reset = %d", got)
	}
}

func TestChatEchoStreamingAndNonStreaming(t *testing.T) {
	srv := fixtures.NewServer()
	defer srv.Close()
	svc := openai.NewService("e2e", openai.ServiceConfig{
		BaseURL: srv.URL() + "/v1",
		APIKey:  "e2e",
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req := llm.NewRequest(fixtures.ModelEcho, []llm.Message{llm.UserMessage("hello")})
	resp, err := svc.Chat(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) == 0 || resp.Choices[0].Message == nil {
		t.Fatalf("chat response empty: %+v", resp)
	}
	msg := resp.Choices[0].Message
	if got := llm.MessageText(*msg); got != "E2E echo: hello" {
		t.Fatalf("content = %q", got)
	}
	if msg.Reasoning != fixtures.EchoReasoning {
		t.Fatalf("reasoning = %#v", msg.Reasoning)
	}
	if resp.Usage.TotalTokens != 15 {
		t.Fatalf("usage total = %d", resp.Usage.TotalTokens)
	}

	var content, reasoning strings.Builder
	var finish llm.FinishReason
	var usage *llm.Usage
	err = svc.ChatStream(ctx, llm.NewRequest(fixtures.ModelEcho, []llm.Message{llm.UserMessage("stream")}), func(chunk llm.StreamChunk) error {
		content.WriteString(chunk.Content)
		reasoning.WriteString(chunk.Reasoning)
		if chunk.FinishReason != "" {
			finish = chunk.FinishReason
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if content.String() != "E2E echo: stream" {
		t.Fatalf("streamed content = %q", content.String())
	}
	if reasoning.String() != fixtures.EchoReasoning {
		t.Fatalf("streamed reasoning = %q", reasoning.String())
	}
	if finish != llm.FinishReasonStop {
		t.Fatalf("finish = %q", finish)
	}
	if usage == nil || usage.TotalTokens != 15 {
		t.Fatalf("stream usage = %+v", usage)
	}
}

func TestToolScenarioStreamingCallAndFinalTurn(t *testing.T) {
	srv := fixtures.NewServer()
	defer srv.Close()
	svc := openai.NewService("e2e", openai.ServiceConfig{
		BaseURL: srv.URL() + "/v1",
		APIKey:  "e2e",
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	readTool := llm.Tool{
		Type: "function",
		Function: llm.ToolFunction{
			Name: "read",
		},
	}
	firstReq := llm.NewRequest(fixtures.ModelTools, []llm.Message{llm.UserMessage("read probe.txt")}).
		WithTools([]llm.Tool{readTool})

	var calls []llm.ToolCall
	var finish llm.FinishReason
	if err := svc.ChatStream(ctx, firstReq, func(chunk llm.StreamChunk) error {
		calls = append(calls, chunk.ToolCalls...)
		if chunk.FinishReason != "" {
			finish = chunk.FinishReason
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].Function.Name != "read" {
		t.Fatalf("streamed tool calls = %+v", calls)
	}
	if !strings.Contains(calls[0].Function.Arguments, fixtures.ProbeFileName) {
		t.Fatalf("tool args = %q", calls[0].Function.Arguments)
	}
	if finish != llm.FinishReasonToolCalls {
		t.Fatalf("finish = %q", finish)
	}

	assistant := llm.AssistantMessage("")
	assistant.ToolCalls = calls
	secondReq := llm.NewRequest(fixtures.ModelTools, []llm.Message{
		llm.UserMessage("read probe.txt"),
		assistant,
		llm.ToolMessage("Path: probe.txt\nprobe content", calls[0].ID),
	}).WithTools([]llm.Tool{readTool})
	resp, err := svc.Chat(ctx, secondReq)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) == 0 || resp.Choices[0].Message == nil {
		t.Fatalf("second response empty: %+v", resp)
	}
	if got := llm.MessageText(*resp.Choices[0].Message); !strings.Contains(got, "probe content") {
		t.Fatalf("final content = %q", got)
	}

	reqs := srv.Requests()
	if len(reqs) != 2 {
		t.Fatalf("recorded chat requests = %d, want 2", len(reqs))
	}
	if reqs[0].Path != "/v1/chat/completions" {
		t.Fatalf("request path = %q", reqs[0].Path)
	}
	var recorded struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if err := json.Unmarshal(reqs[0].Body, &recorded); err != nil {
		t.Fatal(err)
	}
	if recorded.Model != fixtures.ModelTools || !recorded.Stream {
		t.Fatalf("recorded request = %+v", recorded)
	}
}

func TestDecisionEndpoint(t *testing.T) {
	srv := fixtures.NewServer()
	defer srv.Close()

	post := func(model string) decision.Response {
		t.Helper()
		req := decision.Request{
			Model: model,
			State: "judge state",
			Questions: map[string]decision.Question{
				"safe_to_run": decision.BoolQuestion("safe?", map[string]string{
					"true":  "ok",
					"false": "no",
				}),
				"best_model": decision.ChoiceQuestion("pick", map[string]string{
					"e2e/e2e-b": "model b",
					"e2e/e2e-a": "model a",
				}),
				"task_difficulty": decision.ScoreQuestion("difficulty", []string{"trivial", "moderate", "complex"}),
			},
		}
		body, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.Post(srv.URL()+"/decisions", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("decision status = %d", resp.StatusCode)
		}
		var out decision.Response
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	allow := post(fixtures.ModelDecisionAllow)
	deny := post(fixtures.ModelDecisionDeny)
	for _, tc := range []struct {
		name string
		resp decision.Response
		high bool
	}{
		{name: "allow", resp: allow, high: true},
		{name: "deny", resp: deny, high: false},
	} {
		if tc.resp.Usage.InputTokens == 0 || tc.resp.Usage.OutputTokens == 0 {
			t.Fatalf("%s usage = %+v", tc.name, tc.resp.Usage)
		}
		q, ok := tc.resp.Answers["safe_to_run"]
		if !ok || q.Type != decision.QuestionNoul {
			t.Fatalf("%s noul answer = %+v", tc.name, q)
		}
		p, ok := q.NoulValue()
		if !ok {
			t.Fatalf("%s missing noul value", tc.name)
		}
		if tc.high && p < 0.6 {
			t.Fatalf("%s noul = %v, want >= 0.6", tc.name, p)
		}
		if !tc.high && p >= 0.6 {
			t.Fatalf("%s noul = %v, want < 0.6", tc.name, p)
		}
		choice, ok := tc.resp.Answers["best_model"]
		if !ok || choice.Type != decision.QuestionChoice || choice.Choice != "e2e/e2e-a" {
			t.Fatalf("%s choice answer = %+v", tc.name, choice)
		}
		score, ok := tc.resp.Answers["task_difficulty"]
		if !ok || score.Type != decision.QuestionScore {
			t.Fatalf("%s score answer = %+v", tc.name, score)
		}
		sv, ok := score.ScoreValue()
		if !ok {
			t.Fatalf("%s missing score value", tc.name)
		}
		if tc.high && sv <= 0.5 {
			t.Fatalf("%s score = %v, want > 0.5", tc.name, sv)
		}
		if !tc.high && sv >= 0.5 {
			t.Fatalf("%s score = %v, want < 0.5", tc.name, sv)
		}
	}
}

func TestErrorScenarioRetriesOnce(t *testing.T) {
	srv := fixtures.NewServer()
	defer srv.Close()

	body := `{"model":"` + fixtures.ModelError + `","messages":[{"role":"user","content":"hi"}]}`
	first, err := http.Post(srv.URL()+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer first.Body.Close()
	if first.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("first status = %d", first.StatusCode)
	}
	var errBody struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(first.Body).Decode(&errBody); err != nil {
		t.Fatal(err)
	}
	if errBody.Error.Message != fixtures.ErrorStatusMessage {
		t.Fatalf("error message = %q", errBody.Error.Message)
	}

	second, err := http.Post(srv.URL()+"/v1/chat/completions", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer second.Body.Close()
	if second.StatusCode != http.StatusOK {
		t.Fatalf("second status = %d", second.StatusCode)
	}
	var okBody struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(second.Body).Decode(&okBody); err != nil {
		t.Fatal(err)
	}
	if len(okBody.Choices) == 0 || okBody.Choices[0].Message.Content != fixtures.RetrySuccessText {
		t.Fatalf("retry body = %+v", okBody)
	}
}
