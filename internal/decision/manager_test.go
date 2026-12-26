package decision

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/logger"
)

type fakeCatalog struct {
	candidates []Candidate
}

func (f fakeCatalog) DecisionModels() []Candidate { return f.candidates }

type discardHandler struct{}

func (discardHandler) Write(logger.Record) error { return nil }
func (discardHandler) Close() error              { return nil }

func testLogger() *logger.Logger {
	return logger.New(logger.LevelError, discardHandler{})
}

func testCandidate(provider, id, name, baseURL, apiKey string, headers map[string]string, timeout int) Candidate {
	var modelConfig *config.ModelConfig
	if baseURL != "" {
		modelConfig = &config.ModelConfig{BaseURL: baseURL}
	}
	return Candidate{
		Provider: provider,
		Config: config.LLMConfig{
			Provider: provider,
			APIKey:   apiKey,
			Headers:  headers,
			Timeout:  timeout,
		},
		Model: config.Model{
			ID:     id,
			Name:   name,
			Config: modelConfig,
		},
	}
}

func newTestManager(candidates ...Candidate) *Manager {
	return NewManager(testLogger(), fakeCatalog{candidates: candidates})
}

type capturedRequest struct {
	Method string
	Path   string
	Header http.Header
	Body   Request
	Raw    []byte
}

type decisionServer struct {
	*httptest.Server
	requests chan capturedRequest
}

func newDecisionServer(t *testing.T, status int, body string) *decisionServer {
	t.Helper()
	ds := &decisionServer{requests: make(chan capturedRequest, 16)}
	ds.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req Request
		_ = json.Unmarshal(raw, &req)
		ds.requests <- capturedRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Header: r.Header.Clone(),
			Body:   req,
			Raw:    raw,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(ds.Close)
	return ds
}

func (ds *decisionServer) next(t *testing.T) capturedRequest {
	t.Helper()
	select {
	case req := <-ds.requests:
		return req
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for decision request")
		return capturedRequest{}
	}
}

func (ds *decisionServer) assertNoRequest(t *testing.T) {
	t.Helper()
	select {
	case req := <-ds.requests:
		t.Fatalf("unexpected request: method=%s path=%s body=%s", req.Method, req.Path, string(req.Raw))
	default:
	}
}

func TestManagerProviderErrors(t *testing.T) {
	if _, err := NewManager(testLogger(), nil).Provider("typesafe"); err == nil {
		t.Fatal("expected error when catalog is nil")
	}

	mgr := newTestManager(
		testCandidate("unknown", "unknown/jev-1", "JEV", "", "sk-1", nil, 0),
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", "", "", nil, 0),
	)
	if _, err := mgr.Provider(""); err == nil {
		t.Fatal("expected error for empty provider name")
	}
	if _, err := mgr.Provider("missing"); err == nil {
		t.Fatal("expected error for unknown provider")
	}
	if _, err := mgr.Provider("unknown"); err == nil {
		t.Fatal("expected error for provider without a usable endpoint")
	}
	prov, err := mgr.Provider("typesafe")
	if err != nil {
		t.Fatalf("Provider(typesafe): %v", err)
	}
	if prov == nil {
		t.Fatal("expected bound provider")
	}
}

func TestManagerPreferredRequiresAPIKey(t *testing.T) {
	if _, err := NewManager(testLogger(), nil).Preferred(); err == nil {
		t.Fatal("expected error when catalog is nil")
	}

	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", "https://meta.example/v1/systemone", "", nil, 0),
		testCandidate("custom", "custom/jev-2", "JEV 2", "", "sk-custom", nil, 0),
	)
	if _, err := mgr.Preferred(); err == nil {
		t.Fatal("expected error when no candidate has both an api key and a usable endpoint")
	}

	mgr = newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", "https://meta.example/v1/systemone", "sk-typesafe", nil, 0),
	)
	prov, err := mgr.Preferred()
	if err != nil {
		t.Fatalf("Preferred: %v", err)
	}
	if prov == nil {
		t.Fatal("expected preferred provider")
	}
}

func TestManagerPreferredSkipsUnkeyedCandidates(t *testing.T) {
	noKeyServer := newDecisionServer(t, http.StatusOK, `{"id":"nokey","provider":"typesafe","answers":{}}`)
	keyServer := newDecisionServer(t, http.StatusOK, `{"id":"keyed","provider":"custom","answers":{}}`)
	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", noKeyServer.URL+"/v1/systemone", "", nil, 5),
		testCandidate("custom", "custom/jev-2", "JEV 2", keyServer.URL+"/v1/systemone", "sk-keyed", nil, 5),
	)
	prov, err := mgr.Preferred()
	if err != nil {
		t.Fatalf("Preferred: %v", err)
	}
	resp, err := prov.Decide(context.Background(), &Request{State: "state"})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if resp.ID != "keyed" || resp.Provider != "custom" {
		t.Fatalf("resp = %+v, want keyed custom response", resp)
	}
	req := keyServer.next(t)
	if req.Body.Model != "custom/jev-2" {
		t.Fatalf("model = %q, want custom/jev-2", req.Body.Model)
	}
	noKeyServer.assertNoRequest(t)
}

