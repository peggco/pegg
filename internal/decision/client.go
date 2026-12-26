package decision

import (
	"context"
	"errors"
	"fmt"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	utilshttp "github.com/peggco/pegg/internal/utils/http"
)

func (m *Manager) decide(ctx context.Context, target resolvedCandidate, req *Request) (*Response, error) {
	payload := *req
	payload.Model = target.Model.ID

	opts := []utilshttp.Option{utilshttp.WithTimeout(time.Duration(target.Config.Timeout) * time.Second)}
	if target.Config.APIKey != "" {
		opts = append(opts, utilshttp.WithAPIKey(target.Config.APIKey))
	}
	if target.Provider == "openrouter" {
		defaults := map[string]string{
			"HTTP-Referer": config.AppUrl,
			"X-Title":      config.AppName,
		}
		for k, v := range defaults {
			if _, ok := target.Config.Headers[k]; ok {
				continue
			}
			opts = append(opts, utilshttp.WithHeader(k, v))
		}
	}
	for k, v := range target.Config.Headers {
		opts = append(opts, utilshttp.WithHeader(k, v))
	}

	httpClient := utilshttp.NewClient(target.BaseURL, opts...)
	var resp Response
	if err := httpClient.Do(ctx, "POST", "", &payload, &resp); err != nil {
		return nil, mapDecisionError(err)
	}
	m.logf("decision: model %s via %s (%s)", payload.Model, target.Provider, target.BaseURL)
	return &resp, nil
}

func mapDecisionError(err error) error {
	var httpErr *utilshttp.HTTPError
	if !errors.As(err, &httpErr) {
		return err
	}
	msg := summariseDecisionErrorBody(httpErr.Body, httpErr.StatusCode)
	return &ProviderError{
		StatusCode: httpErr.StatusCode,
		Message:    msg,
		Body:       httpErr.Body,
	}
}

func summariseDecisionErrorBody(body string, status int) string {
	if body == "" {
		return fmt.Sprintf("API error (HTTP %d)", status)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(body), &parsed); err == nil {
		if msg, ok := extractDecisionErrorMessage(parsed); ok && msg != "" {
			return fmt.Sprintf("API error (HTTP %d): %s", status, msg)
		}
	}
	const max = 400
	if len(body) > max {
		body = body[:max] + "…"
	}
	return fmt.Sprintf("API error (HTTP %d): %s", status, body)
}

func extractDecisionErrorMessage(parsed map[string]any) (string, bool) {
	if v, ok := parsed["error"].(map[string]any); ok {
		if m, ok := v["message"].(string); ok {
			return m, true
		}
	}
	if m, ok := parsed["message"].(string); ok {
		return m, true
	}
	return "", false
}
