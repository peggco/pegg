//go:build e2e

package e2e_test

import (
	"bufio"
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	json "github.com/goccy/go-json"
	_ "modernc.org/sqlite"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/e2e/fixtures"
	"github.com/peggco/pegg/internal/e2e/harness"
	"github.com/peggco/pegg/internal/session"
)

func newWorkspace(t *testing.T, mutate func(*config.Config)) *harness.Workspace {
	t.Helper()
	ws := harness.SetupWorkspace(t, mutate)
	seedLLMCache(t, ws)
	return ws
}

func newInProcessWorkspace(t *testing.T, mutate func(*config.Config)) *harness.Workspace {
	t.Helper()
	t.Setenv("PEGG_E2E_LLM_URL", "")
	ws := newWorkspace(t, mutate)
	if ws.Server == nil {
		t.Fatal("expected in-process fixture server")
	}
	return ws
}

func seedLLMCache(t *testing.T, ws *harness.Workspace) {
	t.Helper()
	dir := filepath.Join(ws.Home, config.GlobalConfigDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create config dir: %v", err)
	}
	dbPath := filepath.Join(dir, "cache.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open cache db: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS cache (key TEXT PRIMARY KEY, value BLOB);`); err != nil {
		t.Fatalf("create cache table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO cache (key, value) VALUES ('models_cache_v2', '{}') ON CONFLICT(key) DO UPDATE SET value = excluded.value`); err != nil {
		t.Fatalf("seed model prices: %v", err)
	}
}

func runCLI(t *testing.T, ws *harness.Workspace, args ...string) string {
	t.Helper()
	stdout, stderr, code := ws.Run(t, args...)
	if code != 0 {
		t.Fatalf("pegg %v exited %d\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
	}
	return stdout + stderr
}

func runCLIInput(t *testing.T, ws *harness.Workspace, input string, args ...string) string {
	t.Helper()
	stdout, stderr, code := ws.RunInput(input, args...)
	if code != 0 {
		t.Fatalf("pegg %v exited %d\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
	}
	return stdout + stderr
}

func runScenario(t *testing.T, ws *harness.Workspace, model, message string) string {
	t.Helper()
	return runCLI(t, ws, "run", "--provider", "e2e", "--model", model, message)
}

func assertContains(t *testing.T, label, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Fatalf("%s missing %q:\n%s", label, want, text)
		}
	}
}

func assertNotContains(t *testing.T, label, text string, rejects ...string) {
	t.Helper()
	for _, reject := range rejects {
		if strings.Contains(text, reject) {
			t.Fatalf("%s unexpectedly contains %q:\n%s", label, reject, text)
		}
	}
}

func waitFor(t *testing.T, timeout time.Duration, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if fn() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func cliSessionList(t *testing.T, ws *harness.Workspace) string {
	t.Helper()
	return runCLI(t, ws, "sessions", "list")
}

func sessionIDFromList(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		id := fields[0]
		if len(id) == 36 && strings.Count(id, "-") == 4 {
			return id
		}
	}
	t.Fatalf("no session id found in output:\n%s", out)
	return ""
}

func openSessionStore(t *testing.T, ws *harness.Workspace) *session.SQLiteStore {
	t.Helper()
	store, err := session.NewSQLiteStoreAt(filepath.Join(ws.Home, config.GlobalConfigDirName, "sessions.db"))
	if err != nil {
		t.Fatalf("open session store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func sessionMessages(t *testing.T, ws *harness.Workspace, sessionID string) []session.Message {
	t.Helper()
	store := openSessionStore(t, ws)
	msgs, err := store.Messages(sessionID)
	if err != nil {
		t.Fatalf("read session messages %s: %v", sessionID, err)
	}
	return msgs
}

func messagesText(msgs []session.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(string(m.Role))
		b.WriteString(": ")
		b.WriteString(fmt.Sprint(m.Content))
		if m.Reasoning != nil {
			b.WriteString("\nreasoning: ")
			b.WriteString(fmt.Sprint(m.Reasoning))
		}
		for _, tc := range m.ToolCalls {
			b.WriteString("\ntool: ")
			b.WriteString(tc.Function.Name)
			b.WriteString(" ")
			b.WriteString(tc.Function.Arguments)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func findMessageID(t *testing.T, msgs []session.Message, role, contains string, last bool) string {
	t.Helper()
	for i := len(msgs) - 1; i >= 0; i-- {
		if !last {
			i = 0
			for ; i < len(msgs); i++ {
				if string(msgs[i].Role) == role && strings.Contains(messagesText([]session.Message{msgs[i]}), contains) {
					return msgs[i].ID
				}
			}
			break
		}
		if string(msgs[i].Role) == role && strings.Contains(messagesText([]session.Message{msgs[i]}), contains) {
			return msgs[i].ID
		}
	}
	t.Fatalf("no %s message containing %q in:\n%s", role, contains, messagesText(msgs))
	return ""
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type acpNote struct {
	Method string
	Params json.RawMessage
	Raw    string
}

type acpClient struct {
	t    *testing.T
	cmd  *exec.Cmd
	in   io.WriteCloser
	done chan struct{}

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int
	pending map[string]chan rpcMessage
	notes   []acpNote
	reqs    []acpNote
	handler func(method string, params json.RawMessage) (any, *rpcError)
	readErr error
	stderr  bytes.Buffer
	closed  bool
}

func rawIDString(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	return s
}

func startACP(t *testing.T, ws *harness.Workspace, extraEnv ...string) *acpClient {
	t.Helper()
	cmd := exec.Command(harness.BinaryPath(t), "serve", "--acp", "--stdio")
	cmd.Dir = ws.Root
	cmd.Env = ws.Env(extraEnv...)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("acp stdin pipe: %v", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("acp stdout pipe: %v", err)
	}
	c := &acpClient{
		t:       t,
		cmd:     cmd,
		in:      in,
		done:    make(chan struct{}),
		pending: make(map[string]chan rpcMessage),
	}
	cmd.Stderr = &c.stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start pegg acp: %v", err)
	}
	go c.readLoop(out)
	t.Cleanup(c.stop)
	return c
}

func (c *acpClient) readLoop(out io.Reader) {
	defer close(c.done)
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 64*1024), 32<<20)
	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		var msg rpcMessage
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			continue
		}
		c.handleIncoming(msg, raw)
	}
	c.mu.Lock()
	if err := scanner.Err(); err != nil {
		c.readErr = err
	}
	c.mu.Unlock()
}

func (c *acpClient) handleIncoming(msg rpcMessage, raw string) {
	idStr := rawIDString(msg.ID)
	if msg.Method == "" {
		if idStr == "" {
			return
		}
		c.mu.Lock()
		ch, ok := c.pending[idStr]
		if ok {
			delete(c.pending, idStr)
		}
		c.mu.Unlock()
		if ok {
			select {
			case ch <- msg:
			default:
			}
		}
		return
	}
	if idStr == "" {
		c.mu.Lock()
		c.notes = append(c.notes, acpNote{Method: msg.Method, Params: msg.Params, Raw: raw})
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	c.reqs = append(c.reqs, acpNote{Method: msg.Method, Params: msg.Params, Raw: raw})
	h := c.handler
	c.mu.Unlock()
	go func() {
		var result any
		var rpcErr *rpcError
		if h != nil {
			result, rpcErr = h(msg.Method, msg.Params)
		} else {
			rpcErr = &rpcError{Code: -32601, Message: "unhandled client method: " + msg.Method}
		}
		resp := map[string]any{
			"jsonrpc": "2.0",
			"id":      msg.ID,
		}
		if rpcErr != nil {
			resp["error"] = rpcErr
		} else {
			resp["result"] = result
		}
		_ = c.writeFrame(resp)
	}()
}

func (c *acpClient) stop() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	_ = c.in.Close()
	waitCh := make(chan error, 1)
	go func() { waitCh <- c.cmd.Wait() }()
	select {
	case <-waitCh:
	case <-time.After(3 * time.Second):
		_ = c.cmd.Process.Kill()
		<-waitCh
	}
}

func (c *acpClient) writeFrame(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.in.Write(data)
	return err
}

func (c *acpClient) setRequestHandler(fn func(method string, params json.RawMessage) (any, *rpcError)) {
	c.mu.Lock()
	c.handler = fn
	c.mu.Unlock()
}

func (c *acpClient) callErr(method string, params any, timeout time.Duration) (json.RawMessage, *rpcError, error) {
	c.mu.Lock()
	c.nextID++
	id := fmt.Sprintf("e2e-%d", c.nextID)
	ch := make(chan rpcMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		payload["params"] = params
	}
	if err := c.writeFrame(payload); err != nil {
		return nil, nil, fmt.Errorf("write %s: %w", method, err)
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case msg := <-ch:
		if msg.Error != nil {
			return msg.Result, msg.Error, nil
		}
		return msg.Result, nil, nil
	case <-timer.C:
		return nil, nil, fmt.Errorf("acp call %s timed out after %s (stderr: %s)", method, timeout, c.stderrString())
	case <-c.done:
		return nil, nil, fmt.Errorf("acp process exited during %s (stderr: %s)", method, c.stderrString())
	}
}

func (c *acpClient) stderrString() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr != nil {
		return c.stderr.String() + " (read error: " + c.readErr.Error() + ")"
	}
	return c.stderr.String()
}

