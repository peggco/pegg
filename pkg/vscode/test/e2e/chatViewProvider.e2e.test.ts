import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import * as vscode from 'vscode';
import { ChatState } from '../../src/chat/state';
import { ChatViewProvider } from '../../src/views/chatViewProvider';
import {
  assistantText,
  ControllerContext,
  launchController,
  readWorkspaceFile,
  requireE2eEnv,
  waitFor,
} from './helpers';

interface PostedMessage {
  type?: string;
  state?: ChatState;
  settings?: Record<string, unknown>;
  text?: string;
  files?: string[];
  [key: string]: unknown;
}

interface StubView {
  view: any;
  webview: { html: string; options: Record<string, unknown> };
  messages: PostedMessage[];
  deliver: (message: unknown) => void;
}

function createStubView(): StubView {
  const messages: PostedMessage[] = [];
  let receive: ((message: any) => void) | undefined;
  const webview = {
    options: {},
    html: '',
    cspSource: 'vscode-webview:',
    asWebviewUri: (uri: any) => uri,
    postMessage: async (message: any) => {
      messages.push(message as PostedMessage);
      return true;
    },
    onDidReceiveMessage: (callback: (message: any) => void) => {
      receive = callback;
      return { dispose() {} };
    },
  };
  const view = {
    visible: true,
    webview,
    onDidChangeVisibility: (_callback: () => void) => ({ dispose() {} }),
  };
  return {
    view,
    webview,
    messages,
    deliver(message: unknown) {
      if (!receive) throw new Error('Webview message handler is not registered');
      receive(message);
    },
  };
}

function patchUriJoinPath(): () => void {
  const uri = vscode.Uri as any;
  const original = uri.joinPath;
  uri.joinPath = (base: any, ...parts: string[]) => {
    const joined = original(base, ...parts);
    joined.with = (change: { query?: string }) => ({
      ...joined,
      query: change.query,
      toString: () => `${joined.toString()}${change.query ? `?${change.query}` : ''}`,
    });
    return joined;
  };
  return () => {
    uri.joinPath = original;
  };
}

