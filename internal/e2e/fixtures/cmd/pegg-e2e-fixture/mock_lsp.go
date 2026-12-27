package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	json "github.com/goccy/go-json"
)

const lspFakeDiagnosticMessage = "e2e fake diagnostic"

type lspRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type lspResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

func runMockLSP() error {
	reader := bufio.NewReader(os.Stdin)
	writer := bufio.NewWriter(os.Stdout)
	defer writer.Flush()

	markerPath := os.Getenv("PEGG_E2E_LSP_MARKER")
	var markerOnce sync.Once
	writeMarker := func() {
		if markerPath == "" {
			return
		}
		markerOnce.Do(func() {
			_ = os.MkdirAll(filepath.Dir(markerPath), 0o755)
			_ = os.WriteFile(markerPath, []byte("shutdown\n"), 0o644)
		})
	}
	defer writeMarker()

	writeFrame := func(payload any) error {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(writer, "Content-Length: %d\r\n\r\n", len(raw)); err != nil {
			return err
		}
		if _, err := writer.Write(raw); err != nil {
			return err
		}
		return writer.Flush()
	}

	respond := func(id json.RawMessage, result any) error {
		raw := json.RawMessage("null")
		if result != nil {
			b, err := json.Marshal(result)
			if err != nil {
				return err
			}
			raw = b
		}
		return writeFrame(lspResponse{JSONRPC: "2.0", ID: id, Result: raw})
	}

	respondError := func(id json.RawMessage, code int, message string) error {
		return writeFrame(lspResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &mcpError{Code: code, Message: message},
		})
	}

	publishDiagnostics := func(uri string) error {
		if uri == "" {
			return nil
		}
		return writeFrame(map[string]any{
			"jsonrpc": "2.0",
			"method":  "textDocument/publishDiagnostics",
			"params": map[string]any{
				"uri": uri,
				"diagnostics": []map[string]any{
					{
						"range": map[string]any{
							"start": map[string]any{"line": 0, "character": 0},
							"end":   map[string]any{"line": 0, "character": 1},
						},
						"severity": 1,
						"source":   "e2e-lsp",
						"message":  lspFakeDiagnosticMessage,
					},
				},
			},
		})
	}

	documentURI := func(params json.RawMessage) string {
		var parsed struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		if err := json.Unmarshal(params, &parsed); err != nil {
			return ""
		}
		return parsed.TextDocument.URI
	}

	for {
		frame, err := readLSPFrame(reader)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		var req lspRequest
		if err := json.Unmarshal(frame, &req); err != nil {
			continue
		}
		if req.Method == "exit" {
			writeMarker()
			return nil
		}
		if !hasJSONRPCID(req.ID) {
			switch req.Method {
			case "initialized":
			case "textDocument/didOpen", "textDocument/didChange", "textDocument/didSave":
				if err := publishDiagnostics(documentURI(req.Params)); err != nil {
					return err
				}
			}
			continue
		}

		switch req.Method {
		case "initialize":
			if err := respond(req.ID, map[string]any{
				"capabilities": map[string]any{
					"textDocumentSync": map[string]any{
						"openClose": true,
						"change":    1,
						"save":      map[string]any{"includeText": true},
					},
				},
				"serverInfo": map[string]any{"name": "pegg-e2e-lsp", "version": "1.0.0"},
			}); err != nil {
				return err
			}
		case "shutdown":
			writeMarker()
			if err := respond(req.ID, nil); err != nil {
				return err
			}
		default:
			if err := respondError(req.ID, -32601, "method not found: "+req.Method); err != nil {
				return err
			}
		}
	}
}

func readLSPFrame(r *bufio.Reader) ([]byte, error) {
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			if len(strings.TrimSpace(line)) == 0 {
				return nil, err
			}
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if err != nil {
				return nil, err
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "content-length:") {
			value := strings.TrimSpace(trimmed[len("content-length:"):])
			n, perr := strconv.Atoi(value)
			if perr != nil || n <= 0 {
				return nil, fmt.Errorf("invalid Content-Length: %q", value)
			}
			for {
				header, herr := r.ReadString('\n')
				if herr != nil {
					return nil, herr
				}
				if strings.TrimSpace(header) == "" {
					break
				}
			}
			body := make([]byte, n)
			if _, rerr := io.ReadFull(r, body); rerr != nil {
				return nil, rerr
			}
			return body, nil
		}
		if err != nil {
			return nil, err
		}
		if json.Valid([]byte(trimmed)) {
			return []byte(trimmed), nil
		}
	}
}
