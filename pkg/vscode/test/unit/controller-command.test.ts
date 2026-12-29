import { afterEach, describe, expect, it, vi } from 'vitest';
import * as vscode from 'vscode';
import { ChatController } from '../../src/chat/controller';
import { Logger } from '../../src/logger';
import { initialState } from '../../src/chat/state';
import type { AvailableCommand } from '../../src/acp/types';

const renameMeta = {
  'com.pegg/command': true,
  'com.pegg/source': 'builtin',
  'com.pegg/requiresSession': true,
  'com.pegg/allowIdle': true,
  'com.pegg/allowRunning': true,
};

function renameCommand(meta: Record<string, unknown> = renameMeta): AvailableCommand {
  return { name: 'rename', description: 'Rename the session', _meta: meta };
}

function setup(requestImpl: (method: string, params: any) => Promise<any>) {
  const log = new Logger();
  const binary = { fingerprint: async () => 'fp' } as any;
  const controller = new ChatController({} as any, binary, log);
  const requests: Array<{ method: string; params: any; timeout?: number }> = [];
  const client = {
    request: vi.fn(async (method: string, params: any, timeout?: number) => {
      requests.push({ method, params, timeout });
      return requestImpl(method, params);
    }),
    cancelPrompt: vi.fn(),
    stop: vi.fn(async () => undefined),
  };
  (controller as any).client = client;
  (controller as any).started = true;
  return { controller, client, requests, log };
}

