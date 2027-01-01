package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/peggco/pegg/internal/agent/attach"
	"github.com/peggco/pegg/internal/agent/reminder"
	"github.com/peggco/pegg/internal/agent/tool"
	corehook "github.com/peggco/pegg/internal/core/hook"
	"github.com/peggco/pegg/internal/llm"
)

type runState struct {
	agent              *Agent
	history            []llm.Message
	iterations         int
	usage              llm.Usage
	callBaseCost       float64
	output             string
	finishReason       llm.FinishReason
	modelID            string
	provider           string
	stream             StreamHandler
	pendingAttachments []llm.Attachment
	continuation       string
	emptyResponses     int
	maxTokens          int
	truncations        int
	truncatedOutput    string
	usedCallIDs        map[string]bool
	callIDSeq          int
}

const (
	maxEmptyResponseRetries = 3
	maxTruncationRecoveries = 3
	maxParallelToolCalls    = 8

	defaultEscalatedMaxTokens = 16384

	continuationEmptyResponse = "Your previous turn ended without producing any response content or tool calls. Continue the task and provide the response now."
	continuationTruncated     = "Your previous response was cut off because it reached the output token limit. Continue exactly where you left off, without repeating what you already wrote and without re-introducing the answer."
	continuationThinkingOnly  = "Your previous turn used the whole output token budget on internal reasoning and produced no visible answer. Do not spend more time reasoning about the problem; reply with the answer or the next tool call now."
)

func (a *Agent) run(ctx context.Context, input string, stream StreamHandler) (*RunResult, error) {
	if strings.TrimSpace(input) == "" && len(a.Attachments) == 0 {
		return nil, a.fail(ctx, ErrEmptyInput)
	}
	mi := expandInput(input)
	input = mi.Text
	messageText := a.messageWithAttachments(input)
	if err := a.resolveToolNames(ctx); err != nil {
		return nil, a.fail(ctx, err)
	}
	if err := a.resolveMiddlewareNames(); err != nil {
		return nil, a.fail(ctx, err)
	}
	ctx = a.withSession(ctx)
	resolveModel(ctx, a, input)
	if a.Provider == nil {
		return nil, a.fail(ctx, ErrNoProvider)
	}
	a.publishModelResolved(ctx, input)

	ctx = WithAgent(ctx, a)
	state := &runState{agent: a, stream: stream, maxTokens: a.maxOutputTokens()}
	ctx = WithHistory(ctx, &state.history)
	ctx = WithStream(ctx, stream)
	a.debugf("agent %q started run", a.Name)
	if err := a.chain.BeforeRun(ctx, a.Name, input); err != nil {
		return nil, a.fail(ctx, err)
	}
	a.publish(TopicAgentStarted, AgentStarted{
		AgentID:         a.ID,
		AgentName:       a.Name,
		DisplayName:     a.DisplayName,
		ParentAgentID:   a.ParentAgentID,
		Model:           a.Model,
		Provider:        a.Provider,
		ReasoningEffort: a.ReasoningEffort,
		Agent:           a,
	})
	a.publish(TopicAgentInput, AgentInput{
		AgentID:     a.ID,
		AgentName:   a.Name,
		Model:       a.Model,
		Input:       messageText,
		Attachments: a.Attachments,
	})

	ctx = a.withSession(ctx)
	prov := a.Provider
	state.modelID = a.Model.ID
	state.provider = prov.Name()

	if a.SystemPrompt != "" {
		state.history = append(state.history, llm.SystemMessage(a.SystemPrompt))
	}
	state.history = appendSystemReminders(state.history, mi.SystemReminders)
	if strings.TrimSpace(messageText) != "" {
		state.history = append(state.history, a.userMessage(messageText))
	}
	if len(mi.Calls) > 0 {
		ctx = a.withSession(ctx)
		a.resolveInputCalls(ctx, state, mi.Calls)
	}

	return a.loop(ctx, state, prov)
}

