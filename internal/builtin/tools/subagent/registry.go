package subagent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/agent"
	"github.com/peggco/pegg/internal/agent/reminder"
	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/event"
	"github.com/peggco/pegg/internal/session"
)

type Status string

const (
	StatusPending     Status = "pending"
	StatusRunning     Status = "running"
	StatusCompleted   Status = "completed"
	StatusFailed      Status = "failed"
	StatusInterrupted Status = "interrupted"
)

const defaultSessionID = "default"

type SubAgent struct {
	Name          string    `json:"name"`
	AgentType     string    `json:"agent"`
	TaskIDs       []string  `json:"task_id,omitempty"`
	Background    bool      `json:"background"`
	ParentAgentID string    `json:"parent_agent_id,omitempty"`
	Status        Status    `json:"status"`
	Output        string    `json:"output,omitempty"`
	Err           string    `json:"error,omitempty"`
	SessionID     string    `json:"session_id,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`

	sessionID string
	agentID   string
	done      chan struct{}
	started   chan struct{}
	startedOK bool
	finished  bool
	cancelled bool
	runSeq    int
}

type cancelEntry struct {
	cancel context.CancelFunc
	seq    int
}

type sessionStore struct {
	file     string
	agents   map[string]*SubAgent
	loaded   bool
	loadOnce sync.Once
	loadErr  error
}

type registry struct {
	mu            sync.Mutex
	writeMu       sync.Mutex
	agentSessions map[string]string
	parents       map[string]*agent.Agent
	sessions      map[string]*sessionStore
	cancels       map[*SubAgent]cancelEntry
	subBus        event.Bus
}

var store = newRegistry()

func newRegistry() *registry {
	return &registry{
		agentSessions: make(map[string]string),
		parents:       make(map[string]*agent.Agent),
		sessions:      make(map[string]*sessionStore),
		cancels:       make(map[*SubAgent]cancelEntry),
	}
}

func (r *registry) init() error {
	if err := config.EnsureProjectConfigDir(); err != nil {
		return fmt.Errorf("subagent: ensure config dir: %w", err)
	}
	return nil
}

func (r *registry) storeFor(sessionID string) (*sessionStore, error) {
	if err := r.init(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	ss, ok := r.sessions[sessionID]
	if !ok {
		ss = &sessionStore{agents: make(map[string]*SubAgent)}
		r.sessions[sessionID] = ss
	}
	r.mu.Unlock()

	ss.loadOnce.Do(func() {
		ss.loadErr = r.loadStore(ss, sessionID)
	})
	if ss.loadErr != nil {
		return nil, ss.loadErr
	}
	return ss, nil
}

func (r *registry) loadStore(ss *sessionStore, sessionID string) error {
	file, err := config.GetProjectConfigPath("subagents", sessionID+".json")
	if err != nil {
		return fmt.Errorf("subagent: config path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("subagent: ensure subagents dir: %w", err)
	}

	data, err := os.ReadFile(file)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("subagent: read file: %w", err)
		}
	}
	if len(data) == 0 && sessionID == defaultSessionID {
		if legacy, lerr := config.GetProjectConfigPath("subagents.json"); lerr == nil {
			if ldata, rerr := os.ReadFile(legacy); rerr == nil {
				data = ldata
			}
		}
	}

	var list []*SubAgent
	if len(data) > 0 {
		if err := json.Unmarshal(data, &list); err != nil {
			return fmt.Errorf("subagent: parse: %w", err)
		}
	}
	changed := false
	r.mu.Lock()
	ss.file = file
	for _, sa := range list {
		if sa.Status == StatusPending || sa.Status == StatusRunning {
			sa.Status = StatusInterrupted
			sa.Err = "interrupted: app restarted"
			sa.UpdatedAt = time.Now()
			changed = true
		}
		sa.done = make(chan struct{})
		if sa.Status == StatusCompleted || sa.Status == StatusFailed || sa.Status == StatusInterrupted {
			sa.finished = true
			close(sa.done)
		}
		sa.sessionID = sessionID
		ss.agents[sa.Name] = sa
	}
	ss.loaded = true
	r.mu.Unlock()

	if changed {
		_ = r.saveStore(ss)
	}
	return nil
}

func (r *registry) saveStore(ss *sessionStore) error {
	r.mu.Lock()
	list := make([]SubAgent, 0, len(ss.agents))
	for _, sa := range ss.agents {
		list = append(list, copyOf(sa))
	}
	file := ss.file
	r.mu.Unlock()

	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.Before(list[j].CreatedAt) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("subagent: marshal: %w", err)
	}

	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	if err := os.WriteFile(file, data, 0o644); err != nil {
		return fmt.Errorf("subagent: write: %w", err)
	}
	return nil
}

