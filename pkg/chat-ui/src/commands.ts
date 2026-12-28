export interface CommandLike {
  _meta?: Record<string, unknown>;
  name: string;
}

export interface ParsedSlashCommand<T extends CommandLike = CommandLike> {
  command: T;
  name: string;
  args: string;
}

export interface CommandAvailability {
  running: boolean;
  hasSession: boolean;
}

export function isSlashCommand(command: CommandLike): boolean {
  return command._meta?.['com.pegg/command'] === true;
}

export function parseSlashCommand<T extends CommandLike>(
  text: string,
  commands: readonly T[],
): ParsedSlashCommand<T> | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith('/')) return null;
  const match = /^\/(\S+)(?:\s+([\s\S]*))?$/.exec(trimmed);
  if (!match) return null;
  const name = match[1];
  const args = (match[2] ?? '').trim();
  const command = commands.find((entry) => isSlashCommand(entry) && entry.name === name);
  if (!command) return null;
  return { command, name: command.name, args };
}

export function commandAvailabilityError(
  command: CommandLike,
  availability: CommandAvailability,
): string | null {
  const meta = command._meta ?? {};
  const requiresSession = meta['com.pegg/requiresSession'] === true;
  const allowIdle = meta['com.pegg/allowIdle'] !== false;
  const allowRunning = meta['com.pegg/allowRunning'] !== false;
  if (requiresSession && !availability.hasSession) {
    return `/${command.name} requires an active session.`;
  }
  if (availability.running && !allowRunning) {
    return `/${command.name} cannot run while Pegg is working.`;
  }
  if (!availability.running && !allowIdle) {
    return `/${command.name} can only run while Pegg is working.`;
  }
  return null;
}
