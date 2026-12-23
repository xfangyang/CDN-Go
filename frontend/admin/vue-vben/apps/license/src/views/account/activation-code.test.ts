import { describe, expect, it } from 'vitest';

import { groupActivationCode } from './activation-code';

describe('activation code display (§14.4, U-008)', () => {
  // 复制页面上的码必须能直接激活：normalizeCode 只认 29 位的 4×6 或 24 位连写。
  it('shows a copy of the code the license center accepts', () => {
    const shown = groupActivationCode('ABCDEFGHJKLMNPQRSTUVWXYZ');
    expect(shown).toBe('ABCD-EFGH-JKLM-NPQR-STUV-WXYZ');
    expect(shown).toHaveLength(29);
    expect(groupActivationCode('')).toBe('');
  });
});