func TestManagerPreferredDeterministicOrdering(t *testing.T) {
	zzzServer := newDecisionServer(t, http.StatusOK, `{"id":"zzz","provider":"zzz","answers":{}}`)
	aaaServer := newDecisionServer(t, http.StatusOK, `{"id":"aaa","provider":"aaa","answers":{}}`)
	mgr := newTestManager(
		testCandidate("zzz", "zzz/alpha", "Alpha", zzzServer.URL+"/decide", "sk-z", nil, 5),
		testCandidate("aaa", "aaa/alpha", "Alpha", aaaServer.URL+"/decide", "sk-a", nil, 5),
	)
	prov, err := mgr.Preferred()
	if err != nil {
		t.Fatalf("Preferred: %v", err)
	}
	for i := 0; i < 2; i++ {
		resp, err := prov.Decide(context.Background(), &Request{State: "state"})
		if err != nil {
			t.Fatalf("Decide(%d): %v", i, err)
		}
		if resp.ID != "aaa" {
			t.Fatalf("resp(%d) = %+v, want aaa", i, resp)
		}
		req := aaaServer.next(t)
		if req.Body.Model != "aaa/alpha" {
			t.Fatalf("model(%d) = %q, want aaa/alpha", i, req.Body.Model)
		}
	}
	zzzServer.assertNoRequest(t)
}

func TestManagerPreferredPrefersJevModel(t *testing.T) {
	alphaServer := newDecisionServer(t, http.StatusOK, `{"id":"alpha","provider":"aaa","answers":{}}`)
	jevServer := newDecisionServer(t, http.StatusOK, `{"id":"jev","provider":"vendor","answers":{}}`)
	mgr := newTestManager(
		testCandidate("aaa", "aaa/alpha", "Alpha", alphaServer.URL+"/decide", "sk-a", nil, 5),
		testCandidate("vendor", "vendor/jev-1.14", "JEV 1.14", jevServer.URL+"/decide", "sk-j", nil, 5),
	)
	prov, err := mgr.Preferred()
	if err != nil {
		t.Fatalf("Preferred: %v", err)
	}
	resp, err := prov.Decide(context.Background(), &Request{State: "state"})
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if resp.ID != "jev" {
		t.Fatalf("resp = %+v, want jev", resp)
	}
	req := jevServer.next(t)
	if req.Body.Model != "vendor/jev-1.14" {
		t.Fatalf("model = %q, want vendor/jev-1.14", req.Body.Model)
	}
	alphaServer.assertNoRequest(t)
}

func TestManagerModels(t *testing.T) {
	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", "https://meta.example/v1/systemone", "sk-1", nil, 0),
		testCandidate("openrouter", "typesafe/jev-1", "JEV 1", "", "sk-2", nil, 0),
		testCandidate("zzz", "zzz/jev", "JEV Z", "", "sk-3", nil, 0),
		testCandidate("opencode", "opencode/jev-2", "JEV 2", "", "", nil, 0),
		testCandidate("aaa", "aaa/decision", "Decision A", "https://aaa.example/custom", "sk-4", nil, 0),
	)
	want := []ModelInfo{
		{Provider: "aaa", ID: "aaa/decision", Name: "Decision A", BaseURL: "https://aaa.example/custom"},
		{Provider: "openrouter", ID: "typesafe/jev-1", Name: "JEV 1", BaseURL: OpenRouterEndpoint},
		{Provider: "typesafe", ID: "typesafe/jev-1.14", Name: "JEV 1.14", BaseURL: "https://meta.example/v1/systemone"},
	}
	got := mgr.Models()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Models() = %+v, want %+v", got, want)
	}
}

