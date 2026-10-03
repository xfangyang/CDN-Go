import { describe, expect, it } from 'vitest';

import { resolveFileUrl } from './file-url';

describe('local storage URLs (M0-02)', () => {
  it('resolves signed file paths against the separately running API', () => {
    expect(
      resolveFileUrl(
        '/api/admin/v1/file/image?sig=fake-signature',
        'http://127.0.0.1:7788',
      ),
    ).toBe('http://127.0.0.1:7788/api/admin/v1/file/image?sig=fake-signature');
  });

  it('preserves an absolute file URL', () => {
    expect(
      resolveFileUrl(
        'https://example.test/avatar.png',
        'http://127.0.0.1:7788',
      ),
    ).toBe('https://example.test/avatar.png');
  });
});
