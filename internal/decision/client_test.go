package decision

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/config"
)

func TestDecideDirectPostAndHeaders(t *testing.T) {
	server := newDecisionServer(t, http.StatusOK, `{
		"id": "gen-1",
		"model": "typesafe/jev-1.14",
		"provider": "typesafe",
		"answers": {"allow": {"type": "noul", "noul": 0.9}},
		"usage": {"input_tokens": 12, "output_tokens": 3, "cost": 0.01}
	}`)
	mgr := newTestManager(testCandidate(
		"typesafe",
		"typesafe/jev-1.14",
		"JEV 1.14",
		server.URL+"/v1/systemone",
		"sk-test",
		map[string]string{"X-Custom": "yes"},
		5,
	))
	prov, err := mgr.Provider("typesafe")
	if err != nil {
		t.Fatalf("Provider(typesafe): %v", err)
	}
	resp, err := prov.Decide(context.Background(), &Request{
		State: "tool call",
		Questions: map[string]Question{
			"allow": BoolQuestion("Allow?", map[string]string{"yes": "Safe"}),
		},
	})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}

	req := server.next(t)
	if req.Method != http.MethodPost {
		t.Fatalf("method = %q, want POST", req.Method)
	}
	if req.Path != "/v1/systemone" {
		t.Fatalf("path = %q, want /v1/systemone (metadata base URL posted directly)", req.Path)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer sk-test" {
		t.Fatalf("Authorization = %q, want Bearer sk-test", got)
	}
	if got := req.Header.Get("X-Custom"); got != "yes" {
		t.Fatalf("X-Custom = %q, want yes", got)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if req.Body.Model != "typesafe/jev-1.14" {
		t.Fatalf("model in request = %q, want candidate model ID", req.Body.Model)
	}
	if req.Body.State != "tool call" {
		t.Fatalf("state = %q, want tool call", req.Body.State)
	}
	if _, ok := req.Body.Questions["allow"]; !ok {
		t.Fatalf("questions = %+v, want allow", req.Body.Questions)
	}

	if resp.ID != "gen-1" || resp.Model != "typesafe/jev-1.14" || resp.Provider != "typesafe" {
		t.Fatalf("resp = %+v", resp)
	}
	if resp.Usage.InputTokens != 12 || resp.Usage.OutputTokens != 3 || resp.Usage.Cost != 0.01 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
	answer, ok := resp.Answers["allow"]
	if !ok {
		t.Fatalf("answers = %+v, want allow", resp.Answers)
	}
	if v, ok := answer.NoulValue(); !ok || v != 0.9 {
		t.Fatalf("noul = %v, %v; want 0.9, true", v, ok)
	}
}

func TestDecideMatchesRequestedModel(t *testing.T) {
	cases := []struct {
		name      string
		wantModel string
	}{
		{name: "exact id", wantModel: "vendor/decision-mini"},
		{name: "exact name", wantModel: "Decision Mini"},
		{name: "basename alias", wantModel: "decision-mini"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			targetServer := newDecisionServer(t, http.StatusOK, `{"id":"target","provider":"vendor","answers":{}}`)
			defaultServer := newDecisionServer(t, http.StatusOK, `{"id":"default","provider":"typesafe","answers":{}}`)
			mgr := newTestManager(
				testCandidate("vendor", "vendor/decision-mini", "Decision Mini", targetServer.URL+"/decide", "sk-vendor", nil, 5),
				testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", defaultServer.URL+"/decide", "sk-typesafe", nil, 5),
			)
			prov, err := mgr.Preferred()
			if err != nil {
				t.Fatalf("Preferred: %v", err)
			}
			resp, err := prov.Decide(context.Background(), &Request{Model: tc.wantModel, State: "state"})
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if resp.ID != "target" {
				t.Fatalf("resp = %+v, want target", resp)
			}
			req := targetServer.next(t)
			if req.Body.Model != "vendor/decision-mini" {
				t.Fatalf("forwarded model = %q, want canonical model id %q", req.Body.Model, "vendor/decision-mini")
			}
			defaultServer.assertNoRequest(t)
		})
	}
}