func (a *Agent) resume(ctx context.Context, input string, history []llm.Message, stream StreamHandler) (*RunResult, error) {
	if strings.TrimSpace(input) == "" && len(a.Attachments) == 0 {
		return nil, a.fail(ctx, ErrEmptyInput)
	}
	mi := expandInput(input)
	input = mi.Text
	messageText := a.messageWithAttachments(input)
	if err := a.resolveToolNames(ctx); err != nil {
		return nil, a.fail(ctx, err)
	}
	if err := a.resolveMiddlewareNames(); err != nil {
		return nil, a.fail(ctx, err)
	}
	ctx = a.withSession(ctx)
	resolveModel(ctx, a, input)
	if a.Provider == nil {
		return nil, a.fail(ctx, ErrNoProvider)
	}
	a.publishModelResolved(ctx, input)

	ctx = WithAgent(ctx, a)
	state := &runState{agent: a, stream: stream, maxTokens: a.maxOutputTokens()}
	ctx = WithHistory(ctx, &state.history)
	ctx = WithStream(ctx, stream)
	a.debugf("agent %q resumed run", a.Name)
	if err := a.chain.BeforeRun(ctx, a.Name, input); err != nil {
		return nil, a.fail(ctx, err)
	}
	a.publish(TopicAgentStarted, AgentStarted{
		AgentID:         a.ID,
		AgentName:       a.Name,
		DisplayName:     a.DisplayName,
		ParentAgentID:   a.ParentAgentID,
		Model:           a.Model,
		Provider:        a.Provider,
		ReasoningEffort: a.ReasoningEffort,
		Agent:           a,
	})
	a.publish(TopicAgentInput, AgentInput{
		AgentID:     a.ID,
		AgentName:   a.Name,
		Model:       a.Model,
		Input:       messageText,
		Attachments: a.Attachments,
	})

	ctx = a.withSession(ctx)
	prov := a.Provider
	state.modelID = a.Model.ID
	state.provider = prov.Name()

	state.history = append(state.history, history...)
	state.history = appendSystemReminders(state.history, mi.SystemReminders)
	if strings.TrimSpace(messageText) != "" {
		state.history = append(state.history, a.userMessage(messageText))
	}
	if len(mi.Calls) > 0 {
		ctx = a.withSession(ctx)
		a.resolveInputCalls(ctx, state, mi.Calls)
	}

	return a.loop(ctx, state, prov)
}

func appendSystemReminders(history []llm.Message, reminders []string) []llm.Message {
	for _, r := range reminders {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		history = append(history, llm.SystemMessage("<system-reminder>\n"+r+"\n</system-reminder>"))
	}
	return history
}

func (a *Agent) loop(ctx context.Context, state *runState, prov llm.Provider) (*RunResult, error) {
	defer a.clearDisplayNotifications()
	finished := false
	for a.MaxIterations <= 0 || state.iterations < a.MaxIterations {
		ctx = a.withSession(ctx)
		select {
		case <-ctx.Done():
			return a.partialResult(state), a.fail(ctx, ctx.Err())
		default:
		}
		state.iterations++
		state.finishReason = ""
		a.syncDynamicTools()
		a.drainInjected(state)
		msg, calls, err := a.iterate(ctx, state, prov)
		if err != nil {
			a.publishHookError(ctx, err)
			if msg.Role == llm.RoleAssistant && !emptyAssistantMessage(msg) {
				state.history = append(state.history, msg)
			}
			return a.partialResult(state), a.fail(ctx, err)
		}
		a.debugIteration(state, msg, calls)
		if !emptyAssistantMessage(msg) {
			state.history = append(state.history, msg)
			a.publish(TopicAgentMessage, AgentMessage{
				AgentID:   a.ID,
				AgentName: a.Name,
				Model:     a.Model,
				Message:   msg,
			})
		}
		if len(calls) > 0 {
			ctx = a.withSession(ctx)
			a.executeTools(ctx, state, calls)
			a.attachToolAttachments(state)
			state.emptyResponses = 0
			continue
		}
		if a.HasPendingNotifications() {
			continue
		}
		if a.HasInjectedUserMessages() {
			continue
		}
		if state.finishReason == llm.FinishReasonLength {
			if ctx.Err() != nil {
				return a.partialResult(state), a.fail(ctx, ctx.Err())
			}
			if !a.recoverTruncatedTurn(state, msg) {
				if emptyAssistantMessage(msg) {
					return a.partialResult(state), a.fail(ctx, a.truncatedError(state))
				}
				a.debugf("agent %q stopped after %d truncated continuations", a.Name, state.truncations)
				finished = true
				break
			}
			continue
		}
		if emptyAssistantMessage(msg) {
			if ctx.Err() != nil {
				return a.partialResult(state), a.fail(ctx, ctx.Err())
			}
			canRetry := a.MaxIterations <= 0 || state.iterations < a.MaxIterations
			if !canRetry || state.emptyResponses >= maxEmptyResponseRetries {
				return a.partialResult(state), a.fail(ctx, a.emptyResponseError(state))
			}
			state.emptyResponses++
			state.continuation = continuationEmptyResponse
			continue
		}
		state.emptyResponses = 0
		finished = true
		break
	}

	result := &RunResult{
		AgentName:    a.Name,
		Model:        a.Model,
		Provider:     state.provider,
		Output:       state.truncatedOutput + state.output,
		History:      state.history,
		Usage:        state.usage,
		Iterations:   state.iterations,
		FinishReason: state.finishReason,
	}

	if !finished && a.MaxIterations > 0 {
		err := fmt.Errorf("%w (%d iterations)", ErrMaxIterations, state.iterations)
		a.debugf("agent %q hit max iterations", a.Name)
		a.publish(TopicAgentError, AgentError{AgentID: a.ID, AgentName: a.Name, Model: a.Model, Err: err})
		_ = a.chain.OnError(ctx, err)
		return a.partialResult(state), err
	}

	if err := a.chain.AfterRun(ctx, a.Name, result, nil); err != nil {
		return nil, a.fail(ctx, err)
	}
	a.publish(TopicAgentFinished, AgentFinished{
		AgentID:      a.ID,
		AgentName:    a.Name,
		Model:        a.Model,
		Output:       result.Output,
		Usage:        result.Usage,
		Iterations:   result.Iterations,
		FinishReason: result.FinishReason,
	})
	a.debugf("agent %q finished run in %d iterations", a.Name, state.iterations)
	return result, nil
}

