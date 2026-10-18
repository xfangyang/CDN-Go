import { describe, expect, it } from 'vitest';

import { safeCdnRequestError } from './request-error';

describe('m2-02 sensitive request error logging', () => {
  it('keeps the error message without copying credentials, request configuration or cause', () => {
    const fake = 'Test-only-request-secret-do-not-log';
    const original = Object.assign(new Error('Network Error'), {
      cause: new Error(fake),
      config: { data: { password: fake }, headers: { Authorization: fake } },
    });
    const safe = safeCdnRequestError(original);
    expect(safe.message).toBe('Network Error');
    expect(safe).not.toHaveProperty('config');
    expect(safe).not.toHaveProperty('cause');
    expect(safe.stack).not.toContain(fake);
    expect(safeCdnRequestError({ config: original.config }).message).toBe(
      'CDN_REQUEST_FAILED',
    );
  });
});