func TestManagerHasProvider(t *testing.T) {
	mgr := newTestManager(
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", "", "", nil, 0),
		testCandidate("custom", "custom/jev", "JEV", "", "sk-custom", nil, 0),
		testCandidate("opencode", "opencode/jev-2", "JEV 2", "https://meta.example/v1/systemone", "", nil, 0),
	)
	cases := []struct {
		name string
		want bool
	}{
		{name: "typesafe", want: true},
		{name: "custom", want: false},
		{name: "opencode", want: true},
		{name: "missing", want: false},
		{name: "", want: false},
	}
	for _, tc := range cases {
		if got := mgr.HasProvider(tc.name); got != tc.want {
			t.Fatalf("HasProvider(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
	var nilMgr *Manager
	if nilMgr.HasProvider("typesafe") {
		t.Fatal("expected nil manager to have no providers")
	}
}

func TestManagerDefaultModel(t *testing.T) {
	mgr := newTestManager(
		testCandidate("aaa", "aaa/alpha", "Alpha", "https://aaa.example/v1", "", nil, 0),
		testCandidate("typesafe", "typesafe/jev-1.14", "JEV 1.14", "", "", nil, 0),
		testCandidate("zzz", "zzz/jev-2", "JEV 2", "https://zzz.example/v1", "", nil, 0),
		testCandidate("custom", "custom/jev-3", "JEV 3", "", "", nil, 0),
	)
	cases := []struct {
		provider string
		want     string
	}{
		{"", "typesafe/jev-1.14"},
		{"aaa", "aaa/alpha"},
		{"typesafe", "typesafe/jev-1.14"},
		{"zzz", "zzz/jev-2"},
		{"custom", ""},
		{"missing", ""},
	}
	for _, tc := range cases {
		if got := mgr.DefaultModel(tc.provider); got != tc.want {
			t.Fatalf("DefaultModel(%q) = %q, want %q", tc.provider, got, tc.want)
		}
	}
}

func TestManagerDefaultModelFallbacks(t *testing.T) {
	jevMgr := newTestManager(
		testCandidate("aaa", "aaa/alpha", "Alpha", "https://aaa.example/v1", "", nil, 0),
		testCandidate("zzz", "zzz/beta", "Beta", "https://zzz.example/v1", "", nil, 0),
		testCandidate("vendor", "vendor/jev-2", "JEV 2", "https://vendor.example/v1", "", nil, 0),
	)
	if got := jevMgr.DefaultModel(""); got != "vendor/jev-2" {
		t.Fatalf("DefaultModel jev fallback = %q, want vendor/jev-2", got)
	}

	basenameMgr := newTestManager(
		testCandidate("aaa", "aaa/jev-2", "JEV 2", "https://aaa.example/v1", "", nil, 0),
		testCandidate("vendor", "vendor/jev-1.14", "JEV 1.14", "https://vendor.example/v1", "", nil, 0),
	)
	if got := basenameMgr.DefaultModel(""); got != "vendor/jev-1.14" {
		t.Fatalf("DefaultModel basename jev-1.14 = %q, want vendor/jev-1.14", got)
	}

	sortedMgr := newTestManager(
		testCandidate("zzz", "zzz/beta", "Beta", "https://zzz.example/v1", "", nil, 0),
		testCandidate("aaa", "aaa/alpha", "Alpha", "https://aaa.example/v1", "", nil, 0),
	)
	if got := sortedMgr.DefaultModel(""); got != "aaa/alpha" {
		t.Fatalf("DefaultModel sorted fallback = %q, want aaa/alpha", got)
	}
}

func TestResolveEndpointFallbacks(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{"openrouter", "https://openrouter.ai/api/alpha/decisions"},
		{"pegg-forever", "https://forever.pegg.dev/v1/chat/decisions"},
		{"typesafe", "https://api.typesafe.ai/v1/systemone"},
		{"opencode", "https://opencode.ai/inference/systemone/v1/systemone"},
		{"opencode-go", "https://opencode.ai/inference/systemone/v1/systemone"},
	}
	for _, tc := range cases {
		t.Run(tc.provider, func(t *testing.T) {
			got, ok := resolveEndpoint(Candidate{Provider: tc.provider})
			if !ok || got != tc.want {
				t.Fatalf("resolveEndpoint(%q) = %q, %v; want %q, true", tc.provider, got, ok, tc.want)
			}
		})
	}
	if OpenRouterEndpoint != cases[0].want ||
		PeggForeverEndpoint != cases[1].want ||
		TypesafeEndpoint != cases[2].want ||
		OpencodeEndpoint != cases[3].want {
		t.Fatal("endpoint constants do not match the expected fallback table")
	}
	if _, ok := resolveEndpoint(Candidate{Provider: "custom"}); ok {
		t.Fatal("expected unknown provider without metadata base URL to be unusable")
	}
}

func TestResolveEndpointMetadataOverride(t *testing.T) {
	cand := Candidate{
		Provider: "typesafe",
		Model:    config.Model{Config: &config.ModelConfig{BaseURL: "  https://meta.example/v1/systemone  "}},
	}
	got, ok := resolveEndpoint(cand)
	if !ok || got != "https://meta.example/v1/systemone" {
		t.Fatalf("resolveEndpoint override = %q, %v; want https://meta.example/v1/systemone, true", got, ok)
	}

	blank := Candidate{
		Provider: "typesafe",
		Model:    config.Model{Config: &config.ModelConfig{BaseURL: "   "}},
	}
	got, ok = resolveEndpoint(blank)
	if !ok || got != TypesafeEndpoint {
		t.Fatalf("resolveEndpoint blank override = %q, %v; want fallback %q, true", got, ok, TypesafeEndpoint)
	}

	unknown := Candidate{
		Provider: "custom",
		Model:    config.Model{Config: &config.ModelConfig{BaseURL: "   "}},
	}
	if _, ok := resolveEndpoint(unknown); ok {
		t.Fatal("expected blank override on unknown provider to be unusable")
	}
}