func (a *Agent) messageWithAttachments(input string) string {
	return a.messageWithAttachmentsFor(input, a.Attachments)
}

func (a *Agent) messageWithAttachmentsFor(input string, attachments []llm.Attachment) string {
	block := attach.Block(attachments)
	if block == "" {
		return input
	}
	if strings.TrimSpace(input) == "" {
		return block
	}
	return input + "\n\n" + block
}

func (a *Agent) userMessage(input string) llm.Message {
	atts := attach.MediaAttachments(a.Attachments, a.Model)
	if len(atts) == 0 {
		return llm.UserMessage(input)
	}
	return llm.UserMessage(llm.ContentWithAttachments(input, atts))
}

func (a *Agent) userMessageWith(input string, attachments []llm.Attachment) llm.Message {
	messageText := a.messageWithAttachmentsFor(input, attachments)
	atts := attach.MediaAttachments(attachments, a.Model)
	if len(atts) == 0 {
		return llm.UserMessage(messageText)
	}
	return llm.UserMessage(llm.ContentWithAttachments(messageText, atts))
}

func (a *Agent) drainInjected(state *runState) {
	injected := a.drainInjectedUserMessages()
	for _, inj := range injected {
		state.history = append(state.history, a.userMessageWith(inj.Text, inj.Attachments))
		if state.stream != nil {
			_ = state.stream(StreamEvent{
				Type:        StreamUserMessage,
				AgentID:     a.ID,
				AgentName:   a.Name,
				Model:       a.Model,
				Content:     inj.Text,
				Attachments: inj.Attachments,
			})
		}
		a.publish(TopicAgentInput, AgentInput{
			AgentID:     a.ID,
			AgentName:   a.Name,
			Model:       a.Model,
			Input:       a.messageWithAttachmentsFor(inj.Text, inj.Attachments),
			Attachments: inj.Attachments,
		})
	}
}

func (a *Agent) resolveInputCalls(ctx context.Context, state *runState, calls []llm.ToolCall) {
	msg := llm.AssistantMessage("")
	calls = normalizeToolCalls(state, calls)
	msg.ToolCalls = calls
	state.history = append(state.history, msg)
	ctx = a.withSession(ctx)
	a.executeTools(ctx, state, calls)
	a.attachToolAttachments(state)
}

