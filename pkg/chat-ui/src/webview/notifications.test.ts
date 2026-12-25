import { describe, expect, it } from 'vitest';
import { mergeNotice, noticeDuration, type UiNotice } from './notifications';

function notice(id: number, kind: UiNotice['kind'], text: string, key?: string): UiNotice {
  const duration = noticeDuration(kind, text);
  return { id, kind, text, key, duration, expiresAt: Date.now() + duration };
}

describe('noticeDuration', () => {
  it('keeps errors readable much longer than one second', () => {
    const error = noticeDuration('error', 'Request failed');
    const warn = noticeDuration('warn', 'Request failed');
    const info = noticeDuration('info', 'Request failed');
    const success = noticeDuration('success', 'Request failed');
    expect(error).toBeGreaterThanOrEqual(10_000);
    expect(error).toBeGreaterThan(warn);
    expect(warn).toBeGreaterThan(info);
    expect(info).toBeGreaterThan(success);
  });

  it('caps long messages', () => {
    expect(noticeDuration('error', 'x'.repeat(500))).toBeLessThanOrEqual(16_000);
  });
});

describe('mergeNotice', () => {
  it('deduplicates identical notices and keyed updates', () => {
    const first = mergeNotice([], notice(1, 'error', 'boom'));
    const duplicate = mergeNotice(first, notice(2, 'error', 'boom'));
    expect(duplicate).toHaveLength(1);
    expect(duplicate[0].id).toBe(1);

    const keyed = mergeNotice(duplicate, notice(3, 'error', 'retry 1', 'retry'));
    const updated = mergeNotice(keyed, notice(4, 'error', 'retry 2', 'retry'));
    expect(updated.filter((item) => item.key === 'retry')).toHaveLength(1);
    expect(updated.find((item) => item.key === 'retry')?.text).toBe('retry 2');
  });
});