func (r *registry) saveFor(sa *SubAgent) {
	if sa == nil || sa.sessionID == "" {
		return
	}
	if ss, err := r.storeFor(sa.sessionID); err == nil {
		_ = r.saveStore(ss)
	}
}

func (r *registry) sessionFor(parent *agent.Agent) string {
	if parent == nil {
		return defaultSessionID
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if id := r.agentSessions[parent.ID]; id != "" {
		return id
	}
	return defaultSessionID
}

func (r *registry) subscribe(bus event.Bus) {
	if bus == nil {
		return
	}
	r.mu.Lock()
	if r.subBus == bus {
		r.mu.Unlock()
		return
	}
	r.subBus = bus
	r.mu.Unlock()

	bus.Subscribe(agent.TopicAgentStarted, func(started agent.AgentStarted) {
		r.onStarted(started.AgentID)
	})
	bus.Subscribe(agent.TopicAgentFinished, func(finished agent.AgentFinished) {
		r.onFinished(finished.AgentID, finished.Output)
	})
	bus.Subscribe(agent.TopicAgentError, func(errEv agent.AgentError) {
		r.onError(errEv.AgentID, errEv.Err)
	})
	bus.Subscribe(session.TopicSessionAttached, func(attached session.SessionAttached) {
		r.onSessionAttached(attached.AgentID, attached.SessionID)
	})
	bus.Subscribe(session.TopicSessionResume, func(resume session.SessionResume) {
		r.onSessionResume(resume.AgentID, resume.SessionID)
	})
	bus.Subscribe(agent.TopicSubAgentCancel, func(cancel agent.SubAgentCancel) {
		r.cancelRuns(cancel.SessionID, cancel.ParentAgentID)
	})
	bus.Subscribe(session.TopicSessionDeleted, func(deleted session.SessionDeleted) {
		r.cancelRuns(deleted.SessionID, "")
	})
}

func (r *registry) trackCancel(sa *SubAgent, cancel context.CancelFunc) int {
	if sa == nil || cancel == nil {
		return 0
	}
	r.mu.Lock()
	sa.runSeq++
	seq := sa.runSeq
	r.cancels[sa] = cancelEntry{cancel: cancel, seq: seq}
	r.mu.Unlock()
	return seq
}

func (r *registry) untrackCancel(sa *SubAgent, seq int) {
	r.mu.Lock()
	if entry, ok := r.cancels[sa]; ok && entry.seq == seq {
		delete(r.cancels, sa)
	}
	r.mu.Unlock()
}

func (r *registry) cancelRuns(sessionID, parentAgentID string) {
	if sessionID == "" && parentAgentID == "" {
		return
	}
	r.mu.Lock()
	var cancels []context.CancelFunc
	for sa, entry := range r.cancels {
		if (sessionID == "" || sa.sessionID != sessionID) &&
			(parentAgentID == "" || sa.ParentAgentID != parentAgentID) {
			continue
		}
		sa.cancelled = true
		cancels = append(cancels, entry.cancel)
	}
	r.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (r *registry) onSessionAttached(agentID, sessionID string) {
	if sessionID == "" {
		return
	}
	r.mu.Lock()
	r.agentSessions[agentID] = sessionID
	r.mu.Unlock()
	if sa := r.byAgentID(agentID); sa != nil {
		sa.SessionID = sessionID
	}
}

func (r *registry) onSessionResume(agentID, sessionID string) {
	if agentID == "" || sessionID == "" {
		return
	}
	r.mu.Lock()
	r.agentSessions[agentID] = sessionID
	r.mu.Unlock()
}

func (r *registry) byAgentID(agentID string) *SubAgent {
	if agentID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ss := range r.sessions {
		for _, sa := range ss.agents {
			if sa.agentID == agentID {
				return sa
			}
		}
	}
	return nil
}

func SessionIDs() map[string]struct{} {
	ids := make(map[string]struct{})
	if err := store.init(); err != nil {
		return ids
	}
	store.mu.Lock()
	for _, ss := range store.sessions {
		for _, sa := range ss.agents {
			if sa.SessionID != "" {
				ids[sa.SessionID] = struct{}{}
			}
		}
	}
	store.mu.Unlock()

	dirs := make([]string, 0, 2)
	if dir, err := config.GetProjectConfigPath("subagents"); err == nil {
		dirs = append(dirs, dir)
	}
	if global, err := config.GetConfigDir(); err == nil {
		matches, _ := filepath.Glob(filepath.Join(global, "projects", "*", "subagents"))
		dirs = append(dirs, matches...)
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				continue
			}
			var list []*SubAgent
			if err := json.Unmarshal(data, &list); err != nil {
				continue
			}
			for _, sa := range list {
				if sa.SessionID != "" {
					ids[sa.SessionID] = struct{}{}
				}
			}
		}
	}
	return ids
}

