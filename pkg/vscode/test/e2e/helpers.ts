import { existsSync } from 'node:fs';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { BinaryManager } from '../../src/binary/manager';
import { ChatController } from '../../src/chat/controller';
import { ChatState } from '../../src/chat/state';
import { Logger } from '../../src/logger';
import { __setConfig, Uri } from '../fixtures/vscode';

const ENV_KEYS = ['HOME', 'USERPROFILE', 'PEGG_SCHEDULER', 'PEGG_TEST_WORKSPACE'] as const;

export const E2E_MODELS = [
  'e2e-echo',
  'e2e-tools',
  'e2e-edit',
  'e2e-shell',
  'e2e-permission',
  'e2e-ask',
  'e2e-subagent',
  'e2e-full-tools',
  'e2e-mcp',
  'e2e-lsp',
  'e2e-web',
  'e2e-slow',
  'e2e-error',
  'e2e-decision-allow',
  'e2e-decision-deny',
] as const;

export interface PermissionOverrides {
  default: string;
  rules: Record<string, string>;
}

export interface EnvOptions {
  permission?: PermissionOverrides;
  workspaceFiles?: Record<string, string>;
}

export interface IsolatedEnv {
  root: string;
  home: string;
  workspace: string;
  configPath: string;
  llmUrl: string;
  cleanup: () => Promise<void>;
}

export interface ControllerContext {
  env: IsolatedEnv;
  controller: ChatController;
  log: Logger;
  dispose: () => Promise<void>;
}

export function requireE2eEnv(): { binary: string; llmUrl: string } {
  const binary = process.env.PEGG_TEST_BINARY?.trim();
  const llmUrl = process.env.PEGG_E2E_LLM_URL?.trim().replace(/\/+$/, '');
  if (!binary || !llmUrl) {
    throw new Error(
      'VS Code E2E tests require PEGG_TEST_BINARY and PEGG_E2E_LLM_URL. ' +
        'Run scripts/e2e/run.sh, or build bin/pegg + bin/pegg-e2e-fixture and start pegg-e2e-fixture mock-llm.',
    );
  }
  if (!existsSync(binary)) {
    throw new Error(`PEGG_TEST_BINARY does not exist: ${binary}`);
  }
  return { binary, llmUrl };
}

function e2eConfig(llmUrl: string, permission: PermissionOverrides): Record<string, unknown> {
  const models = E2E_MODELS.map((id) => {
    const decision = id.toLowerCase().includes('decision');
    return {
      id,
      name: id,
      object: 'model',
      config: decision
        ? { base_url: `${llmUrl}/decisions` }
        : { base_url: `${llmUrl}/v1`, tool_call: true, supports_reasoning: true },
    };
  });
  return {
    providers: [
      {
        provider: 'e2e',
        driver: 'openai',
        base_url: `${llmUrl}/v1`,
        api_key: 'e2e',
        models,
      },
    ],
    logger: { driver: 'console', level: 'error' },
    cache: { driver: 'sqlite' },
    session: { driver: 'sqlite' },
    notification: { drivers: ['os'], enabled: false },
    plugins: { enabled: false },
    connect: { enabled: false },
    scheduler: { enabled: false },
    memory: { enabled: false },
    smart_router: { enabled: false, agents: {} },
    onboarding: { provider_setup_dismissed: true },
    permission,
  };
}

async function writeWorkspaceFile(workspace: string, rel: string, content: string): Promise<void> {
  const path = join(workspace, rel);
  await mkdir(dirname(path), { recursive: true });
  await writeFile(path, content, 'utf8');
}

