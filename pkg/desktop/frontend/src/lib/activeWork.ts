import type { ChatState, ChatItem, ToolState } from '../state/chat';
import {
  collectActiveWork,
  isActiveShellTool,
  type ActiveShellWork as SharedShellWork,
  type ActiveSubagentWork as SharedSubagentWork,
  type ActiveWork as SharedActiveWork,
  type ActiveWorkChatItem,
} from '../../../../chat-ui/src/activeWork';

export { activeWorkLabel, shellCommand, shellOutput } from '../../../../chat-ui/src/activeWork';
export type ActiveShellWork = SharedShellWork;
export type ActiveSubagentWork = SharedSubagentWork;
export type ActiveWork = SharedActiveWork;

function asActiveItems(items: ChatItem[]): ActiveWorkChatItem[] {
  return items as unknown as ActiveWorkChatItem[];
}

function latestRunTool(items: ChatItem[]): string {
  let active = '';
  let latest = '';
  for (const item of items) {
    if (item.kind !== 'tool' || item.tool.task) continue;
    const label = (item.tool.title || item.tool.name || '').trim();
    if (!label) continue;
    latest = label;
    if (item.tool.status === 'pending' || item.tool.status === 'in_progress') {
      active = label;
    }
  }
  return active || latest;
}

function liveSubagentIds(state: ChatState): Set<string> {
  const live = new Set<string>();
  for (const [agentId, run] of Object.entries(state.subagents)) {
    if (run.status === 'running') live.add(agentId);
  }
  return live;
}

export function collectDesktopActiveWork(state: ChatState): ActiveWork {
  const live = liveSubagentIds(state);
  const main = collectActiveWork(asActiveItems(state.items));
  const shells: ActiveShellWork[] = [...main.shells];
  const subagents: ActiveSubagentWork[] = main.subagents.filter((entry) => {
    if (entry.agentId) return live.has(entry.agentId);
    return state.running;
  });

  for (const [agentId, run] of Object.entries(state.subagents)) {
    if (run.status !== 'running') continue;
    const work = collectActiveWork(asActiveItems(run.items), run.agentName || agentId);
    for (const shell of work.shells) {
      shells.push({
        ...shell,
        key: `shell:${agentId}:${shell.id}`,
        source: shell.source || run.agentName || agentId,
      });
    }
    for (const subagent of work.subagents) {
      if (subagent.agentId && !live.has(subagent.agentId) && subagent.agentId !== agentId) continue;
      subagents.push({ ...subagent, key: `subagent:${agentId}:${subagent.key}` });
    }
  }

  // Main-pane tool rows can be stale after a session reload. Keep only live
  // subagent rows; shells are already filtered by their running tool status.
  const activeShells = shells.filter((shell) => {
    const owner = shell.tool.agentId;
    if (owner && state.subagents[owner]) return live.has(owner);
    return isActiveShellTool(shell.tool);
  });

  for (const subagent of subagents) {
    if (!subagent.agentId) continue;
    const run = state.subagents[subagent.agentId];
    if (!run) continue;
    const active = latestRunTool(run.items);
    if (active) subagent.activity = active;
  }

  return { shells: activeShells, subagents };
}

export function findDesktopShellTool(state: ChatState, toolId: string): ToolState | undefined {
  for (const item of state.items) {
    if (item.kind === 'tool' && item.id === toolId) return item.tool;
  }
  for (const run of Object.values(state.subagents)) {
    for (const item of run.items) {
      if (item.kind === 'tool' && item.id === toolId) return item.tool;
    }
  }
  return undefined;
}
