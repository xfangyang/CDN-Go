import { afterEach, describe, expect, it, vi } from 'vitest';

import { withTabLock } from '../with-tab-lock';

describe('master-auth: pages renew the single-use refresh token one at a time', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('queues tasks that share a lock name', async () => {
    let tail: Promise<unknown> = Promise.resolve();
    vi.stubGlobal('navigator', {
      locks: {
        request: (_: string, task: () => Promise<unknown>) => {
          const next = tail.then(task);
          tail = next.catch(() => {});
          return next;
        },
      },
    });
    const events: string[] = [];
    const renew = (tab: string) =>
      withTabLock('cdn-refresh:test', async () => {
        events.push(`${tab} sends`);
        await new Promise((resolve) => setTimeout(resolve, 5));
        events.push(`${tab} stored`);
        return tab;
      });
    await expect(Promise.all([renew('a'), renew('b')])).resolves.toEqual([
      'a',
      'b',
    ]);
    expect(events).toEqual(['a sends', 'a stored', 'b sends', 'b stored']);
  });

  it('runs directly where the browser has no lock manager', async () => {
    vi.stubGlobal('navigator', {});
    await expect(withTabLock('cdn-refresh:test', async () => 7)).resolves.toBe(
      7,
    );
  });
});