func normalizeToolCalls(state *runState, calls []llm.ToolCall) []llm.ToolCall {
	if len(calls) == 0 {
		return calls
	}
	if state.usedCallIDs == nil {
		state.usedCallIDs = make(map[string]bool)
		for _, m := range state.history {
			for _, tc := range m.ToolCalls {
				if tc.ID != "" {
					state.usedCallIDs[tc.ID] = true
				}
			}
			if m.Role == llm.RoleTool && m.ToolCallID != "" {
				state.usedCallIDs[m.ToolCallID] = true
			}
		}
	}
	valid := true
	for i := range calls {
		id := calls[i].ID
		if id == "" || state.usedCallIDs[id] {
			valid = false
			break
		}
		for j := 0; j < i; j++ {
			if calls[j].ID == id {
				valid = false
				break
			}
		}
		if !valid {
			break
		}
	}
	if valid {
		for i := range calls {
			state.usedCallIDs[calls[i].ID] = true
		}
		out := make([]llm.ToolCall, len(calls))
		copy(out, calls)
		return out
	}

	out := make([]llm.ToolCall, len(calls))
	copy(out, calls)
	keep := make([]bool, len(out))
	reserved := make(map[string]bool, len(state.usedCallIDs)+len(out))
	for id := range state.usedCallIDs {
		reserved[id] = true
	}
	for i := range out {
		id := out[i].ID
		if id == "" || reserved[id] {
			continue
		}
		keep[i] = true
		reserved[id] = true
	}
	for i := range out {
		if keep[i] {
			state.usedCallIDs[out[i].ID] = true
			continue
		}
		var id string
		for {
			state.callIDSeq++
			id = fmt.Sprintf("call_%d", state.callIDSeq)
			if !reserved[id] {
				break
			}
		}
		reserved[id] = true
		out[i].ID = id
		state.usedCallIDs[id] = true
	}
	return out
}

func (a *Agent) attachToolAttachments(state *runState) {
	if len(state.pendingAttachments) == 0 {
		return
	}
	atts := attach.MediaAttachments(state.pendingAttachments, a.Model)
	state.pendingAttachments = nil
	if len(atts) == 0 {
		return
	}
	names := make([]string, 0, len(atts))
	for _, att := range atts {
		if att.FileName != "" {
			names = append(names, att.FileName)
		}
	}
	text := "Images loaded by the read tool"
	if len(names) > 0 {
		text += ": " + strings.Join(names, ", ")
	}
	state.history = append(state.history, llm.UserMessage(llm.ContentWithAttachments(text, atts)))
}

func emptyAssistantMessage(m llm.Message) bool {
	return m.Role == llm.RoleAssistant && len(m.ToolCalls) == 0 && strings.TrimSpace(llm.MessageText(m)) == ""
}

func (a *Agent) modelOutputLimit() int {
	if a.Model.Config == nil {
		return 0
	}
	return a.Model.Config.MaxOutputTokens
}

func (a *Agent) maxOutputTokens() int {
	limit := a.modelOutputLimit()
	switch {
	case a.MaxTokens <= 0:
		return limit
	case limit > 0 && a.MaxTokens > limit:
		return limit
	default:
		return a.MaxTokens
	}
}

func (a *Agent) recoverTruncatedTurn(state *runState, msg llm.Message) bool {
	if state.truncations >= maxTruncationRecoveries {
		return false
	}
	state.truncations++
	state.emptyResponses = 0
	if emptyAssistantMessage(msg) {
		if !a.escalateOutputBudget(state) {
			return false
		}
		state.continuation = continuationThinkingOnly
		return true
	}
	state.truncatedOutput += llm.MessageText(msg)
	state.continuation = continuationTruncated
	return true
}

func (a *Agent) escalateOutputBudget(state *runState) bool {
	next := state.maxTokens * 2
	if next <= 0 {
		next = defaultEscalatedMaxTokens
	}
	if limit := a.modelOutputLimit(); limit > 0 {
		if next > limit {
			next = limit
		}
		if next <= state.maxTokens {
			return false
		}
	}
	if next == state.maxTokens {
		return false
	}
	state.maxTokens = next
	return true
}

func (a *Agent) emptyResponseError(state *runState) error {
	attempts := state.emptyResponses
	if attempts <= 0 {
		attempts = 1
	}
	return fmt.Errorf("%w after %d attempts (%s)", ErrEmptyResponse, attempts, state.outputDiagnostics())
}

func (a *Agent) truncatedError(state *runState) error {
	hint := "raise the model's max output tokens or lower the reasoning effort"
	if limit := a.modelOutputLimit(); limit > 0 && state.maxTokens >= limit {
		hint = fmt.Sprintf("the model's output limit of %d tokens is already in use; lower the reasoning effort", limit)
	}
	return fmt.Errorf("%w after %d attempts (%s): the model exhausted its output budget before producing a reply — %s",
		ErrResponseTruncated, state.truncations, state.outputDiagnostics(), hint)
}

func (a *Agent) debugIteration(state *runState, msg llm.Message, calls []llm.ToolCall) {
	a.debugf("agent %q iteration %d: finish_reason=%q max_tokens=%d content=%dB reasoning=%dB tool_calls=%d completion_tokens=%d",
		a.Name, state.iterations, state.finishReason, state.maxTokens,
		len(llm.MessageText(msg)), len(reasoningText(msg)), len(calls), state.usage.CompletionTokens)
}

