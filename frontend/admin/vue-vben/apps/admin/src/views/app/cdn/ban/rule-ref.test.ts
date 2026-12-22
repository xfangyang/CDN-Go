import { describe, expect, it } from 'vitest';

import { formatRuleRef } from './rule-ref';

const t = (key: string, values: Record<string, string>) =>
  [key, ...Object.values(values)].join(' ');

describe('§9.12 block log rule column', () => {
  it('replaces the node ids with readable text', () => {
    expect(formatRuleRef('11', t)).toBe('ban.refRule 11');
    expect(formatRuleRef('waf:auto', t)).toBe('ban.refWafAuto');
    expect(formatRuleRef('waf:r2', t)).toBe('ban.refWaf r2');
    expect(formatRuleRef('x3', t)).toBe('ban.refSite 3');
    // 站点自定义挑战规则的编号超出 Number 精度 / beyond Number precision.
    expect(formatRuleRef('9000000000000000001', t)).toBe('ban.refSite 2');
  });

  it('shows nothing when the node reported no rule', () => {
    expect(formatRuleRef(undefined, t)).toBe('');
    expect(formatRuleRef('-', t)).toBe('');
  });
});