func TestDecideUnknownModel(t *testing.T) {
	server := newDecisionServer(t, http.StatusOK, `{"id":"unused","answers":{}}`)
	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", server.URL+"/decide", "sk", nil, 5),
	)
	prov, err := mgr.Preferred()
	if err != nil {
		t.Fatalf("Preferred: %v", err)
	}
	_, err = prov.Decide(context.Background(), &Request{Model: "missing-model"})
	if err == nil || !strings.Contains(err.Error(), `model "missing-model" not found`) {
		t.Fatalf("err = %v, want model not found", err)
	}
	server.assertNoRequest(t)
}

func TestDecideNilRequest(t *testing.T) {
	server := newDecisionServer(t, http.StatusOK, `{"id":"unused","answers":{}}`)
	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", server.URL+"/decide", "sk", nil, 5),
	)
	prov, err := mgr.Preferred()
	if err != nil {
		t.Fatalf("Preferred: %v", err)
	}
	if _, err := prov.Decide(context.Background(), nil); err == nil {
		t.Fatal("expected error for nil request")
	}
	server.assertNoRequest(t)
}

func TestProviderDecideUsesBoundProvider(t *testing.T) {
	typesafeServer := newDecisionServer(t, http.StatusOK, `{"id":"typesafe","provider":"typesafe","answers":{}}`)
	openrouterServer := newDecisionServer(t, http.StatusOK, `{"id":"openrouter","provider":"openrouter","answers":{}}`)
	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", typesafeServer.URL+"/decide", "sk-t", nil, 5),
		testCandidate("openrouter", "openrouter/jev-2", "JEV 2", openrouterServer.URL+"/decide", "sk-o", nil, 5),
	)
	prov, err := mgr.Provider("typesafe")
	if err != nil {
		t.Fatalf("Provider(typesafe): %v", err)
	}
	if _, err := prov.Decide(context.Background(), &Request{Model: "openrouter/jev-2"}); err == nil {
		t.Fatal("expected model from another provider to be rejected")
	}
	typesafeServer.assertNoRequest(t)
	openrouterServer.assertNoRequest(t)

	resp, err := prov.Decide(context.Background(), &Request{})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if resp.ID != "typesafe" {
		t.Fatalf("resp = %+v, want typesafe", resp)
	}
	req := typesafeServer.next(t)
	if req.Body.Model != "typesafe/jev-1.14" {
		t.Fatalf("model = %q, want typesafe/jev-1.14", req.Body.Model)
	}
	openrouterServer.assertNoRequest(t)
}

func TestDecideOpenRouterDefaultHeaders(t *testing.T) {
	server := newDecisionServer(t, http.StatusOK, `{"id":"or","provider":"openrouter","answers":{}}`)
	mgr := newTestManager(
		testCandidate("openrouter", "typesafe/jev-1.14", "JEV 1.14", server.URL+"/v1/systemone", "sk-or", nil, 5),
	)
	prov, err := mgr.Provider("openrouter")
	if err != nil {
		t.Fatalf("Provider(openrouter): %v", err)
	}
	if _, err := prov.Decide(context.Background(), &Request{State: "state"}); err != nil {
		t.Fatalf("Decide: %v", err)
	}
	req := server.next(t)
	if got := req.Header.Get("Authorization"); got != "Bearer sk-or" {
		t.Fatalf("Authorization = %q, want Bearer sk-or", got)
	}
	if got := req.Header.Get("HTTP-Referer"); got != config.AppUrl {
		t.Fatalf("HTTP-Referer = %q, want %q", got, config.AppUrl)
	}
	if got := req.Header.Get("X-Title"); got != config.AppName {
		t.Fatalf("X-Title = %q, want %q", got, config.AppName)
	}
}

