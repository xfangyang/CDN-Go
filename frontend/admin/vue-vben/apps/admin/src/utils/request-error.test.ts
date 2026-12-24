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

  // R-L2-04：页面要靠原因代码显示具体提示，脱敏时保留它。
  it('keeps the reason code so the page can explain the refusal', () => {
    const body = { code: 409, reason: 'LINE_L2_NODE', message: 'x' };
    expect(safeCdnRequestError(body)).toHaveProperty('reason', 'LINE_L2_NODE');
    const axios = { response: { data: { reason: 'LINE_L2_NODE' } } };
    expect(safeCdnRequestError(axios)).toHaveProperty('reason', 'LINE_L2_NODE');
    const unsafe = { reason: 'Test-only free text' };
    expect(safeCdnRequestError(unsafe)).not.toHaveProperty('reason');
  });
});
