import { describe, expect, it } from 'vitest';

import { filter2ToApi, groupOf, listOf, matcherOf, paramsOf } from './cc-map';

describe('m7-01 CC response mapping', () => {
  it('fills defaults for fields the server leaves out', () => {
    const m = matcherOf({ id: '3', name: 'm' });
    expect(m).toMatchObject({
      conditions: [],
      enabled: false,
      id: '3',
      system: false,
      usedByRules: '0',
    });
    expect(paramsOf(undefined).windowSeconds).toBe(0);
  });

  it('r-CC-01 turns "no second filter" (0) into an empty form value and back', () => {
    const g = groupOf({
      builtinCode: 'LOOSE',
      rules: [
        { filter1Id: '1', filter2Id: '0', matcherId: '2' },
        { filter1Id: '1', filter2Id: '5', matcherId: '2' },
      ],
    });
    expect(g.rules.map((r) => r.filter2Id)).toEqual(['', '5']);
    expect(g.builtinCode).toBe('LOOSE');
    expect(filter2ToApi('')).toBe('0');
    expect(filter2ToApi('5')).toBe('5');
  });

  it('keeps the caps next to the items', () => {
    const out = listOf(
      { items: [{ id: '1' }], limit: '10', ruleLimit: '100' },
      matcherOf,
    );
    expect(out.items).toHaveLength(1);
    expect(out.limit).toBe('10');
    expect(out.ruleLimit).toBe('100');
    expect(listOf({}, matcherOf)).toEqual({
      items: [],
      limit: '0',
      ruleLimit: undefined,
    });
  });
});
