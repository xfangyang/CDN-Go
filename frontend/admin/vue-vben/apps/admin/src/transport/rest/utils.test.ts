import { describe, expect, it } from 'vitest';

import en from '../../locales/langs/en-US/ui.json';
import zh from '../../locales/langs/zh-CN/ui.json';
import { getLocalizedErrorMsg } from './utils';

describe('m0-04 / 6.2(5): stable reason translations', () => {
  it.each([
    'BAD_REQUEST',
    'IDEMPOTENCY_CONFLICT',
    'IDEMPOTENCY_IN_PROGRESS',
    'CONFLICT_REVISION',
  ])('translates %s in both languages and preserves metadata', (reason) => {
    const error = {
      response: {
        data: {
          code: 409,
          reason,
          message: 'server message',
          metadata: { field: 'id' },
        },
      },
    };
    for (const language of [zh, en]) {
      const messages = language.request.reason as Record<string, string>;
      const translate = (key: string) =>
        messages[key.slice('ui.request.reason.'.length)] ?? 'fallback';
      const text = getLocalizedErrorMsg(
        error,
        translate,
        (key) => translate(key) !== 'fallback',
      );
      expect(text).toBe(messages[reason]);
      expect(text).not.toBe('server message');
    }
    expect(error.response.data.metadata).toEqual({ field: 'id' });
    expect(error.response.data.reason).toBe(reason);
  });

  it('uses a safe fallback for unknown reasons', () => {
    expect(
      getLocalizedErrorMsg(
        { response: { data: { reason: 'UNKNOWN_FUTURE_REASON' } } },
        (key) => key,
        () => false,
      ),
    ).toBe('ui.request.error.unknownError');
  });

  it('keeps network and timeout translations', () => {
    expect(
      getLocalizedErrorMsg(
        new Error('Network Error'),
        (key) => key,
        () => false,
      ),
    ).toBe('ui.request.error.networkError');
    expect(
      getLocalizedErrorMsg(
        new Error('timeout'),
        (key) => key,
        () => false,
      ),
    ).toBe('ui.request.error.timeout');
  });
});
