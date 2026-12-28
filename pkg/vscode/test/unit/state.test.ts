import { describe, expect, it } from 'vitest';
import {
  addAttachment,
  addNotice,
  appendUser,
  applyUpdate,
  clearConversation,
  initialState,
  removeAttachment,
} from '../../src/chat/state';

describe('chat state', () => {
  it('appends streamed assistant chunks to one message', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'agent_message_chunk',
      messageId: 'm1',
      content: { type: 'text', text: 'Hello' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'agent_message_chunk',
      messageId: 'm1',
      content: { type: 'text', text: ' world' },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({ kind: 'assistant', text: 'Hello world' });
  });

  it('upserts tool calls and captures diffs', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call',
      toolCallId: 't1',
      title: 'edit: main.go',
      kind: 'edit',
      status: 'pending',
      rawInput: { filePath: 'main.go' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call_update',
      toolCallId: 't1',
      status: 'completed',
      rawOutput: 'ok',
      content: [{ type: 'diff', diff: { path: 'main.go', oldText: 'a', newText: 'b' } }],
    });
    expect(state.items).toHaveLength(1);
    const item = state.items[0];
    expect(item.kind).toBe('tool');
    if (item.kind === 'tool') {
      expect(item.tool.status).toBe('completed');
      expect(item.tool.diff?.newText).toBe('b');
    }
  });

  it('keeps text before and after a tool call in separate segments', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'agent_message_chunk',
      messageId: 'before',
      content: { type: 'text', text: 'before' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call',
      toolCallId: 't1',
      title: 'bash: ls',
      kind: 'other',
      status: 'pending',
    });
    state = applyUpdate(state, {
      sessionUpdate: 'agent_message_chunk',
      messageId: 'after',
      content: { type: 'text', text: 'after' },
    });
    expect(state.items.map((item) => item.kind)).toEqual(['assistant', 'tool', 'assistant']);
    const tool = state.items[1];
    if (tool.kind === 'tool') expect(tool.tool.kind).toBe('execute');
  });

  it('merges consecutive assistant chunks with different message ids', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'agent_message_chunk',
      messageId: 'a1',
      _meta: { 'com.pegg/agentName': 'orchestrator' },
      content: { type: 'text', text: 'One ' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'agent_message_chunk',
      messageId: 'a2',
      _meta: { 'com.pegg/agentName': 'orchestrator' },
      content: { type: 'text', text: 'response' },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({ kind: 'assistant', text: 'One response' });
  });

  it('merges consecutive reasoning segments into one block', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'agent_thought_chunk',
      messageId: 'r1',
      _meta: { 'com.pegg/agentName': 'orchestrator' },
      content: { type: 'text', text: 'I should' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'agent_thought_chunk',
      messageId: 'r2',
      _meta: { 'com.pegg/agentName': 'orchestrator' },
      content: { type: 'text', text: ' inspect the repo' },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({ kind: 'reasoning', text: 'I should inspect the repo' });
  });

  it('tracks plan, usage, mode, model and commands', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'plan',
      entries: [{ content: 'one', status: 'pending' }],
    });
    state = applyUpdate(state, { sessionUpdate: 'usage_update', used: 10, size: 100, cost: { amount: 0.1, currency: 'USD' } });
    state = applyUpdate(state, { sessionUpdate: 'current_mode_update', currentModeId: 'plan' });
    state = applyUpdate(state, {
      sessionUpdate: 'config_option_update',
      configOptions: [{ id: 'model', name: 'Model', type: 'select', currentValue: 'gpt' }],
    });
    state = applyUpdate(state, {
      sessionUpdate: 'available_commands_update',
      availableCommands: [{ name: 'init', description: '' }],
    });
    expect(state.plan[0].content).toBe('one');
    expect(state.usage.cost).toBe(0.1);
    expect(state.mode).toBe('plan');
    expect(state.model).toBe('gpt');
    expect(state.commands[0].name).toBe('init');
  });

  it('handles reasoning, errors and notices', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'agent_thought_chunk',
      messageId: 'r1',
      content: { type: 'text', text: 'thinking' },
    });
    state = applyUpdate(state, { sessionUpdate: 'notice', severity: 'error', title: 'boom' });
    state = addNotice(state, 'careful', 'warn');
    expect(state.items.map((item) => item.kind)).toEqual(['reasoning', 'notice', 'notice']);
  });

  it('coalesces warning notices in the transcript and keeps the transient copy', () => {
    let state = initialState();
    state = applyUpdate(state, {
      sessionUpdate: 'notice',
      severity: 'warning',
      title: 'Agent warning',
      description: 'Request failed (attempt 1): retrying in 1s',
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: 'notice',
      level: 'warn',
      key: 'agent-retry',
      text: 'Agent warning: Request failed (attempt 1): retrying in 1s',
    });

    state = applyUpdate(state, {
      sessionUpdate: 'notice',
      severity: 'warning',
      title: 'Agent warning',
      description: 'Request failed (attempt 2): retrying in 3s',
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: 'notice',
      text: 'Agent warning: Request failed (attempt 2): retrying in 3s',
    });

    state = applyUpdate(state, { sessionUpdate: 'agent_warning_clear' });
    expect(state.items).toHaveLength(1);
    expect(state.items).toMatchObject([
      { kind: 'notice', text: 'Agent warning: Request failed (attempt 2): retrying in 3s' },
    ]);
  });

  it('attaches files to user messages and history chunks', () => {
    let state = appendUser(initialState(), 'look', undefined, [
      { name: 'shot.png', mediaType: 'image/png', type: 'image', path: '/tmp/pegg/shot.png' },
    ]);
    expect(state.items[0]).toMatchObject({
      kind: 'user',
      text: 'look',
      attachments: [{ name: 'shot.png', type: 'image' }],
    });

    state = applyUpdate(initialState(), {
      sessionUpdate: 'user_message_chunk',
      messageId: 'm1',
      content: { type: 'text', text: '' },
      _meta: { 'com.pegg/attachments': [{ name: 'report.pdf', mediaType: 'application/pdf', type: 'file' }] },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: 'user',
      text: '',
      attachments: [{ name: 'report.pdf', type: 'file' }],
    });

    state = applyUpdate(state, {
      sessionUpdate: 'user_message_chunk',
      messageId: 'm1',
      content: { type: 'text', text: 'see?' },
    });
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: 'user',
      text: 'see?',
      attachments: [{ name: 'report.pdf', type: 'file' }],
    });
  });

  it('manages user messages, attachments and clearing', () => {
    let state = appendUser(initialState(), 'hi');
    state = addAttachment(state, { id: 'a1', name: 'a.txt', mediaType: 'text/plain', text: 'x' });
    expect(state.composerAttachments).toHaveLength(1);
    state = removeAttachment(state, 'a1');
    expect(state.composerAttachments).toHaveLength(0);
    state = applyUpdate(state, { sessionUpdate: 'usage_update', used: 1, size: 2 });
    state = clearConversation(state);
    expect(state.items).toHaveLength(0);
    expect(state.usage.used).toBe(0);
  });

  it('preserves slash command metadata from available_commands_update', () => {
    const meta = {
      'com.pegg/command': true,
      'com.pegg/source': 'builtin',
      'com.pegg/requiresSession': true,
      'com.pegg/allowIdle': true,
      'com.pegg/allowRunning': true,
    };
    const state = applyUpdate(initialState(), {
      sessionUpdate: 'available_commands_update',
      availableCommands: [{ name: 'rename', description: 'Rename session', _meta: meta }],
    });
    expect(state.commands).toHaveLength(1);
    expect(state.commands[0]._meta).toEqual(meta);
  });

  it('applies a replayed btw history sequence as a card and agent-scoped transcript', () => {
    const replayMeta = {
      'com.pegg/agentId': 'btw-1',
      'com.pegg/agentName': 'btw',
      'com.pegg/taskName': 'btw',
      'com.pegg/historyReplay': true,
    };
    let state = applyUpdate(initialState(), {
      sessionUpdate: 'subagent',
      status: 'running',
      title: 'Why is the sky blue?',
      _meta: replayMeta,
    });
    state = applyUpdate(state, {
      sessionUpdate: 'agent_message_chunk',
      messageId: 'btw-message-1',
      content: { type: 'text', text: 'Rayleigh scattering.' },
      _meta: replayMeta,
    });
    state = applyUpdate(state, {
      sessionUpdate: 'subagent',
      status: 'finished',
      title: 'Why is the sky blue?',
      rawOutput: 'Rayleigh scattering.',
      _meta: replayMeta,
    });

    const cards = state.items.filter((item) => item.kind === 'subagent');
    expect(cards).toHaveLength(1);
    expect(cards[0]).toMatchObject({
      agentId: 'btw-1',
      agentName: 'btw',
      status: 'finished',
      task: 'Why is the sky blue?',
      output: 'Rayleigh scattering.',
      historyReplay: true,
    });
    const answer = state.items.find(
      (item) => item.kind === 'assistant' && item.agentId === 'btw-1',
    );
    expect(answer).toMatchObject({ kind: 'assistant', text: 'Rayleigh scattering.' });
  });
});