func reasoningText(m llm.Message) string {
	s, _ := m.Reasoning.(string)
	return s
}

func (s *runState) outputDiagnostics() string {
	parts := []string{"finish_reason=" + finishReasonLabel(s.finishReason)}
	if s.maxTokens > 0 {
		parts = append(parts, fmt.Sprintf("output_limit=%d", s.maxTokens))
	}
	if s.usage.CompletionTokens > 0 {
		parts = append(parts, fmt.Sprintf("completion_tokens=%d", s.usage.CompletionTokens))
	}
	if s.usage.CompletionTokensDetails != nil && s.usage.CompletionTokensDetails.ReasoningTokens > 0 {
		parts = append(parts, fmt.Sprintf("reasoning_tokens=%d", s.usage.CompletionTokensDetails.ReasoningTokens))
	}
	return strings.Join(parts, ", ")
}

func finishReasonLabel(r llm.FinishReason) string {
	if strings.TrimSpace(string(r)) == "" {
		return "unknown"
	}
	return string(r)
}

func appendReminder(msgs []llm.Message, text string) []llm.Message {
	if len(msgs) == 0 {
		return append(msgs, llm.SystemMessage(text))
	}
	last := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleUser || msgs[i].Role == llm.RoleTool {
			last = i
			break
		}
	}
	if last < 0 {
		return append(msgs, llm.SystemMessage(text))
	}
	out := append([]llm.Message(nil), msgs...)
	out[last] = llm.AppendMessageText(out[last], text)
	return out
}

func (a *Agent) partialResult(state *runState) *RunResult {
	return &RunResult{
		AgentName:  a.Name,
		Model:      a.Model,
		Provider:   state.provider,
		History:    state.history,
		Usage:      state.usage,
		Iterations: state.iterations,
	}
}

func (a *Agent) iterate(ctx context.Context, state *runState, prov llm.Provider) (llm.Message, []llm.ToolCall, error) {
	req := a.buildRequest(state)

	var standing []reminder.Reminder
	if r := a.StandingReminder(); r != nil {
		if a.CurrentMode() != ModeBuild || r.Tag != "plan_mode" {
			standing = append(standing, *r)
		}
	}
	if a.modePromptFn != nil {
		if text := strings.TrimSpace(a.modePromptFn(a.CurrentMode())); text != "" {
			standing = append(standing, reminder.New("mode", text))
		}
	}
	if formatted := reminder.FormatAll(standing); formatted != "" {
		req.Messages = appendReminder(req.Messages, formatted)
	}

	if notifications := a.drainNotifications(); len(notifications) > 0 {
		if formatted := reminder.FormatAll(notifications); formatted != "" {
			req.Messages = append(req.Messages, llm.SystemMessage(formatted))
		}
	}
	if state.continuation != "" {
		req.Messages = append(req.Messages, llm.SystemMessage(state.continuation))
		state.continuation = ""
	}

	if err := a.chain.BeforeLLM(ctx, req); err != nil {
		return llm.Message{}, nil, err
	}
	a.applyRequestHook(ctx, req)
	ctx = a.withSession(ctx)
	if state.stream != nil {
		return a.iterateStream(ctx, state, prov, req)
	}

	state.callBaseCost = state.usage.Cost
	resp, err := a.chain.InvokeLLM(ctx, req, prov.Chat)
	if err != nil {
		return llm.Message{}, nil, err
	}
	if err := a.chain.AfterLLM(ctx, req, resp); err != nil {
		return llm.Message{}, nil, err
	}
	resp = a.applyResponseHook(ctx, req, resp)

	state.accumulateUsage(resp.Usage)
	a.publishUsage(ctx, state)
	state.output = resp.GetContent()
	state.finishReason = resp.GetFinishReason()

	msg := llm.AssistantMessage(state.output)
	if reasoning := resp.GetReasoning(); reasoning != "" {
		msg.Reasoning = reasoning
	}
	calls := resp.GetToolCalls()
	calls = normalizeToolCalls(state, calls)
	if len(calls) > 0 {
		msg.ToolCalls = calls
	}
	return msg, calls, nil
}

