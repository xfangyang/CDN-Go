import { describe, expect, it, vi } from 'vitest';

import { reasonMessage } from './reason-message';

vi.mock('#/locales', () => ({
  $t: (key: string) => `translated:${key}`,
  $te: (key: string) => key === 'ui.request.reason.NODE_LINE_MEMBER',
}));

describe('请求失败原因（R-L2-04）', () => {
  it('请求层抛出后端返回体时按 reason 翻译', () => {
    // RequestClient.request copies the response body onto the error it throws.
    const thrown = { code: 409, reason: 'NODE_LINE_MEMBER', message: 'x' };
    expect(reasonMessage(thrown, 'fallback')).toBe(
      'translated:ui.request.reason.NODE_LINE_MEMBER',
    );
  });
  it('原始请求错误同样可读', () => {
    const raw = { response: { data: { reason: 'NODE_LINE_MEMBER' } } };
    expect(reasonMessage(raw, 'fallback')).toBe(
      'translated:ui.request.reason.NODE_LINE_MEMBER',
    );
  });
  it('没有翻译或没有原因时用页面兜底文字', () => {
    expect(reasonMessage({ reason: 'SOMETHING_NEW' }, 'fallback')).toBe(
      'fallback',
    );
    expect(reasonMessage(new Error('boom'), 'fallback')).toBe('fallback');
    expect(reasonMessage(undefined, 'fallback')).toBe('fallback');
  });
});
