export type NoticeKind = 'error' | 'warn' | 'info' | 'success';

export interface UiNotice {
  id: number;
  kind: NoticeKind;
  text: string;
  key?: string;
  duration: number;
  expiresAt: number;
}

const BASE_MS: Record<NoticeKind, number> = {
  error: 10_000,
  warn: 6_500,
  info: 4_500,
  success: 3_500,
};

const MAX_MS: Record<NoticeKind, number> = {
  error: 16_000,
  warn: 11_000,
  info: 8_000,
  success: 6_000,
};

const PER_CHAR_MS: Record<NoticeKind, number> = {
  error: 45,
  warn: 35,
  info: 25,
  success: 20,
};

export const MAX_NOTICES = 4;

export function noticeDuration(kind: NoticeKind, text: string): number {
  const clean = text.trim();
  const base = BASE_MS[kind];
  const max = MAX_MS[kind];
  const extra = Math.min(max - base, clean.length * PER_CHAR_MS[kind]);
  return base + extra;
}

export function mergeNotice(current: UiNotice[], next: UiNotice): UiNotice[] {
  const key = next.key;
  const index = current.findIndex((item) =>
    key ? item.key === key : item.kind === next.kind && item.text === next.text,
  );
  if (index >= 0) {
    const existing = current[index];
    const rest = current.filter((_, itemIndex) => itemIndex !== index);
    return [...rest, { ...next, id: existing.id }].slice(-MAX_NOTICES);
  }
  return [...current, next].slice(-MAX_NOTICES);
}