func (a *Agent) iterateStream(ctx context.Context, state *runState, prov llm.Provider, req *llm.Request) (llm.Message, []llm.ToolCall, error) {
	acc := newStreamAccumulator()
	state.callBaseCost = state.usage.Cost
	err := a.chain.InvokeLLMStream(ctx, req, func(chunk llm.StreamChunk) error {
		chunk = a.applyChunkHook(ctx, a.Model.ID, chunk)
		acc.append(chunk)
		if chunk.Usage != nil {
			state.accumulateUsage(*chunk.Usage)
			a.publishUsage(ctx, state)
		}
		if chunk.FinishReason != "" {
			state.finishReason = chunk.FinishReason
		}
		if chunk.Content != "" {
			if err := state.stream(StreamEvent{
				Type:      StreamToken,
				AgentID:   a.ID,
				AgentName: a.Name,
				Content:   chunk.Content,
			}); err != nil {
				return err
			}
			a.publish(TopicAgentToken, AgentToken{
				AgentID:   a.ID,
				AgentName: a.Name,
				Model:     a.Model,
				Content:   chunk.Content,
			})
		}
		if chunk.Reasoning != "" {
			if err := state.stream(StreamEvent{
				Type:      StreamReasoning,
				AgentID:   a.ID,
				AgentName: a.Name,
				Reasoning: chunk.Reasoning,
			}); err != nil {
				return err
			}
			a.publish(TopicAgentToken, AgentToken{
				AgentID:   a.ID,
				AgentName: a.Name,
				Model:     a.Model,
				Reasoning: chunk.Reasoning,
			})
		}
		return nil
	}, prov.ChatStream)
	if err != nil {
		if acc.content.Len() == 0 && len(acc.order) == 0 && acc.reasoning.Len() == 0 {
			return llm.Message{}, nil, err
		}
		msg := llm.AssistantMessage(acc.content.String())
		if acc.reasoning.Len() > 0 {
			msg.Reasoning = acc.reasoning.String()
		}
		calls := acc.toolCalls()
		calls = normalizeToolCalls(state, calls)
		if len(calls) > 0 {
			msg.ToolCalls = calls
		}
		return msg, calls, err
	}

	state.output = acc.content.String()
	msg := llm.AssistantMessage(acc.content.String())
	if acc.reasoning.Len() > 0 {
		msg.Reasoning = acc.reasoning.String()
	}
	calls := acc.toolCalls()
	if len(calls) > 0 {
		msg.ToolCalls = calls
	}

	resp := &llm.Response{
		Model:   req.Model,
		Choices: []llm.Choice{{Index: 0, Message: &msg, FinishReason: &state.finishReason}},
		Usage:   state.usage,
	}
	if err := a.chain.AfterLLM(ctx, req, resp); err != nil {
		return llm.Message{}, nil, err
	}
	resp = a.applyResponseHook(ctx, req, resp)
	if len(resp.Choices) > 0 && resp.Choices[0].Message != nil {
		msg = *resp.Choices[0].Message
		state.output = llm.MessageText(msg)
		if len(msg.ToolCalls) > 0 {
			calls = msg.ToolCalls
		}
	}
	calls = normalizeToolCalls(state, calls)
	if len(calls) > 0 {
		msg.ToolCalls = calls
	}

	for _, call := range calls {
		callCopy := call
		if err := state.stream(StreamEvent{
			Type:      StreamToolCall,
			AgentID:   a.ID,
			AgentName: a.Name,
			ToolCall:  &callCopy,
		}); err != nil {
			return llm.Message{}, nil, err
		}
	}
	if err := state.stream(StreamEvent{
		Type:      StreamDone,
		AgentID:   a.ID,
		AgentName: a.Name,
		Model:     a.Model,
		Content:   acc.content.String(),
		Usage:     &state.usage,
	}); err != nil {
		return llm.Message{}, nil, err
	}
	return msg, calls, nil
}

type toolExecResult struct {
	call        llm.ToolCall
	output      string
	attachments []llm.Attachment
	toolErr     error
	duration    time.Duration
}

