import { describe, expect, it } from 'vitest';

import { createTokenSync } from '../token-sync';

describe('createTokenSync', () => {
  it('hands a renewed token to the other tabs only', async () => {
    const own: string[] = [];
    const other: string[] = [];
    const first = createTokenSync<string>('cdn-token:test', (v) => own.push(v));
    const second = createTokenSync<string>('cdn-token:test', (v) =>
      other.push(v),
    );
    first.publish('test-only-access');
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(other).toEqual(['test-only-access']);
    expect(own).toEqual([]);
    first.close();
    second.close();
  });
});