describe('ChatViewProvider end-to-end against real pegg', () => {
  let ctx: ControllerContext;
  let provider: ChatViewProvider;
  let stub: StubView;
  let restoreUri: (() => void) | undefined;

  beforeAll(async () => {
    requireE2eEnv();
    restoreUri = patchUriJoinPath();
    ctx = await launchController({
      permission: { default: 'allow', rules: { bash: 'ask' } },
    });
    provider = new ChatViewProvider(vscode.Uri.file(ctx.env.workspace), ctx.controller, ctx.log);
    stub = createStubView();
    provider.resolveWebviewView(stub.view);
    await waitFor(
      'provider controller connected',
      () => ctx.controller.state.connected && Boolean(ctx.controller.state.acpSessionId),
      { detail: () => ctx.controller.state },
    );
  });

  afterAll(async () => {
    if (ctx) await ctx.dispose();
    restoreUri?.();
  });

  function waitForPostedState(
    label: string,
    predicate: (state: ChatState) => boolean,
    fromIndex = 0,
  ): Promise<ChatState> {
    return waitFor(
      label,
      () => {
        for (let i = stub.messages.length - 1; i >= fromIndex; i -= 1) {
          const message = stub.messages[i];
          if (message.type === 'state' && message.state && predicate(message.state)) {
            return message.state;
          }
        }
        return undefined;
      },
      {
        detail: () =>
          stub.messages.slice(-6).map((message) => ({
            type: message.type,
            connected: message.state?.connected,
            running: message.state?.running,
            pending: message.state?.pending?.length,
            items: message.state?.items?.length,
          })),
      },
    );
  }

  async function freshSession(): Promise<void> {
    await ctx.controller.newSession();
    await waitFor(
      'fresh session ready for provider',
      () =>
        ctx.controller.state.connected &&
        Boolean(ctx.controller.state.acpSessionId) &&
        ctx.controller.state.items.length === 0,
      { detail: () => ctx.controller.state },
    );
  }

  it('renders the webview and posts state + files when ready arrives', async () => {
    expect(stub.webview.html).toContain('webview.js');
    stub.deliver({ type: 'ready' });
    const state = await waitForPostedState('initial posted state', (entry) => entry.connected);
    expect(state.acpSessionId).toBeTruthy();
    expect(state.peggSessionId).toBeTruthy();
    const stateMessage = [...stub.messages].reverse().find((message) => message.type === 'state');
    expect(stateMessage?.settings).toMatchObject({
      sendOnEnter: 'enter',
      defaultMode: 'auto',
      historyMode: 'compact',
    });
    const filesMessage = await waitFor(
      'workspace files posted',
      () => stub.messages.find((message) => message.type === 'files'),
    );
    expect(Array.isArray(filesMessage.files)).toBe(true);
  });

  it('routes inbound send messages and streams state back to the webview', async () => {
    await freshSession();
    await ctx.controller.setModel('e2e', 'e2e-echo');
    stub.messages.length = 0;
    stub.deliver({ type: 'send', text: 'hello provider' });
    const state = await waitForPostedState(
      'echo state posted to webview',
      (entry) => assistantText(entry).includes('E2E echo: hello provider') && !entry.running,
    );
    expect(state.running).toBe(false);
    expect(state.items.some((item) => item.kind === 'user' && item.text.includes('hello provider'))).toBe(
      true,
    );
  });

  it('routes questionResponse messages back to the pending question', async () => {
    await freshSession();
    await ctx.controller.setModel('e2e', 'e2e-ask');
    stub.messages.length = 0;
    stub.deliver({ type: 'send', text: 'ask via provider' });
    const pendingState = await waitForPostedState('question pending posted to webview', (entry) =>
      entry.pending.some((item) => item.kind === 'question'),
    );
    const pending = pendingState.pending.find((item) => item.kind === 'question');
    expect(pending?.questions.some((question) => question.id === 'e2e-answer')).toBe(true);
    stub.deliver({
      type: 'questionResponse',
      id: pending!.id,
      answers: { 'e2e-answer': 'webview-42' },
    });
    const done = await waitForPostedState(
      'answered question result posted to webview',
      (entry) => assistantText(entry).includes('webview-42') && !entry.running,
    );
    expect(done.pending).toHaveLength(0);
  });

  it('routes permissionResponse messages and executes the approved tool', async () => {
    await freshSession();
    await ctx.controller.setModel('e2e', 'e2e-permission');
    stub.messages.length = 0;
    stub.deliver({ type: 'send', text: 'permission via provider' });
    const pendingState = await waitForPostedState('permission pending posted to webview', (entry) =>
      entry.pending.some((item) => item.kind === 'permission'),
    );
    const pending = pendingState.pending.find((item) => item.kind === 'permission');
    stub.deliver({
      type: 'permissionResponse',
      id: pending!.id,
      optionId: 'allow_once',
    });
    await waitFor('permission probe written through provider', async () => {
      try {
        return (await readWorkspaceFile(ctx.env, 'permission_probe.txt')) === 'permission-ok';
      } catch {
        return false;
      }
    });
    const done = await waitForPostedState(
      'permission completion posted to webview',
      (entry) => assistantText(entry).includes('E2E permission output') && !entry.running,
    );
    expect(done.pending).toHaveLength(0);
  });

  it('routes inbound stop messages and posts the auto-reverted state', async () => {
    await freshSession();
    await ctx.controller.setModel('e2e', 'e2e-slow');
    stub.messages.length = 0;
    stub.deliver({ type: 'send', text: 'stop via provider' });
    await waitForPostedState('slow initial content posted to webview', (entry) =>
      assistantText(entry).includes('E2E slow start'),
    );
    stub.deliver({ type: 'stop' });
    const composerMessage = await waitFor(
      'composer text restored through webview',
      () => stub.messages.find((message) => message.type === 'composerText' && message.text === 'stop via provider'),
    );
    const composerIndex = stub.messages.indexOf(composerMessage);
    const stopped = await waitForPostedState(
      'slow auto-revert state posted to webview',
      (entry) => !entry.running && !assistantText(entry).includes('E2E slow start'),
      composerIndex + 1,
    );
    expect(
      stopped.items.some((item) => item.kind === 'user' && item.text === 'stop via provider'),
    ).toBe(false);
  });
});