func (a *Agent) runTool(ctx context.Context, state *runState, call llm.ToolCall) (res toolExecResult) {
	res = toolExecResult{call: call}
	start := time.Now()
	defer func() { res.duration = time.Since(start) }()

	if a.IsToolDisabled(call.Function.Name) {
		res.output = fmt.Sprintf("Error: tool %q is disabled for this run", call.Function.Name)
		res.toolErr = fmt.Errorf("%w: %s", tool.ErrDisabled, call.Function.Name)
		_ = a.chain.AfterTool(ctx, call, res.output, res.toolErr)
		return res
	}

	if err := a.chain.BeforeTool(ctx, call); err != nil {
		res.output = fmt.Sprintf("Error: tool call aborted by middleware: %v", err)
		res.toolErr = err
		return res
	}

	before, errs := corehook.ApplyFilter(ctx, HookToolBefore, ToolBeforeHook{
		AgentID:   a.ID,
		AgentName: a.Name,
		CallID:    call.ID,
		Tool:      call.Function.Name,
		Arguments: call.Function.Arguments,
	})
	if len(errs) > 0 {
		a.debugf("agent %q tool.before hook: %v", a.Name, errs)
	}
	if before.Blocked {
		reason := strings.TrimSpace(before.Reason)
		if reason == "" {
			reason = "blocked by tool.before hook"
		}
		res.output = "Error: " + reason
		res.toolErr = fmt.Errorf("%w: %s", ErrToolExecutionFailed, reason)
		_ = a.chain.AfterTool(ctx, call, res.output, res.toolErr)
		return res
	}
	if before.Arguments != call.Function.Arguments {
		call.Function.Arguments = before.Arguments
		res.call = call
	}

	t, ok := a.Tools.Get(call.Function.Name)
	if !ok {
		res.output = fmt.Sprintf("Error: tool %q is not registered", call.Function.Name)
		res.toolErr = fmt.Errorf("%w: %s", tool.ErrNotFound, call.Function.Name)
		_ = a.chain.AfterTool(ctx, call, res.output, res.toolErr)
		return res
	}

	emitOutput := func(stream, chunk string) {
		a.publish(TopicAgentToolOutput, AgentToolOutput{
			AgentID:   a.ID,
			AgentName: a.Name,
			Model:     a.Model,
			CallID:    call.ID,
			ToolName:  t.Name(),
			Stream:    stream,
			Chunk:     chunk,
		})
		if state.stream != nil {
			a.streamMu.Lock()
			err := state.stream(StreamEvent{
				Type:       StreamToolOutput,
				AgentID:    a.ID,
				AgentName:  a.Name,
				ToolCallID: call.ID,
				ToolName:   t.Name(),
				ToolStream: stream,
				ToolChunk:  chunk,
			})
			a.streamMu.Unlock()
			_ = err
		}
	}
	toolCtx, rt := tool.WithRuntime(ctx, call.ID, emitOutput)
	defer rt.Close()
	output, toolErr := a.chain.InvokeTool(toolCtx, call, func(ctx context.Context, call llm.ToolCall) (string, error) {
		return t.Execute(ctx, call.Function.Arguments)
	})
	if toolErr != nil {
		res.output = fmt.Sprintf("Error: %v", toolErr)
		res.toolErr = fmt.Errorf("%w: %s: %w", ErrToolExecutionFailed, t.Name(), toolErr)
	} else {
		res.output = output
		res.attachments = rt.Attachments()
	}

	if after, errs := corehook.ApplyFilter(ctx, HookToolAfter, ToolAfterHook{
		AgentID:   a.ID,
		AgentName: a.Name,
		CallID:    call.ID,
		Tool:      call.Function.Name,
		Arguments: call.Function.Arguments,
		Output:    res.output,
		Error:     toolErrorString(res.toolErr),
	}); len(errs) > 0 {
		a.debugf("agent %q tool.after hook: %v", a.Name, errs)
	} else if after.Output != res.output {
		res.output = after.Output
	}

	_ = a.chain.AfterTool(ctx, call, res.output, res.toolErr)
	return res
}

func toolErrorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (a *Agent) executeTools(ctx context.Context, state *runState, calls []llm.ToolCall) {
	if len(calls) == 0 {
		return
	}

	for _, call := range calls {
		if a.debugEnabled() {
			a.debugf("agent %q tool call %q (%s)", a.Name, call.Function.Name, call.ID)
		}
		if a.Bus != nil {
			a.publish(TopicAgentToolCall, AgentToolCall{
				AgentID:   a.ID,
				AgentName: a.Name,
				Model:     a.Model,
				Call:      call,
			})
		}
	}

	results := make([]toolExecResult, len(calls))
	if len(calls) == 1 {
		results[0] = a.runTool(ctx, state, calls[0])
	} else {
		sem := make(chan struct{}, maxParallelToolCalls)
		var wg sync.WaitGroup
		for i, call := range calls {
			i, call := i, call
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				results[i] = a.runTool(ctx, state, call)
			}()
		}
		wg.Wait()
	}

	if cap(state.history)-len(state.history) < len(calls) {
		history := make([]llm.Message, len(state.history), len(state.history)+len(calls))
		copy(history, state.history)
		state.history = history
	}
	for _, res := range results {
		state.history = append(state.history, llm.ToolMessage(res.output, res.call.ID))
		state.pendingAttachments = append(state.pendingAttachments, res.attachments...)
		a.emitToolResult(state, res.call, res.output, res.attachments, res.toolErr, res.duration)
	}
}