func IsSubagentSession(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	_, ok := SessionIDs()[sessionID]
	return ok
}

func (r *registry) onStarted(agentID string) {
	sa := r.byAgentID(agentID)
	if sa == nil {
		return
	}
	r.start(sa)
	r.mu.Lock()
	if sa.started != nil && !sa.startedOK {
		sa.startedOK = true
		close(sa.started)
	}
	r.mu.Unlock()
}

func (r *registry) waitStarted(sa *SubAgent, timeout time.Duration) bool {
	if sa == nil {
		return false
	}
	r.mu.Lock()
	ch := sa.started
	started := sa.startedOK
	r.mu.Unlock()
	if started {
		return true
	}
	if ch == nil || timeout <= 0 {
		return false
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return true
	case <-timer.C:
		return false
	}
}

func (r *registry) onFinished(agentID, output string) {
	if sa := r.byAgentID(agentID); sa != nil {
		r.finish(sa, output, nil)
	}
}

func (r *registry) onError(agentID string, err error) {
	if sa := r.byAgentID(agentID); sa != nil {
		r.finish(sa, "", err)
	}
}

func (r *registry) spawn(name, agentType string, taskIDs []string, background bool, parentAgent *agent.Agent) (*SubAgent, error) {
	sessionID := r.sessionFor(parentAgent)
	ss, err := r.storeFor(sessionID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var parentID string
	if parentAgent != nil {
		parentID = parentAgent.ID
		r.mu.Lock()
		r.parents[parentID] = parentAgent
		r.mu.Unlock()
	}
	sa := &SubAgent{
		Name:          name,
		AgentType:     agentType,
		TaskIDs:       taskIDs,
		Background:    background,
		ParentAgentID: parentID,
		Status:        StatusPending,
		CreatedAt:     now,
		UpdatedAt:     now,
		done:          make(chan struct{}),
		started:       make(chan struct{}),
		sessionID:     sessionID,
	}
	r.mu.Lock()
	if _, ok := ss.agents[name]; ok {
		r.mu.Unlock()
		return nil, fmt.Errorf("subagent: duplicate name %q (names must be unique)", name)
	}
	ss.agents[name] = sa
	r.mu.Unlock()
	if err := r.saveStore(ss); err != nil {
		return nil, err
	}
	return sa, nil
}

func (r *registry) resume(name string, parent *agent.Agent) (*SubAgent, error) {
	ss, err := r.storeFor(r.sessionFor(parent))
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	sa, ok := ss.agents[name]
	if !ok {
		r.mu.Unlock()
		return nil, fmt.Errorf("subagent: no subagent named %q", name)
	}
	if !sa.finished {
		r.mu.Unlock()
		return nil, fmt.Errorf("subagent: %q is still running", name)
	}
	if parent != nil {
		r.parents[parent.ID] = parent
		sa.ParentAgentID = parent.ID
	}
	sa.finished = false
	sa.cancelled = false
	sa.Status = StatusPending
	sa.done = make(chan struct{})
	sa.started = make(chan struct{})
	sa.startedOK = false
	sa.UpdatedAt = time.Now()
	r.mu.Unlock()

	if err := r.saveStore(ss); err != nil {
		return nil, err
	}
	return sa, nil
}

func (r *registry) setAgentID(name, agentID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ss := range r.sessions {
		if sa, ok := ss.agents[name]; ok {
			sa.agentID = agentID
			return
		}
	}
}

func (r *registry) start(sa *SubAgent) {
	r.mu.Lock()
	if sa.finished {
		r.mu.Unlock()
		return
	}
	sa.Status = StatusRunning
	sa.UpdatedAt = time.Now()
	r.mu.Unlock()
	r.saveFor(sa)
}

func (r *registry) finish(sa *SubAgent, output string, err error) {
	r.mu.Lock()
	if sa.finished {
		if output != "" && !sa.cancelled {
			sa.Output = output
		}
		if err != nil && sa.Err == "" && !sa.cancelled {
			sa.Err = err.Error()
		}
		r.mu.Unlock()
		r.saveFor(sa)
		return
	}
	sa.finished = true
	wasCancelled := sa.cancelled
	sa.UpdatedAt = time.Now()
	if wasCancelled {
		sa.Output = ""
		sa.Status = StatusInterrupted
		sa.Err = "canceled"
	} else if err != nil {
		sa.Output = output
		sa.Status = StatusFailed
		sa.Err = err.Error()
	} else {
		sa.Output = output
		sa.Status = StatusCompleted
	}
	close(sa.done)

	var (
		notify    bool
		parent    *agent.Agent
		rem       reminder.Reminder
		detach    bool
		msgName   = sa.Name
		msgIDs    = append([]string(nil), sa.TaskIDs...)
		msgOut    = output
		msgErr    = ""
		msgSessID = sa.sessionID
	)
	if err != nil {
		msgErr = err.Error()
	}
	if sa.Background && sa.ParentAgentID != "" && !wasCancelled {
		if p, ok := r.parents[sa.ParentAgentID]; ok {
			parent = p
			notify = true
			if msgSessID == "" {
				msgSessID = r.agentSessions[sa.ParentAgentID]
			}
			if err != nil {
				rem = reminder.SubAgentFailed(sa.Name, sa.TaskIDs, err.Error())
			} else {
				rem = reminder.SubAgentDone(sa.Name, sa.TaskIDs, output)
			}
			detach = !r.otherBackgroundRunning(sa.ParentAgentID, sa)
		}
	}
	parentAgentID := sa.ParentAgentID
	r.mu.Unlock()

	if notify && parent != nil {
		parent.QueueNotification(rem)
		if detach {
			parent.DetachReminder()
		}
		if parent.Bus != nil {
			sessionID := msgSessID
			if sessionID == "" {
				sessionID = parent.SessionID()
			}
			n := agent.SubAgentNotification{
				ParentAgentID: parentAgentID,
				Parent:        parent,
				SessionID:     sessionID,
				SubAgentName:  msgName,
				TaskIDs:       msgIDs,
				Output:        msgOut,
			}
			if msgErr != "" {
				n.Err = msgErr
			}
			parent.Bus.Publish(agent.TopicSubAgentNotification, n)
		}
	}

	r.saveFor(sa)
}

func (r *registry) otherBackgroundRunning(parentID string, except *SubAgent) bool {
	for _, ss := range r.sessions {
		for _, sa := range ss.agents {
			if sa == except || sa.ParentAgentID != parentID || !sa.Background {
				continue
			}
			if !sa.finished {
				return true
			}
		}
	}
	return false
}

func (r *registry) get(name string, parent *agent.Agent) (SubAgent, bool) {
	ss, err := r.storeFor(r.sessionFor(parent))
	if err != nil {
		return SubAgent{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	sa, ok := ss.agents[name]
	if !ok {
		return SubAgent{}, false
	}
	return copyOf(sa), true
}

func (r *registry) all(parent *agent.Agent) []SubAgent {
	ss, err := r.storeFor(r.sessionFor(parent))
	if err != nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SubAgent, 0, len(ss.agents))
	for _, sa := range ss.agents {
		out = append(out, copyOf(sa))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (r *registry) filter(names []string, parent *agent.Agent) ([]SubAgent, error) {
	out := make([]SubAgent, 0, len(names))
	for _, n := range names {
		sa, ok := r.get(n, parent)
		if !ok {
			return nil, fmt.Errorf("subagent: no subagent named %q", n)
		}
		out = append(out, sa)
	}
	return out, nil
}

func copyOf(sa *SubAgent) SubAgent {
	return SubAgent{
		Name:          sa.Name,
		AgentType:     sa.AgentType,
		TaskIDs:       append([]string(nil), sa.TaskIDs...),
		Background:    sa.Background,
		ParentAgentID: sa.ParentAgentID,
		Status:        sa.Status,
		Output:        sa.Output,
		Err:           sa.Err,
		SessionID:     sa.SessionID,
		CreatedAt:     sa.CreatedAt,
		UpdatedAt:     sa.UpdatedAt,
	}
}

func formatStatuses(sas []SubAgent) string {
	if len(sas) == 0 {
		return "No subagents.\n"
	}
	var b strings.Builder
	for _, sa := range sas {
		fmt.Fprintf(&b, "%s %s (agent: %s, background: %v)\n", sa.Status, sa.Name, sa.AgentType, sa.Background)
		if len(sa.TaskIDs) > 0 {
			fmt.Fprintf(&b, "   task_id: %s\n", strings.Join(sa.TaskIDs, ", "))
		}
		if sa.Status == StatusCompleted {
			fmt.Fprintf(&b, "   response:\n%s\n", sa.Output)
		}
		if (sa.Status == StatusFailed || sa.Status == StatusInterrupted) && sa.Err != "" {
			fmt.Fprintf(&b, "   error: %s\n", sa.Err)
		}
	}
	return b.String()
}
