export interface ActiveWorkTask {
  name: string;
  type?: string;
  prompt?: string;
  background?: boolean;
  agentId?: string;
  status?: string;
  activity?: string;
}

export interface ActiveWorkTool {
  name?: string;
  title?: string;
  kind?: string;
  status?: string;
  input?: unknown;
  output?: unknown;
  error?: string;
  agentId?: string;
  agentName?: string;
  task?: ActiveWorkTask;
}

export interface ActiveWorkChatItem {
  id: string;
  kind: string;
  agentId?: string;
  agentName?: string;
  status?: string;
  task?: string;
  linkedTaskId?: string;
  tool?: ActiveWorkTool;
}

export interface ActiveShellWork {
  key: string;
  id: string;
  tool: ActiveWorkTool;
  command: string;
  output: string;
  error?: string;
  source?: string;
}

export interface ActiveSubagentWork {
  key: string;
  id: string;
  name: string;
  type?: string;
  activity?: string;
  agentId?: string;
  source?: string;
}

export interface ActiveWork {
  shells: ActiveShellWork[];
  subagents: ActiveSubagentWork[];
}

export function isBashTool(tool: ActiveWorkTool): boolean {
  const name = (tool.name ?? '').toLowerCase();
  return name === 'bash' || tool.kind === 'execute' || /^bash\b/i.test(tool.title ?? '');
}

export function isTaskTool(tool: ActiveWorkTool): boolean {
  const name = (tool.name ?? '').toLowerCase();
  return name === 'task' || (tool.title ?? '').toLowerCase().startsWith('task:');
}

export function isActiveShellTool(tool: ActiveWorkTool): boolean {
  if (!isBashTool(tool)) return false;
  return tool.status === 'pending' || tool.status === 'in_progress' || tool.status === 'running';
}

export function shellCommand(tool: ActiveWorkTool): string {
  const input = tool.input;
  if (input && typeof input === 'object' && 'command' in input) {
    const command = (input as { command?: unknown }).command;
    if (typeof command === 'string' && command.trim()) return command.trim();
  }
  const title = (tool.title ?? '').replace(/^bash\s*:\s*/i, '').trim();
  if (title && title.toLowerCase() !== 'bash') return title;
  return tool.name || 'bash';
}

export function shellOutput(tool: ActiveWorkTool): string {
  const output = tool.output;
  if (output === undefined || output === null) return '';
  if (typeof output === 'string') return output;
  const text = (output as { text?: unknown }).text;
  if (typeof text === 'string') return text;
  try {
    return JSON.stringify(output);
  } catch {
    return String(output);
  }
}

export function collectActiveWork(items: ActiveWorkChatItem[], source?: string): ActiveWork {
  const agentNames = new Map<string, string>();
  const latestTool = new Map<string, string>();
  for (const item of items) {
    if (item.kind === 'subagent' && item.agentId && item.agentName) agentNames.set(item.agentId, item.agentName);
    if (item.kind !== 'tool' || !item.tool) continue;
    const tool = item.tool;
    if (tool.agentId && tool.agentName) agentNames.set(tool.agentId, tool.agentName);
  }
  for (const item of items) {
    if (item.kind !== 'tool' || !item.tool) continue;
    const tool = item.tool;
    if (!tool.agentId || isTaskTool(tool)) continue;
    const label = (tool.title || tool.name || '').trim();
    if (!label) continue;
    latestTool.set(tool.agentId, label);
  }

  const shells: ActiveShellWork[] = [];
  const taskWork: ActiveSubagentWork[] = [];
  const taskAgents = new Set<string>();
  const looseSubagents: ActiveSubagentWork[] = [];

  for (const item of items) {
    if (item.kind === 'subagent') {
      if (item.status !== 'running') continue;
      if (item.linkedTaskId) continue;
      const agentId = item.agentId || item.id;
      const name = item.agentName || agentId;
      const activity = latestTool.get(agentId) || item.task || '';
      looseSubagents.push({
        key: `subagent:${item.id}`,
        id: item.id,
        name,
        activity,
        agentId,
        source,
      });
      continue;
    }
    if (item.kind !== 'tool' || !item.tool) continue;
    const tool = item.tool;
    const owner =
      tool.agentName ||
      (tool.agentId ? agentNames.get(tool.agentId) : undefined) ||
      source ||
      undefined;
    if (isActiveShellTool(tool)) {
      shells.push({
        key: `shell:${item.id}`,
        id: item.id,
        tool,
        command: shellCommand(tool),
        output: shellOutput(tool),
        error: tool.error,
        source: owner,
      });
      continue;
    }
    if (isTaskTool(tool) && tool.task?.status === 'running') {
      const task = tool.task;
      const toolActive = tool.status === 'pending' || tool.status === 'in_progress' || tool.status === 'running';
      // A completed task tool with a background-start output is only live once
      // it is linked to an actual subagent (agentId); otherwise it is restored
      // history and must not show up as active work.
      if (!toolActive && !task.agentId) continue;
      const agentId = task.agentId;
      if (agentId) taskAgents.add(agentId);
      const activity = task.activity || (agentId ? latestTool.get(agentId) : undefined) || task.prompt || '';
      taskWork.push({
        key: `task:${item.id}`,
        id: item.id,
        name: task.name || tool.title || 'subagent',
        type: task.type,
        activity,
        agentId,
        source: owner,
      });
    }
  }

  for (const subagent of looseSubagents) {
    if (subagent.agentId && taskAgents.has(subagent.agentId)) continue;
    taskWork.push(subagent);
  }

  return { shells, subagents: taskWork };
}

export function activeWorkLabel(shells: number, subagents: number): string {
  const parts: string[] = [];
  if (subagents === 1) parts.push('1 subagent');
  else if (subagents > 1) parts.push(`${subagents} subagents`);
  if (shells === 1) parts.push('1 shell');
  else if (shells > 1) parts.push(`${shells} shells`);
  return parts.join(' · ');
}

export function findActiveShellTool(
  items: ActiveWorkChatItem[],
  id: string,
): ActiveWorkTool | undefined {
  for (const item of items) {
    if (item.kind === 'tool' && item.id === id) return item.tool;
    if (item.kind === 'subagent') continue;
  }
  return undefined;
}
