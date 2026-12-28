import type { SlashCommand } from '../types';

export interface SlashToken {
  start: number;
  query: string;
}

const SLASH_TOKEN = /(^|\s)\/([^\s/]*)$/;

export function slashToken(text: string): SlashToken | null {
  const match = SLASH_TOKEN.exec(text);
  if (!match) return null;
  return { start: match.index + match[1].length, query: match[2] };
}

export function isSlashCommand(command: SlashCommand): boolean {
  return command._meta?.['com.pegg/command'] === true;
}

export interface ParsedSlashCommand {
  name: string;
  args: string;
  command: SlashCommand;
}

export function parseSlashCommand(
  text: string,
  commands: SlashCommand[],
): ParsedSlashCommand | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith('/')) return null;
  const match = /^([^\s]+)(?:\s+([\s\S]*))?$/.exec(trimmed.slice(1));
  if (!match) return null;
  const name = match[1];
  const args = (match[2] ?? '').trim();
  const command = commands.find(
    (item) => item.name === name && isSlashCommand(item),
  );
  if (!command) return null;
  return { name, args, command };
}