func TestDecideOpenRouterCustomHeadersOverrideDefaults(t *testing.T) {
	server := newDecisionServer(t, http.StatusOK, `{"id":"or","provider":"openrouter","answers":{}}`)
	headers := map[string]string{
		"HTTP-Referer": "https://custom.example",
		"X-Title":      "Custom Title",
	}
	mgr := newTestManager(
		testCandidate("openrouter", "typesafe/jev-1.14", "JEV 1.14", server.URL+"/v1/systemone", "sk-or", headers, 5),
	)
	prov, err := mgr.Provider("openrouter")
	if err != nil {
		t.Fatalf("Provider(openrouter): %v", err)
	}
	if _, err := prov.Decide(context.Background(), &Request{State: "state"}); err != nil {
		t.Fatalf("Decide: %v", err)
	}
	req := server.next(t)
	if got := req.Header.Get("HTTP-Referer"); got != "https://custom.example" {
		t.Fatalf("HTTP-Referer = %q, want custom", got)
	}
	if got := req.Header.Get("X-Title"); got != "Custom Title" {
		t.Fatalf("X-Title = %q, want Custom Title", got)
	}
}

func TestDecideErrorMapping(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		wantMsg   string
		temporary bool
	}{
		{
			name:      "rate limited json error",
			status:    http.StatusTooManyRequests,
			body:      `{"error":{"message":"slow down"}}`,
			wantMsg:   "API error (HTTP 429): slow down",
			temporary: true,
		},
		{
			name:      "server error top-level message",
			status:    http.StatusInternalServerError,
			body:      `{"message":"backend exploded"}`,
			wantMsg:   "API error (HTTP 500): backend exploded",
			temporary: true,
		},
		{
			name:      "plain text body",
			status:    http.StatusBadRequest,
			body:      "plain failure",
			wantMsg:   "API error (HTTP 400): plain failure",
			temporary: false,
		},
		{
			name:      "empty body",
			status:    http.StatusServiceUnavailable,
			body:      "",
			wantMsg:   "API error (HTTP 503)",
			temporary: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := newDecisionServer(t, tc.status, tc.body)
			mgr := newTestManager(
				testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", server.URL+"/v1/systemone", "sk", nil, 5),
			)
			prov, err := mgr.Provider("typesafe")
			if err != nil {
				t.Fatalf("Provider(typesafe): %v", err)
			}
			_, err = prov.Decide(context.Background(), &Request{State: "state"})
			if err == nil {
				t.Fatal("expected error")
			}
			var pe *ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %T %v, want *ProviderError", err, err)
			}
			if pe.StatusCode != tc.status {
				t.Fatalf("StatusCode = %d, want %d", pe.StatusCode, tc.status)
			}
			if pe.Message != tc.wantMsg {
				t.Fatalf("Message = %q, want %q", pe.Message, tc.wantMsg)
			}
			if pe.Body != tc.body {
				t.Fatalf("Body = %q, want %q", pe.Body, tc.body)
			}
			if pe.Temporary() != tc.temporary {
				t.Fatalf("Temporary() = %v, want %v", pe.Temporary(), tc.temporary)
			}
			if pe.Error() != tc.wantMsg {
				t.Fatalf("Error() = %q, want %q", pe.Error(), tc.wantMsg)
			}
		})
	}
}

func TestDecideUsesProviderTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer func() {
		close(release)
		server.Close()
	}()

	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", server.URL+"/v1/systemone", "sk", nil, 1),
	)
	prov, err := mgr.Provider("typesafe")
	if err != nil {
		t.Fatalf("Provider(typesafe): %v", err)
	}
	start := time.Now()
	if _, err := prov.Decide(context.Background(), &Request{State: "state"}); err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Decide took %s, want provider timeout near 1s", elapsed)
	}
}
