import { describe, expect, it } from 'vitest';
import { applyUpdate, initialState } from './state';

describe('revert changes state', () => {
  it('stores reverted file changes and clears them when the revert is undone', () => {
    let state = { ...initialState() };
    state = applyUpdate(state, {
      sessionUpdate: 'revert_changes',
      revert: {
        action: 'reverted',
        revertId: 'snap-1',
        files: [{ path: 'main.go', op: 'modify', status: 'restored', additions: 3, deletions: 1 }],
      },
    });
    expect(state.revert).toMatchObject({
      action: 'reverted',
      revertId: 'snap-1',
      files: [{ path: 'main.go', additions: 3, deletions: 1 }],
    });

    state = applyUpdate(state, {
      sessionUpdate: 'revert_changes',
      revert: { action: 'restored', revertId: 'snap-1' },
    });
    expect(state.revert).toBeUndefined();
  });
});
