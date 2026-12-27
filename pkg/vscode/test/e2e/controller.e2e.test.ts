import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { ChatState } from '../../src/chat/state';
import {
  assistantText,
  ControllerContext,
  launchController,
  readWorkspaceFile,
  requireE2eEnv,
  waitFor,
} from './helpers';

describe('ChatController end-to-end against real pegg', () => {
  let ctx: ControllerContext;

  beforeAll(async () => {
    requireE2eEnv();
    ctx = await launchController();
  });

  afterAll(async () => {
    if (ctx) await ctx.dispose();
  });

  async function freshSession(): Promise<void> {
    await ctx.controller.newSession();
    await waitFor(
      'fresh session ready',
      () =>
        ctx.controller.state.connected &&
        Boolean(ctx.controller.state.acpSessionId) &&
        Boolean(ctx.controller.state.peggSessionId) &&
        ctx.controller.state.items.length === 0,
      { detail: () => ctx.controller.state },
    );
  }

  it('activates a session and lists scenario models without decision models', async () => {
    const { controller } = ctx;
    expect(controller.state.connected).toBe(true);
    expect(controller.state.acpSessionId).toBeTruthy();
    expect(controller.state.peggSessionId).toBeTruthy();

    const models = await controller.models();
    const ids = models.map((entry) => entry.model.id);
    for (const id of [
      'e2e-echo',
      'e2e-edit',
      'e2e-permission',
      'e2e-ask',
      'e2e-slow',
      'e2e-shell',
    ]) {
      expect(ids).toContain(id);
    }
    expect(ids).not.toContain('e2e-decision-allow');
    expect(ids).not.toContain('e2e-decision-deny');
  });

  it('streams an edit prompt, applies the file change and persists the session', async () => {
    const { controller, env } = ctx;
    await freshSession();
    await controller.setModel('e2e', 'e2e-edit');
    expect(controller.state.provider).toBe('e2e');
    expect(controller.state.model).toBe('e2e-edit');

    const snapshots: ChatState[] = [];
    const record = (state: ChatState) => snapshots.push(state);
    controller.on('state', record);
    try {
      await controller.sendPrompt('Write the edit probe file');
    } finally {
      controller.off('state', record);
    }

    await waitFor(
      'edit assistant response',
      () => assistantText(controller.state).includes('E2E edit complete'),
      { detail: () => controller.state },
    );
    expect(controller.state.running).toBe(false);
    expect(snapshots.some((state) => state.running)).toBe(true);
    expect(controller.state.items.some((item) => item.kind === 'tool')).toBe(true);
    expect(controller.state.items.some((item) => item.kind === 'user')).toBe(true);
    expect(await readWorkspaceFile(env, 'e2e_edit.txt')).toBe('edited by e2e');

    const sessions = await controller.listSessions(false);
    expect(sessions.some((session) => session.id === controller.state.peggSessionId)).toBe(true);
  });

  it('asks a question, answers it and feeds the answer back to the model', async () => {
    const { controller } = ctx;
    await freshSession();
    await controller.setModel('e2e', 'e2e-ask');
    const prompt = controller.sendPrompt('Ask the e2e question');
    void prompt.catch(() => undefined);

    const pending = await waitFor(
      'pending e2e question',
      () => controller.state.pending.find((item) => item.kind === 'question'),
      { detail: () => controller.state },
    );
    expect(pending.questions.map((question) => question.id)).toContain('e2e-answer');
    controller.respondQuestion(pending.id, { 'e2e-answer': 'forty-two' });

    await prompt;
    await waitFor('ask assistant response', () => assistantText(controller.state).includes('forty-two'), {
      detail: () => controller.state,
    });
    expect(controller.state.running).toBe(false);
    expect(controller.state.pending).toHaveLength(0);
  });

  it('cancels a slow prompt and auto-reverts the partial turn', async () => {
    const { controller } = ctx;
    await freshSession();
    await controller.setModel('e2e', 'e2e-slow');
    const composerTexts: string[] = [];
    const onComposer = (text: string) => composerTexts.push(text);
    controller.on('composerText', onComposer);
    const prompt = controller.sendPrompt('cancel this slow prompt');
    void prompt.catch(() => undefined);

    await waitFor(
      'slow initial streamed content',
      () =>
        controller.state.items.some(
          (item) => item.kind === 'assistant' && item.text.includes('E2E slow start'),
        ),
      { detail: () => controller.state },
    );
    expect(controller.state.running).toBe(true);
    await controller.cancel();
    await prompt;
    controller.off('composerText', onComposer);

    expect(controller.state.running).toBe(false);
    expect(
      controller.state.items.some(
        (item) => item.kind === 'assistant' && item.text.includes('E2E slow start'),
      ),
    ).toBe(false);
    expect(
      controller.state.items.some((item) => item.kind === 'user' && item.text === 'cancel this slow prompt'),
    ).toBe(false);
    expect(composerTexts).toContain('cancel this slow prompt');
  });

  it('queues a follow-up while running and restores it on cancel', async () => {
    const { controller } = ctx;
    await freshSession();
    await controller.setModel('e2e', 'e2e-slow');
    const prompt = controller.sendPrompt('slow queue anchor');
    void prompt.catch(() => undefined);

    await waitFor(
      'queue anchor running with output',
      () =>
        controller.state.running &&
        controller.state.items.some(
          (item) => item.kind === 'assistant' && item.text.includes('E2E slow start'),
        ),
      { detail: () => controller.state },
    );

    await controller.sendPrompt('queued follow-up');
    const queued = await waitFor(
      'queued prompt state',
      () => controller.state.queue.find((item) => item.text === 'queued follow-up'),
      { detail: () => controller.state },
    );

    const composerTexts: string[] = [];
    const onComposer = (text: string) => composerTexts.push(text);
    controller.on('composerText', onComposer);
    await controller.cancelQueued(queued.id);
    controller.off('composerText', onComposer);

    expect(controller.state.queue).toHaveLength(0);
    expect(composerTexts).toContain('queued follow-up');

    await controller.cancel();
    await prompt;
    expect(controller.state.running).toBe(false);
  });

  it('supports session new, mode, model, rename, restart, fork, revert, load and delete', async () => {
    const { controller } = ctx;
    await controller.newSession();
    const peggId = await waitFor(
      'new session ids',
      () => {
        const id = controller.state.peggSessionId;
        return controller.state.connected && controller.state.acpSessionId && id ? id : undefined;
      },
      { detail: () => controller.state },
    );

    await controller.setMode('plan');
    expect(controller.state.mode).toBe('plan');
    await controller.setModel('e2e', 'e2e-shell');
    expect(controller.state.provider).toBe('e2e');
    expect(controller.state.model).toBe('e2e-shell');

    await controller.renameSession(peggId, 'E2E controller session');
    expect(controller.state.title).toBe('E2E controller session');

    await controller.sendPrompt('session ops prompt');
    await waitFor('shell assistant response', () => assistantText(controller.state).includes('e2e-shell-ok'), {
      detail: () => controller.state,
    });
    const sessions = await controller.listSessions(false);
    expect(sessions.find((session) => session.id === peggId)?.title).toBe('E2E controller session');

    await controller.restart();
    await waitFor(
      'restarted session resumed',
      () =>
        controller.state.connected &&
        controller.state.peggSessionId === peggId &&
        controller.state.acpSessionId &&
        assistantText(controller.state).includes('e2e-shell-ok'),
      { detail: () => controller.state },
    );
    expect(controller.state.mode).toBe('plan');
    expect(controller.state.model).toBe('e2e-shell');

    const sourceUser = controller.state.items.find(
      (item) => item.kind === 'user' && item.text.includes('session ops prompt'),
    );
    expect(sourceUser).toBeTruthy();
    const composerTexts: string[] = [];
    const onComposer = (text: string) => composerTexts.push(text);
    controller.on('composerText', onComposer);
    await controller.forkMessage(sourceUser!.id);
    const forkId = controller.state.peggSessionId;
    expect(forkId).toBeTruthy();
    expect(forkId).not.toBe(peggId);
    expect(composerTexts.some((text) => text.includes('session ops prompt'))).toBe(true);

    await controller.setModel('e2e', 'e2e-echo');
    await controller.sendPrompt('revert me');
    await waitFor('echo assistant response', () => assistantText(controller.state).includes('E2E echo: revert me'), {
      detail: () => controller.state,
    });
    const revertUser = controller.state.items.find(
      (item) => item.kind === 'user' && item.text.includes('revert me'),
    );
    expect(revertUser).toBeTruthy();
    await controller.revertMessage(revertUser!.id);
    expect(controller.state.items.some((item) => item.id === revertUser!.id)).toBe(false);
    expect(composerTexts.some((text) => text.includes('revert me'))).toBe(true);
    controller.off('composerText', onComposer);

    await controller.sendPrompt('keep fork session');
    await waitFor(
      'fork session retained history',
      () => assistantText(controller.state).includes('E2E echo: keep fork session'),
      { detail: () => controller.state },
    );
    const forkList = await controller.listSessions(false);
    expect(forkList.some((session) => session.id === forkId)).toBe(true);

    await controller.newSession();
    await waitFor(
      'fresh session after fork',
      () => controller.state.peggSessionId && controller.state.peggSessionId !== forkId,
      { detail: () => controller.state },
    );
    await controller.resumeSession(peggId);
    expect(controller.state.peggSessionId).toBe(peggId);
    await waitFor('resumed original history', () => assistantText(controller.state).includes('e2e-shell-ok'), {
      detail: () => controller.state,
    });

    await controller.deleteSession(forkId!);
    const afterDelete = await controller.listSessions(false);
    expect(afterDelete.some((session) => session.id === forkId)).toBe(false);
    expect(afterDelete.some((session) => session.id === peggId)).toBe(true);
  });
});

