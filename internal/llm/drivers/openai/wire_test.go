package openai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/peggco/pegg/internal/llm"
)

func TestChatModelBaseURLPrecedence(t *testing.T) {
	apis := map[string]chatModelAPI{
		"custom":    {BaseURL: "https://custom.example/v1"},
		"systemone": {BaseURL: "https://systemone.example/v1"},
		"decisions": {BaseURL: "https://decisions.example/v1"},
	}
	tests := []struct {
		name  string
		model chatModel
		want  string
	}{
		{
			name: "config base_url wins",
			model: chatModel{
				Config:         &llm.ModelConfig{BaseURL: "https://config.example/v1"},
				BaseURL:        "https://top.example/v1",
				RecommendedAPI: "custom",
				API:            apis,
			},
			want: "https://config.example/v1",
		},
		{
			name: "top-level base_url wins over api entries",
			model: chatModel{
				BaseURL:        "https://top.example/v1",
				RecommendedAPI: "custom",
				API:            apis,
			},
			want: "https://top.example/v1",
		},
		{
			name: "recommended api wins over systemone and decisions",
			model: chatModel{
				RecommendedAPI: "custom",
				API:            apis,
			},
			want: "https://custom.example/v1",
		},
		{
			name: "opencode-style recommended systemone",
			model: chatModel{
				RecommendedAPI: "systemone",
				API: map[string]chatModelAPI{
					"systemone": {BaseURL: "https://systemone.example/v1"},
					"decisions": {BaseURL: "https://decisions.example/v1"},
				},
			},
			want: "https://systemone.example/v1",
		},
		{
			name: "missing recommended api falls back to systemone",
			model: chatModel{
				RecommendedAPI: "missing",
				API:            apis,
			},
			want: "https://systemone.example/v1",
		},
		{
			name: "systemone fallback before decisions",
			model: chatModel{
				API: apis,
			},
			want: "https://systemone.example/v1",
		},
		{
			name: "decisions fallback",
			model: chatModel{
				API: map[string]chatModelAPI{
					"decisions": {BaseURL: "https://decisions.example/v1"},
				},
			},
			want: "https://decisions.example/v1",
		},
		{
			name: "no base url",
			model: chatModel{
				API: map[string]chatModelAPI{"custom": {}},
			},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.model.baseURL(); got != tt.want {
				t.Fatalf("baseURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestListModelsParsesBaseURLFromMetadata(t *testing.T) {
	const body = `{
		"object": "list",
		"data": [
			{
				"id": "opencode/jev",
				"name": "JEV",
				"recommended_api": "systemone",
				"api": {
					"systemone": {"base_url": "https://opencode.example/v1/systemone"},
					"decisions": {"base_url": "https://opencode.example/v1/decisions"}
				}
			},
			{
				"id": "config-wins",
				"config": {"base_url": "https://config.example/v1", "max_input_tokens": 4096},
				"base_url": "https://top.example/v1",
				"recommended_api": "custom",
				"api": {
					"custom": {"base_url": "https://custom.example/v1"},
					"systemone": {"base_url": "https://systemone.example/v1"}
				}
			},
			{
				"id": "top-level-wins",
				"base_url": "https://top.example/v1",
				"recommended_api": "systemone",
				"api": {
					"systemone": {"base_url": "https://systemone.example/v1"}
				}
			},
			{
				"id": "recommended-api",
				"recommended_api": "custom",
				"api": {
					"custom": {"base_url": "https://custom.example/v1"},
					"systemone": {"base_url": "https://systemone.example/v1"},
					"decisions": {"base_url": "https://decisions.example/v1"}
				}
			},
			{
				"id": "decisions-fallback",
				"api": {
					"decisions": {"base_url": "https://decisions.example/v1"}
				}
			},
			{
				"id": "config-without-base-url",
				"config": {"max_input_tokens": 8192},
				"base_url": "https://top.example/v1"
			},
			{
				"id": "no-base-url",
				"name": "No Base URL"
			}
		]
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	svc := NewService("test", ServiceConfig{BaseURL: srv.URL, APIKey: "k"})
	models, err := svc.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	byID := make(map[string]llm.Model, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}

	wantBaseURLs := map[string]string{
		"opencode/jev":            "https://opencode.example/v1/systemone",
		"config-wins":             "https://config.example/v1",
		"top-level-wins":          "https://top.example/v1",
		"recommended-api":         "https://custom.example/v1",
		"decisions-fallback":      "https://decisions.example/v1",
		"config-without-base-url": "https://top.example/v1",
	}
	for id, want := range wantBaseURLs {
		m, ok := byID[id]
		if !ok {
			t.Fatalf("model %q missing from result: %+v", id, models)
		}
		if m.Config == nil || m.Config.BaseURL != want {
			t.Fatalf("model %q config = %+v, want base_url %q", id, m.Config, want)
		}
	}

	if got := byID["config-wins"].Config.MaxInputTokens; got != 4096 {
		t.Fatalf("config-wins max_input_tokens = %d, want 4096 preserved", got)
	}
	if got := byID["config-without-base-url"].Config.MaxInputTokens; got != 8192 {
		t.Fatalf("config-without-base-url max_input_tokens = %d, want 8192 preserved", got)
	}
	if m := byID["no-base-url"]; m.Config != nil {
		t.Fatalf("no-base-url config = %+v, want nil", m.Config)
	}
}
