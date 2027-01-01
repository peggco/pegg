package peggforever

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/peggco/pegg/internal/core/config"
)

func TestFetchUsage(t *testing.T) {
	var gotPath, gotAuth, gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotHeader = r.Header.Get("X-Test")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"usage","windows":[{"window":"5h","percent":50},{"window":"1w","percent":10.5},{"window":"1m","percent":20}]}`))
	}))
	defer srv.Close()

	windows, err := FetchUsage(context.Background(), config.LLMConfig{
		BaseURL: srv.URL + "/",
		APIKey:  "test-key",
		Headers: map[string]string{"X-Test": "yes"},
	})
	if err != nil {
		t.Fatalf("fetch usage: %v", err)
	}
	if gotPath != "/usage" {
		t.Fatalf("path = %q, want /usage", gotPath)
	}
	if gotAuth != "Bearer test-key" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotHeader != "yes" {
		t.Fatalf("custom header = %q", gotHeader)
	}
	if len(windows) != 3 || windows[0].Window != "5h" || windows[0].Percent != 50 || windows[1].Percent != 10.5 {
		t.Fatalf("windows = %+v", windows)
	}
}

func TestFetchUsageHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer srv.Close()

	if _, err := FetchUsage(context.Background(), config.LLMConfig{BaseURL: srv.URL, APIKey: "bad"}); err == nil {
		t.Fatal("expected error for non-2xx response")
	}
}

func TestFetchUsageInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not json"))
	}))
	defer srv.Close()

	if _, err := FetchUsage(context.Background(), config.LLMConfig{BaseURL: srv.URL}); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}
