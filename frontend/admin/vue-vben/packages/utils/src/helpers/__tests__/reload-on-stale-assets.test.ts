// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { reloadOnStaleAssets } from '../reload-on-stale-assets';

describe('an open page survives an upgrade', () => {
  beforeEach(() => sessionStorage.clear());

  it('reloads once for a missing chunk and never loops', () => {
    const reload = vi.fn();
    reloadOnStaleAssets(reload);
    const missing = () =>
      window.dispatchEvent(
        new Event('vite:preloadError', { cancelable: true }),
      );

    expect(missing()).toBe(false);
    expect(reload).toHaveBeenCalledTimes(1);

    // 刷新后仍然缺失：让错误照常抛出，不再刷新。
    expect(missing()).toBe(true);
    expect(reload).toHaveBeenCalledTimes(1);
  });
});