func (c *acpClient) mustCall(t *testing.T, method string, params any) json.RawMessage {
	t.Helper()
	raw, rpcErr, err := c.callErr(method, params, 30*time.Second)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	if rpcErr != nil {
		t.Fatalf("%s rpc error %d: %s", method, rpcErr.Code, rpcErr.Message)
	}
	return raw
}

func (c *acpClient) notify(params any, method string) {
	if err := c.writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	}); err != nil {
		c.t.Fatalf("write notification %s: %v", method, err)
	}
}

func (c *acpClient) notesSnapshot() []acpNote {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]acpNote(nil), c.notes...)
}

func (c *acpClient) reqsSnapshot() []acpNote {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]acpNote(nil), c.reqs...)
}

func (c *acpClient) waitNote(t *testing.T, timeout time.Duration, method string, contains ...string) acpNote {
	t.Helper()
	var found *acpNote
	waitFor(t, timeout, fmt.Sprintf("notification %s containing %v", method, contains), func() bool {
		for _, n := range c.notesSnapshot() {
			if method != "" && n.Method != method {
				continue
			}
			ok := true
			for _, want := range contains {
				if !strings.Contains(n.Raw, want) {
					ok = false
					break
				}
			}
			if ok {
				copy := n
				found = &copy
				return true
			}
		}
		return false
	})
	return *found
}