describe('ChatController slash commands', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('executes _pegg/command and adds an info notice for output', async () => {
    const { controller, requests, log } = setup(async (method) => {
      if (method !== '_pegg/command') throw new Error(`Unexpected method ${method}`);
      return { output: 'Session renamed to New title', title: 'New title' };
    });
    controller.state = {
      ...initialState(),
      connected: true,
      acpSessionId: 'acp-1',
      peggSessionId: 'pegg-1',
      commands: [renameCommand()],
    };
    const sessions = vi.fn();
    controller.on('sessions', sessions);

    const result = await controller.runCommand('rename', 'New title');

    expect(result).toEqual({ output: 'Session renamed to New title', title: 'New title' });
    expect(requests).toHaveLength(1);
    expect(requests[0].method).toBe('_pegg/command');
    expect(requests[0].params).toEqual({ sessionId: 'acp-1', name: 'rename', args: 'New title' });
    expect(controller.state.title).toBe('New title');
    const last = controller.state.items.at(-1);
    expect(last).toMatchObject({
      kind: 'notice',
      level: 'info',
      text: 'Session renamed to New title',
    });
    expect(sessions).toHaveBeenCalledTimes(1);
    log.dispose();
  });

  it('adds a usage card instead of an info notice when _pegg/command returns usage', async () => {
    const usage = {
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
    const { controller, log } = setup(async (method) => {
      if (method !== '_pegg/command') throw new Error(`Unexpected method ${method}`);
      return { output: 'Usage text', agentId: '', title: '', usage };
    });
    controller.state = {
      ...initialState(),
      connected: true,
      acpSessionId: 'acp-1',
      peggSessionId: 'pegg-1',
      commands: [
        {
          name: 'usage',
          description: 'Show token usage',
          _meta: {
            'com.pegg/command': true,
            'com.pegg/source': 'builtin',
            'com.pegg/requiresSession': true,
            'com.pegg/allowIdle': true,
            'com.pegg/allowRunning': true,
          },
        },
      ],
    };

    const result = await controller.runCommand('usage', '');

    expect(result?.usage).toEqual(usage);
    const usageItems = controller.state.items.filter((item) => item.kind === 'usage');
    expect(usageItems).toHaveLength(1);
    expect(usageItems[0]).toMatchObject({ id: 'usage-1', usage });
    expect(controller.state.items.some((item) => item.kind === 'notice')).toBe(false);
    log.dispose();
  });

  it('adds an error notice when _pegg/command fails', async () => {
    const { controller, log } = setup(async () => {
      throw new Error('rename requires a session');
    });
    controller.state = {
      ...initialState(),
      connected: true,
      acpSessionId: 'acp-1',
      commands: [renameCommand()],
    };

    const result = await controller.runCommand('rename', 'New title');

    expect(result).toBeUndefined();
    const last = controller.state.items.at(-1);
    expect(last).toMatchObject({ kind: 'notice', level: 'error', text: 'rename requires a session' });
    expect(controller.state.title).toBe('New session');
    log.dispose();
  });

  it('intercepts commands in sendPrompt without queueing or sending a prompt', async () => {
    const { controller, requests, log } = setup(async (method) => {
      if (method !== '_pegg/command') throw new Error(`Unexpected method ${method}`);
      return { output: 'Session renamed to While running', title: 'While running' };
    });
    controller.state = {
      ...initialState(),
      connected: true,
      acpSessionId: 'acp-1',
      peggSessionId: 'pegg-1',
      running: true,
      commands: [renameCommand()],
    };

    await controller.sendPrompt('/rename While running', { attachments: [] });

    expect(requests.map((entry) => entry.method)).toEqual(['_pegg/command']);
    expect(requests[0].params).toEqual({ sessionId: 'acp-1', name: 'rename', args: 'While running' });
    expect(controller.state.running).toBe(true);
    expect(controller.state.items.some((item) => item.kind === 'user')).toBe(false);
    expect(controller.state.items.at(-1)).toMatchObject({
      kind: 'notice',
      level: 'info',
      text: 'Session renamed to While running',
    });
    log.dispose();
  });

  it('writes copy results to the clipboard and adds the confirmation notice', async () => {
    const writeText = vi.spyOn(vscode.env.clipboard, 'writeText').mockResolvedValue(undefined);
    const { controller, log } = setup(async (method) => {
      if (method !== '_pegg/command') throw new Error(`Unexpected method ${method}`);
      return { output: 'Copied 2 assistant messages', copy: 'first\nsecond' };
    });
    controller.state = {
      ...initialState(),
      connected: true,
      acpSessionId: 'acp-1',
      peggSessionId: 'pegg-1',
      commands: [
        {
          name: 'copy',
          description: 'Copy the last assistant outputs to the clipboard',
          _meta: {
            'com.pegg/command': true,
            'com.pegg/source': 'builtin',
            'com.pegg/requiresSession': true,
            'com.pegg/allowIdle': true,
            'com.pegg/allowRunning': true,
          },
        },
      ],
    };

    const result = await controller.runCommand('copy', '2');

    expect(writeText).toHaveBeenCalledWith('first\nsecond');
    expect(result).toEqual({ output: 'Copied 2 assistant messages', copy: 'first\nsecond' });
    expect(controller.state.items.at(-1)).toMatchObject({
      kind: 'notice',
      level: 'info',
      text: 'Copied 2 assistant messages',
    });
    log.dispose();
  });

  it('adds an error notice when the clipboard write is rejected', async () => {
    vi.spyOn(vscode.env.clipboard, 'writeText').mockRejectedValue(new Error('clipboard unavailable'));
    const { controller, log } = setup(async (method) => {
      if (method !== '_pegg/command') throw new Error(`Unexpected method ${method}`);
      return { output: 'Copied 2 assistant messages', copy: 'first\nsecond' };
    });
    controller.state = {
      ...initialState(),
      connected: true,
      acpSessionId: 'acp-1',
      peggSessionId: 'pegg-1',
      commands: [
        {
          name: 'copy',
          description: 'Copy the last assistant outputs to the clipboard',
          _meta: {
            'com.pegg/command': true,
            'com.pegg/source': 'builtin',
            'com.pegg/requiresSession': true,
            'com.pegg/allowIdle': true,
            'com.pegg/allowRunning': true,
          },
        },
      ],
    };

    const result = await controller.runCommand('copy', '2');

    expect(result).toEqual({ output: 'Copied 2 assistant messages', copy: 'first\nsecond' });
    expect(controller.state.items.at(-1)).toMatchObject({
      kind: 'notice',
      level: 'error',
      text: 'Clipboard is unavailable',
    });
    expect(
      controller.state.items.some(
        (item) => item.kind === 'notice' && item.text === 'Copied 2 assistant messages',
      ),
    ).toBe(false);
    log.dispose();
  });

  it('warns instead of running a command when its availability flags do not match', async () => {
    const { controller, requests, log } = setup(async () => {
      throw new Error('request should not be sent');
    });
    controller.state = {
      ...initialState(),
      connected: true,
      acpSessionId: 'acp-1',
      running: false,
      commands: [
        renameCommand({
          ...renameMeta,
          'com.pegg/allowIdle': false,
          'com.pegg/allowRunning': true,
        }),
      ],
    };

    await controller.sendPrompt('/rename Too early', { attachments: [] });

    expect(requests).toHaveLength(0);
    expect(controller.state.items.some((item) => item.kind === 'user')).toBe(false);
    expect(controller.state.items.at(-1)).toMatchObject({
      kind: 'notice',
      level: 'warn',
      text: '/rename can only run while Pegg is working.',
    });
    log.dispose();
  });
});
