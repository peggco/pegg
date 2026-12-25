import { describe, expect, it } from 'vitest';
import { activeWorkLabel, collectActiveWork, shellCommand, shellOutput } from './activeWork';
import { applyUpdate, initialState } from './state';

describe('collectActiveWork', () => {
  it('collects running shells and task subagents and ignores finished work', () => {
    const work = collectActiveWork([
      {
        kind: 'tool',
        id: 's1',
        tool: {
          name: 'bash',
          title: 'bash: go test ./...',
          kind: 'execute',
          status: 'in_progress',
          input: { command: 'go test ./...' },
          output: 'ok so far\n',
          agentId: 'orchestrator',
          agentName: 'orchestrator',
        },
      },
      {
        kind: 'tool',
        id: 's2',
        tool: { name: 'bash', title: 'bash: ls', kind: 'execute', status: 'completed' },
      },
      {
        kind: 'tool',
        id: 't1',
        tool: {
          name: 'task',
          title: 'task: explorer',
          kind: 'think',
          status: 'in_progress',
          agentId: 'orchestrator',
          agentName: 'orchestrator',
          task: {
            name: 'explorer',
            type: 'explorer',
            prompt: 'find auth',
            background: false,
            status: 'running',
            agentId: 'sub-1',
          },
        },
      },
      {
        kind: 'tool',
        id: 's3',
        tool: {
          name: 'bash',
          title: 'bash: echo sub',
          kind: 'execute',
          status: 'in_progress',
          input: { command: 'echo sub' },
          agentId: 'sub-1',
          agentName: 'explorer',
        },
      },
    ]);

    expect(work.subagents).toHaveLength(1);
    expect(work.subagents[0]).toMatchObject({
      name: 'explorer',
      type: 'explorer',
      agentId: 'sub-1',
      activity: 'bash: echo sub',
    });
    expect(work.shells).toHaveLength(2);
    expect(work.shells[0]).toMatchObject({
      id: 's1',
      command: 'go test ./...',
      output: 'ok so far\n',
      source: 'orchestrator',
    });
    expect(work.shells[1]).toMatchObject({ id: 's3', source: 'explorer' });
    expect(activeWorkLabel(2, 1)).toBe('1 subagent · 2 shells');
    expect(activeWorkLabel(0, 0)).toBe('');
  });

  it('does not double count a linked subagent card', () => {
    const work = collectActiveWork([
      {
        kind: 'tool',
        id: 't1',
        tool: {
          name: 'task',
          title: 'task: worker',
          status: 'in_progress',
          task: { name: 'worker', prompt: 'do work', status: 'running', agentId: 'sub-9' },
        },
      },
      {
        kind: 'subagent',
        id: 'subagent-sub-9',
        agentId: 'sub-9',
        agentName: 'developer',
        status: 'running',
        linkedTaskId: 't1',
      },
    ]);
    expect(work.subagents).toHaveLength(1);
    expect(work.subagents[0].name).toBe('worker');
  });

  it('handles shell command and output helpers', () => {
    expect(shellCommand({ title: 'bash: echo hi', input: { command: 'echo hi' } })).toBe('echo hi');
    expect(shellCommand({ title: 'bash: echo hi' })).toBe('echo hi');
    expect(shellOutput({ output: 'raw' })).toBe('raw');
    expect(shellOutput({ output: { text: 'object text' } })).toBe('object text');
    expect(shellOutput({})).toBe('');
  });

  it('restores historical background task outputs as background, not running', () => {
    let state = { ...initialState() };
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call',
      toolCallId: 'old-task',
      title: 'task: old',
      name: 'task',
      kind: 'think',
      status: 'completed',
      rawInput: { name: 'old', subagent_type: 'explorer', prompt: 'old', background: true },
      _meta: { 'com.pegg/seq': 10 },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call_update',
      toolCallId: 'old-task',
      name: 'task',
      status: 'completed',
      rawOutput: 'Started subagent in background: old\n',
      _meta: { 'com.pegg/seq': 40 },
    });
    const item = state.items.find((entry) => entry.kind === 'tool' && entry.id === 'old-task');
    expect(item?.kind === 'tool' ? item.tool.task?.status : undefined).toBe('background');
    expect(collectActiveWork(state.items).subagents).toHaveLength(0);
  });
});