func (c *acpClient) waitRequest(t *testing.T, timeout time.Duration, method string, contains ...string) acpNote {
	t.Helper()
	var found *acpNote
	waitFor(t, timeout, fmt.Sprintf("request %s containing %v", method, contains), func() bool {
		for _, n := range c.reqsSnapshot() {
			if method != "" && n.Method != method {
				continue
			}
			ok := true
			for _, want := range contains {
				if !strings.Contains(n.Raw, want) {
					ok = false
					break
				}
			}
			if ok {
				copy := n
				found = &copy
				return true
			}
		}
		return false
	})
	return *found
}

func (c *acpClient) initialize(t *testing.T) json.RawMessage {
	t.Helper()
	return c.mustCall(t, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]any{"name": "pegg-e2e-test", "version": "1.0.0"},
	})
}

type acpNewSession struct {
	SessionID     string `json:"sessionId"`
	PeggSessionID string
	Raw           string
}

func (c *acpClient) newSession(t *testing.T, cwd string) acpNewSession {
	t.Helper()
	raw := c.mustCall(t, "session/new", map[string]any{"cwd": cwd, "mcpServers": []any{}})
	var res struct {
		SessionID string         `json:"sessionId"`
		Meta      map[string]any `json:"_meta"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("parse session/new: %v (%s)", err, raw)
	}
	if res.SessionID == "" {
		t.Fatalf("session/new returned empty sessionId: %s", raw)
	}
	peggID, _ := res.Meta["com.pegg/sessionId"].(string)
	return acpNewSession{SessionID: res.SessionID, PeggSessionID: peggID, Raw: string(raw)}
}

func (c *acpClient) setModel(t *testing.T, sessionID, method, model string) {
	t.Helper()
	if method == "" {
		method = "session/set_model"
	}
	raw := c.mustCall(t, method, map[string]any{"sessionId": sessionID, "modelId": model})
	if !strings.Contains(string(raw), model) {
		t.Fatalf("%s result missing model %q: %s", method, model, raw)
	}
}

type acpPromptResult struct {
	StopReason string
	Meta       map[string]json.RawMessage
	Raw        string
}

func parsePromptResult(raw json.RawMessage) acpPromptResult {
	var res struct {
		StopReason string                     `json:"stopReason"`
		Meta       map[string]json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(raw, &res)
	return acpPromptResult{StopReason: res.StopReason, Meta: res.Meta, Raw: string(raw)}
}

func (c *acpClient) prompt(t *testing.T, sessionID, text string) acpPromptResult {
	t.Helper()
	raw := c.mustCall(t, "session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]any{{"type": "text", "text": text}},
	})
	return parsePromptResult(raw)
}

type promptCall struct {
	result acpPromptResult
	rpcErr *rpcError
	err    error
}

func (c *acpClient) startPrompt(sessionID, text string) <-chan promptCall {
	ch := make(chan promptCall, 1)
	go func() {
		raw, rpcErr, err := c.callErr("session/prompt", map[string]any{
			"sessionId": sessionID,
			"prompt":    []map[string]any{{"type": "text", "text": text}},
		}, 30*time.Second)
		ch <- promptCall{result: parsePromptResult(raw), rpcErr: rpcErr, err: err}
	}()
	return ch
}

func (c *acpClient) cancel(sessionID string) {
	c.notify(map[string]any{"sessionId": sessionID}, "session/cancel")
}

func waitPrompt(t *testing.T, ch <-chan promptCall, timeout time.Duration) acpPromptResult {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("session/prompt: %v", res.err)
		}
		if res.rpcErr != nil {
			t.Fatalf("session/prompt rpc error %d: %s", res.rpcErr.Code, res.rpcErr.Message)
		}
		return res.result
	case <-timer.C:
		t.Fatalf("session/prompt did not return within %s", timeout)
		return acpPromptResult{}
	}
}

func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func startHTTPServer(t *testing.T, ws *harness.Workspace) string {
	t.Helper()
	port := freeLocalPort(t)
	cmd := exec.Command(harness.BinaryPath(t), "serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port))
	cmd.Dir = ws.Root
	cmd.Env = ws.Env()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start pegg serve: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{Timeout: time.Second}
	waitFor(t, 10*time.Second, "http server health (stderr: "+stderr.String()+")", func() bool {
		resp, err := client.Get(base + "/api/health")
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusUnauthorized
	})
	return base
}

func httpJSON(t *testing.T, method, url string, headers map[string]string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response %s %s: %v", method, url, err)
	}
	return resp.StatusCode, data
}

func scenarioModels() []string {
	return []string{
		fixtures.ModelEcho,
		fixtures.ModelTools,
		fixtures.ModelEdit,
		fixtures.ModelShell,
		fixtures.ModelPermission,
		fixtures.ModelAsk,
		fixtures.ModelSubagent,
		fixtures.ModelFullTools,
		fixtures.ModelMCP,
		fixtures.ModelLSP,
		fixtures.ModelWeb,
		fixtures.ModelSlow,
		fixtures.ModelError,
	}
}
