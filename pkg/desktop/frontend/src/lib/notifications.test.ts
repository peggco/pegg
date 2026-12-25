import { describe, expect, it } from 'vitest';
import { notificationDuration } from '../state/store';

describe('notificationDuration', () => {
  it('keeps errors readable longer than success toasts', () => {
    const error = notificationDuration('error', 'Request failed');
    const warn = notificationDuration('warn', 'Request failed');
    const info = notificationDuration('info', 'Request failed');
    const success = notificationDuration('success', 'Request failed');
    expect(error).toBeGreaterThanOrEqual(10_000);
    expect(error).toBeGreaterThan(warn);
    expect(warn).toBeGreaterThan(info);
    expect(info).toBeGreaterThan(success);
  });

  it('extends longer messages up to the cap', () => {
    const short = notificationDuration('error', 'boom');
    const long = notificationDuration('error', 'x'.repeat(500));
    expect(long).toBeGreaterThan(short);
    expect(long).toBeLessThanOrEqual(16_000);
  });

  it('ignores surrounding whitespace', () => {
    expect(notificationDuration('warn', '  hello  ')).toBe(notificationDuration('warn', 'hello'));
  });
});
