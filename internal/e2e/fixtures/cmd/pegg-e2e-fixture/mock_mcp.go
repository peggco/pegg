package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"strings"

	json "github.com/goccy/go-json"
)

const (
	mcpProtocolVersion = "2024-11-05"
	mcpToolName        = "e2e_echo"
	mcpEchoPrefix      = "echo: "
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func hasJSONRPCID(id json.RawMessage) bool {
	trimmed := bytes.TrimSpace(id)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func runMockMCP() error {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()

	encode := func(v any) error {
		if err := json.NewEncoder(writer).Encode(v); err != nil {
			return err
		}
		return writer.Flush()
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if !hasJSONRPCID(req.ID) {
			continue
		}

		resp := mcpResponse{JSONRPC: "2.0", ID: req.ID}
		switch req.Method {
		case "initialize":
			resp.Result = map[string]any{
				"protocolVersion": mcpProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "pegg-e2e-mcp", "version": "1.0.0"},
			}
		case "notifications/initialized":
			continue
		case "ping":
			resp.Result = map[string]any{}
		case "tools/list":
			resp.Result = map[string]any{
				"tools": []map[string]any{
					{
						"name":        mcpToolName,
						"description": "Echo the provided text back with an echo prefix.",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"text": map[string]any{
									"type":        "string",
									"description": "Text to echo.",
								},
							},
							"required": []string{"text"},
						},
					},
				},
			}
		case "tools/call":
			var params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			if err := json.Unmarshal(req.Params, &params); err != nil {
				resp.Error = &mcpError{Code: -32602, Message: "invalid tools/call params"}
				break
			}
			if params.Name != mcpToolName {
				resp.Error = &mcpError{Code: -32602, Message: fmt.Sprintf("unknown tool: %s", params.Name)}
				break
			}
			text, _ := params.Arguments["text"].(string)
			resp.Result = map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": mcpEchoPrefix + text},
				},
			}
		default:
			resp.Error = &mcpError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
		}
		if err := encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}