export async function setupEnv(options: EnvOptions = {}): Promise<IsolatedEnv> {
  const { binary, llmUrl } = requireE2eEnv();
  const root = await mkdtemp(join(tmpdir(), 'pegg-vscode-e2e-'));
  const home = join(root, 'home');
  const workspace = join(root, 'workspace');
  await mkdir(home, { recursive: true });
  await mkdir(workspace, { recursive: true });

  const previous = new Map<string, string | undefined>();
  for (const key of ENV_KEYS) previous.set(key, process.env[key]);
  process.env.HOME = home;
  process.env.USERPROFILE = home;
  process.env.PEGG_SCHEDULER = '0';
  process.env.PEGG_TEST_WORKSPACE = workspace;
  process.env.PEGG_MODELS_DATA_URL = `${llmUrl}/models-v2.json`;
  __setConfig('pegg.executablePath', binary);

  const files: Record<string, string> = {
    'probe.txt': 'probe content\n',
    'go.mod': 'module e2e-workspace\n\ngo 1.22\n',
    'main.go': 'package main\n\nfunc main() {}\n',
    'AGENTS.md': '# E2E test workspace\n\nE2E agents marker\n',
    '.pegg/rules/e2e-rule.md': 'E2E rule marker\n',
    ...options.workspaceFiles,
  };
  for (const [rel, content] of Object.entries(files)) {
    await writeWorkspaceFile(workspace, rel, content);
  }

  const permission = options.permission ?? { default: 'allow', rules: {} };
  const configPath = join(home, '.pegg', 'pegg.json');
  await mkdir(dirname(configPath), { recursive: true });
  await writeFile(configPath, JSON.stringify(e2eConfig(llmUrl, permission), null, 2), {
    encoding: 'utf8',
    mode: 0o600,
  });

  let cleaned = false;
  return {
    root,
    home,
    workspace,
    configPath,
    llmUrl,
    async cleanup() {
      if (cleaned) return;
      cleaned = true;
      for (const key of ENV_KEYS) {
        const value = previous.get(key);
        if (value === undefined) delete process.env[key];
        else process.env[key] = value;
      }
      await rm(root, { recursive: true, force: true });
    },
  };
}

export function createController(env: IsolatedEnv): {
  controller: ChatController;
  log: Logger;
  context: Record<string, unknown>;
} {
  const log = new Logger();
  const workspaceState = {
    value: undefined as unknown,
    get() {
      return this.value;
    },
    async update(_key: string, value: unknown) {
      this.value = value;
    },
  };
  const context: Record<string, unknown> = {
    subscriptions: [],
    extensionUri: Uri.file(env.workspace),
    extension: { packageJSON: { version: '0.2.5' } },
    globalStorageUri: Uri.file(join(env.home, 'storage')),
    workspaceState,
  };
  const binary = new BinaryManager(context as any, log);
  const controller = new ChatController(context as any, binary, log);
  controller.setUiVisible(() => true);
  return { controller, log, context };
}

export async function launchController(options: EnvOptions = {}): Promise<ControllerContext> {
  const env = await setupEnv(options);
  const { controller, log } = createController(env);
  let disposed = false;
  const dispose = async () => {
    if (disposed) return;
    disposed = true;
    await controller.dispose().catch(() => undefined);
    log.dispose();
    await env.cleanup();
  };
  try {
    await controller.activate();
  } catch (err) {
    await dispose();
    throw err;
  }
  return { env, controller, log, dispose };
}

export async function waitFor<T>(
  label: string,
  check: () => T | Promise<T>,
  options: { timeoutMs?: number; detail?: () => unknown } = {},
): Promise<NonNullable<T>> {
  const timeoutMs = options.timeoutMs ?? 30000;
  const deadline = Date.now() + timeoutMs;
  let lastError: unknown;
  for (;;) {
    try {
      const value = await check();
      if (value) return value as NonNullable<T>;
    } catch (err) {
      lastError = err;
    }
    if (Date.now() >= deadline) {
      let detail = '';
      if (options.detail) {
        try {
          detail = `\nstate: ${JSON.stringify(options.detail())}`;
        } catch {
          detail = '';
        }
      }
      const errText =
        lastError === undefined
          ? ''
          : `\nlast error: ${lastError instanceof Error ? lastError.message : String(lastError)}`;
      throw new Error(`Timed out after ${timeoutMs}ms waiting for ${label}${errText}${detail}`);
    }
    await new Promise((resolve) => setTimeout(resolve, 25));
  }
}

export function assistantText(state: ChatState): string {
  return state.items
    .filter((item): item is Extract<typeof item, { kind: 'assistant' }> => item.kind === 'assistant')
    .map((item) => item.text)
    .join('\n');
}

export async function readWorkspaceFile(env: IsolatedEnv, rel: string): Promise<string> {
  return readFile(join(env.workspace, rel), 'utf8');
}