describe('ChatController permission flows against real pegg', () => {
  it('approves a gated bash call and executes the tool', async () => {
    const ctx = await launchController({
      permission: { default: 'allow', rules: { bash: 'ask' } },
    });
    try {
      const { controller, env } = ctx;
      await controller.setModel('e2e', 'e2e-permission');
      const prompt = controller.sendPrompt('run the gated permission bash');
      void prompt.catch(() => undefined);

      const pending = await waitFor(
        'pending permission request',
        () => controller.state.pending.find((item) => item.kind === 'permission'),
        { detail: () => controller.state },
      );
      const allowOnce = pending.options.find((option) => option.optionId === 'allow_once');
      expect(allowOnce).toBeTruthy();
      controller.respondPermission(pending.id, allowOnce!.optionId);

      await prompt;
      await waitFor(
        'approved permission assistant response',
        () => assistantText(controller.state).includes('E2E permission output'),
        { detail: () => controller.state },
      );
      expect(controller.state.running).toBe(false);
      expect(controller.state.pending).toHaveLength(0);
      expect(await readWorkspaceFile(env, 'permission_probe.txt')).toBe('permission-ok');
    } finally {
      await ctx.dispose();
    }
  });

  it('rejects a gated bash call without executing it', async () => {
    const ctx = await launchController({
      permission: { default: 'allow', rules: { bash: 'ask' } },
    });
    try {
      const { controller, env } = ctx;
      await controller.setModel('e2e', 'e2e-permission');
      const prompt = controller.sendPrompt('reject the gated permission bash');
      void prompt.catch(() => undefined);

      const pending = await waitFor(
        'pending permission request to reject',
        () => controller.state.pending.find((item) => item.kind === 'permission'),
        { detail: () => controller.state },
      );
      const rejectOnce = pending.options.find((option) => option.optionId === 'reject_once');
      expect(rejectOnce).toBeTruthy();
      controller.respondPermission(pending.id, rejectOnce!.optionId);

      const reason = await waitFor(
        'reason question after permission rejection',
        () => controller.state.pending.find((item) => item.kind === 'question'),
        { detail: () => controller.state },
      );
      expect(reason.questions.some((question) => question.id === 'reason')).toBe(true);
      controller.respondQuestion(reason.id, { reason: 'e2e rejection' });

      await prompt;
      expect(controller.state.running).toBe(false);
      expect(controller.state.pending).toHaveLength(0);
      await expect(readWorkspaceFile(env, 'permission_probe.txt')).rejects.toThrow();
    } finally {
      await ctx.dispose();
    }
  });
});
