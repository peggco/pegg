import { describe, expect, it, vi } from 'vitest';
import { addUsageCard, applyHistory, applyUpdate, clearConversation, initialState } from './state';

const replayMeta = {
  'com.pegg/agentId': 'btw-1',
  'com.pegg/agentName': 'btw',
  'com.pegg/taskName': 'btw',
  'com.pegg/historyReplay': true,
};

describe('chat state btw history replay', () => {
  it('sets historyReplay on replayed subagent cards and preserves it on later updates', () => {
    let state = applyUpdate(initialState(), {
      sessionUpdate: 'subagent',
      status: 'running',
      title: 'Why is the sky blue?',
      _meta: replayMeta,
    });
    expect(state.items[0]).toMatchObject({
      kind: 'subagent',
      agentId: 'btw-1',
      agentName: 'btw',
      historyReplay: true,
    });

    state = applyUpdate(state, {
      sessionUpdate: 'subagent',
      status: 'finished',
      title: 'Why is the sky blue?',
      rawOutput: 'Rayleigh scattering.',
      _meta: {
        'com.pegg/agentId': 'btw-1',
        'com.pegg/agentName': 'btw',
        'com.pegg/taskName': 'btw',
      },
    });
    expect(state.items[0]).toMatchObject({
      kind: 'subagent',
      status: 'finished',
      output: 'Rayleigh scattering.',
      historyReplay: true,
    });
  });

  it('does not mark live subagent cards unless historyReplay meta is present', () => {
    const state = applyUpdate(initialState(), {
      sessionUpdate: 'subagent',
      status: 'running',
      title: 'Live side question',
      _meta: {
        'com.pegg/agentId': 'btw-live',
        'com.pegg/agentName': 'btw',
      },
    });
    expect(state.items[0]).toMatchObject({ kind: 'subagent', agentId: 'btw-live' });
    expect((state.items[0] as { historyReplay?: boolean }).historyReplay).toBeUndefined();
  });
});

describe('chat state usage card', () => {
  const first = {
    provider: 'anthropic',
    model: 'claude-sonnet',
    inputTokens: 8100,
    outputTokens: 4400,
    totalTokens: 12500,
    cost: 0.0123,
    contextUsed: 12500,
    contextWindow: 200000,
    contextPercent: 6.25,
  };
  const second = {
    ...first,
    inputTokens: 9000,
    totalTokens: 15000,
    contextUsed: 15000,
    contextPercent: 7.5,
  };

  it('appends a usage item and increments the counter', () => {
    const state = addUsageCard(initialState(), first);
    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: 'usage',
      id: 'usage-1',
      usage: first,
    });
    expect(state.counter).toBe(1);
  });

  it('replaces the trailing usage item in place', () => {
    const now = vi.spyOn(Date, 'now').mockReturnValue(100);
    let state = addUsageCard(initialState(), first);
    now.mockReturnValue(200);
    state = addUsageCard(state, second);
    now.mockRestore();

    expect(state.items).toHaveLength(1);
    expect(state.items[0]).toMatchObject({
      kind: 'usage',
      id: 'usage-1',
      usage: second,
      createdAt: 200,
    });
    expect(state.counter).toBe(1);
  });

  it('survives applyHistory', () => {
    let state = addUsageCard(initialState(), first);
    state = applyHistory(state, [
      {
        sessionUpdate: 'user_message_chunk',
        content: { type: 'text', text: 'hello' },
      },
    ]);
    expect(state.items.some((item) => item.kind === 'usage')).toBe(true);
    expect(state.items.find((item) => item.kind === 'usage')).toMatchObject({ usage: first });
  });

  it('is cleared by clearConversation', () => {
    const state = addUsageCard(initialState(), first);
    expect(clearConversation(state).items).toEqual([]);
  });
});
