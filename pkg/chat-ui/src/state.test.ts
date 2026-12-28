import { describe, expect, it } from 'vitest';
import { applyUpdate, initialState } from './state';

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