func (a *Agent) emitToolResult(state *runState, call llm.ToolCall, output string, attachments []llm.Attachment, toolErr error, duration time.Duration) {
	if a.Bus != nil {
		a.publish(TopicAgentToolResult, AgentToolResult{
			AgentID:     a.ID,
			AgentName:   a.Name,
			Model:       a.Model,
			CallID:      call.ID,
			ToolName:    call.Function.Name,
			Output:      output,
			Attachments: attachments,
			Err:         toolErr,
			Duration:    duration,
		})
	}
	if state.stream != nil {
		callCopy := call
		_ = state.stream(StreamEvent{
			Type:            StreamToolResult,
			AgentID:         a.ID,
			AgentName:       a.Name,
			ToolCall:        &callCopy,
			ToolOutput:      output,
			ToolErr:         toolErr,
			ToolAttachments: attachments,
		})
	}
}

func (a *Agent) buildRequest(state *runState) *llm.Request {
	req := llm.NewRequest(state.modelID, state.history)
	if a.Temperature != 0 {
		req.Temperature = a.Temperature
	}
	if a.TopP != 0 {
		req.TopP = a.TopP
	}
	if state.maxTokens > 0 {
		req.MaxTokens = state.maxTokens
	}
	if a.ReasoningEffort != "" {
		req.ReasoningEffort = a.ReasoningEffort
	}
	if a.structuredName != "" && a.structuredSchema != nil {
		req.WithStructuredOutput(a.structuredName, a.structuredSchema)
	}
	if tools := a.visibleTools(); len(tools) > 0 {
		req.Tools = tools
	}
	return req
}

func (a *Agent) visibleTools() []llm.Tool {
	tools := a.Tools.LLMTools()
	if len(tools) == 0 {
		return tools
	}
	planEnabled := a.planToolsEnabled()
	out := tools[:0]
	for _, t := range tools {
		if a.IsToolDisabled(t.Function.Name) {
			continue
		}
		if !planEnabled && isPlanTool(t.Function.Name) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (a *Agent) fail(ctx context.Context, err error) error {
	a.debugf("agent %q failed: %v", a.Name, err)
	a.publish(TopicAgentError, AgentError{AgentID: a.ID, AgentName: a.Name, Model: a.Model, Err: err})
	_ = a.chain.OnError(ctx, err)
	return err
}

func (s *runState) accumulateUsage(u llm.Usage) {
	s.usage.PromptTokens = u.PromptTokens
	s.usage.CompletionTokens = u.CompletionTokens
	s.usage.TotalTokens = u.TotalTokens
	callCost := u.Cost
	if callCost <= 0 && s.agent != nil {
		callCost = llm.CalculateUsageCost(s.agent.Model.Config, u)
	}
	if callCost < 0 {
		callCost = 0
	}
	s.usage.Cost = s.callBaseCost + callCost
}

type accToolCall struct {
	id        string
	name      string
	typ       string
	arguments strings.Builder
}

type streamAccumulator struct {
	content   strings.Builder
	reasoning strings.Builder
	calls     map[int]*accToolCall
	order     []int
}

func newStreamAccumulator() *streamAccumulator {
	return &streamAccumulator{calls: make(map[int]*accToolCall)}
}

func (a *streamAccumulator) append(chunk llm.StreamChunk) {
	a.content.WriteString(chunk.Content)
	a.reasoning.WriteString(chunk.Reasoning)
	for _, tc := range chunk.ToolCalls {
		acc, ok := a.calls[tc.Index]
		if !ok {
			acc = &accToolCall{}
			a.calls[tc.Index] = acc
			a.order = append(a.order, tc.Index)
		}
		if tc.ID != "" {
			acc.id = tc.ID
		}
		if tc.Type != "" {
			acc.typ = tc.Type
		}
		if tc.Function.Name != "" {
			acc.name = tc.Function.Name
		}
		acc.arguments.WriteString(tc.Function.Arguments)
	}
}

func (a *streamAccumulator) toolCalls() []llm.ToolCall {
	calls := make([]llm.ToolCall, 0, len(a.order))
	for _, idx := range a.order {
		acc := a.calls[idx]
		calls = append(calls, llm.ToolCall{
			Index: idx,
			ID:    acc.id,
			Type:  acc.typ,
			Function: llm.Function{
				Name:      acc.name,
				Arguments: acc.arguments.String(),
			},
		})
	}
	return calls
}
