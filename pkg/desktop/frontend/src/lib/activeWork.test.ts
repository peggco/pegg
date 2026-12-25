import { describe, expect, it } from 'vitest';
import { collectDesktopActiveWork, findDesktopShellTool, shellCommand, shellOutput } from './activeWork';
import { applyUpdate, emptyChat, type ChatItem, type ChatState } from '../state/chat';

function shell(id: string, title: string, command: string, status: 'in_progress' | 'completed' = 'in_progress'): Extract<ChatItem, { kind: 'tool' }> {
  return {
    kind: 'tool',
    id,
    createdAt: 1,
    tool: {
      id,
      name: 'bash',
      title,
      kind: 'execute',
      status,
      input: { command },
      output: 'out',
      agentName: 'explorer',
    },
  };
}

describe('collectDesktopActiveWork', () => {
  it('merges main and subagent shells/tasks and hides completed work', () => {
    const task: Extract<ChatItem, { kind: 'tool' }> = {
      kind: 'tool',
      id: 't1',
      createdAt: 2,
      tool: {
        id: 't1',
        name: 'task',
        title: 'task: explorer',
        kind: 'think',
        status: 'in_progress',
        task: {
          name: 'explorer',
          type: 'explorer',
          prompt: 'find',
          background: false,
          status: 'running',
          agentId: 'sub-1',
          activity: 'Reading auth.go',
        },
      },
    };
    const state: ChatState = {
      ...emptyChat(),
      running: true,
      items: [shell('s1', 'bash: echo main', 'echo main'), shell('s2', 'bash: done', 'done', 'completed'), task],
      subagents: {
        'sub-1': {
          agentId: 'sub-1',
          agentName: 'explorer',
          status: 'running' as const,
          items: [shell('s3', 'bash: echo sub', 'echo sub')],
          counter: 0,
        },
      },
    };
    const work = collectDesktopActiveWork(state);
    expect(work.shells.map((entry) => entry.id)).toEqual(['s1', 's3']);
    expect(work.shells[1].source).toBe('explorer');
    expect(work.subagents).toHaveLength(1);
    expect(work.subagents[0]).toMatchObject({ name: 'explorer', activity: 'bash: echo sub', agentId: 'sub-1' });
    expect(findDesktopShellTool(state, 's3')?.id).toBe('s3');
    expect(shellCommand(work.shells[0].tool)).toBe('echo main');
    expect(shellOutput(work.shells[0].tool)).toBe('out');
  });

  it('tracks a live main bash tool from ACP updates', () => {
    let state: ChatState = { ...emptyChat(), running: true };
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call',
      toolCallId: 'c1',
      title: 'bash: sleep 5',
      name: 'bash',
      kind: 'execute',
      status: 'pending',
      rawInput: { command: 'sleep 5' },
      _meta: { 'com.pegg/agentId': 'main-1', 'com.pegg/agentName': 'orchestrator' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call_update',
      toolCallId: 'c1',
      name: 'bash',
      status: 'in_progress',
      rawOutput: 'starting\n',
      _meta: { 'com.pegg/agentId': 'main-1', 'com.pegg/agentName': 'orchestrator' },
    });
    const work = collectDesktopActiveWork(state);
    expect(work.shells).toHaveLength(1);
    expect(work.shells[0]).toMatchObject({ id: 'c1', command: 'sleep 5', output: 'starting\n' });
  });

  it('ignores restored/finished subagents and shells from inactive runs', () => {
    const state: ChatState = {
      ...emptyChat(),
      running: false,
      items: [
        { kind: 'subagent', id: 'subagent-old', agentId: 'old-1', agentName: 'explorer', status: 'running', createdAt: 1 },
        { ...shell('stale', 'bash: old', 'old'), tool: { ...shell('stale', 'bash: old', 'old').tool, status: 'completed' } },
      ],
      subagents: {
        'old-1': {
          agentId: 'old-1',
          agentName: 'explorer',
          status: 'finished',
          items: [shell('run-shell', 'bash: old task', 'old task')],
          counter: 0,
        },
      },
    };
    const work = collectDesktopActiveWork(state);
    expect(work.shells).toHaveLength(0);
    expect(work.subagents).toHaveLength(0);
  });

  it('updates the linked task activity from subagent tool calls', () => {
    let state: ChatState = { ...emptyChat(), running: true };
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call',
      toolCallId: 't1',
      title: 'task: explorer',
      name: 'task',
      kind: 'think',
      status: 'pending',
      rawInput: { name: 'explorer', subagent_type: 'explorer', prompt: 'find it', background: true },
      _meta: { 'com.pegg/agentId': 'main-1', 'com.pegg/agentName': 'orchestrator' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'subagent',
      status: 'running',
      title: 'find it',
      _meta: { 'com.pegg/agentId': 'sub-1', 'com.pegg/agentName': 'explorer', 'com.pegg/taskName': 'explorer' },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call',
      toolCallId: 'c1',
      title: 'read: auth.go',
      name: 'read',
      kind: 'read',
      status: 'pending',
      rawInput: { filePath: 'auth.go' },
      _meta: { 'com.pegg/agentId': 'sub-1', 'com.pegg/agentName': 'explorer' },
    });
    const taskItem = state.items.find((item) => item.kind === 'tool' && item.id === 't1');
    expect(taskItem?.kind === 'tool' ? taskItem.tool.task?.activity : undefined).toBe('read: auth.go');
    const work = collectDesktopActiveWork(state);
    expect(work.subagents[0].activity).toBe('read: auth.go');
  });

  it('does not count restored background task rows as active', () => {
    let state: ChatState = { ...emptyChat() };
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call',
      toolCallId: 'old',
      title: 'task: old',
      name: 'task',
      kind: 'think',
      status: 'pending',
      rawInput: { name: 'old', subagent_type: 'explorer', prompt: 'old', background: true },
      _meta: { 'com.pegg/agentId': 'main-1', 'com.pegg/seq': 10 },
    });
    state = applyUpdate(state, {
      sessionUpdate: 'tool_call_update',
      toolCallId: 'old',
      name: 'task',
      status: 'completed',
      rawOutput: 'Started subagent in background: old\n',
      _meta: { 'com.pegg/agentId': 'main-1', 'com.pegg/seq': 40 },
    });
    const item = state.items.find((entry) => entry.kind === 'tool' && entry.id === 'old');
    expect(item?.kind === 'tool' ? item.tool.task?.status : undefined).toBe('background');
    expect(collectDesktopActiveWork({ ...state, running: true }).subagents).toHaveLength(0);
  });

  it('ignores restored background task rows that are still marked running internally', () => {
    const staleTasks: ChatItem[] = Array.from({ length: 6 }, (_, index) => ({
      kind: 'tool',
      id: `old-task-${index}`,
      createdAt: index,
      tool: {
        id: `old-task-${index}`,
        name: 'task',
        title: `task: old-${index}`,
        kind: 'think',
        status: 'completed',
        input: { name: `old-${index}`, subagent_type: 'explorer', prompt: 'old' },
        output: `Started subagent in background: old-${index}\n`,
        task: {
          name: `old-${index}`,
          type: 'explorer',
          prompt: 'old',
          background: true,
          status: 'running',
        },
      },
    }));
    const state: ChatState = {
      ...emptyChat(),
      running: true,
      items: [...staleTasks, shell('live-bash', 'bash: sleep 5', 'sleep 5')],
    };
    const work = collectDesktopActiveWork(state);
    expect(work.subagents).toHaveLength(0);
    expect(work.shells).toHaveLength(1);
    expect(work.shells[0].id).toBe('live-bash');
  });
});
