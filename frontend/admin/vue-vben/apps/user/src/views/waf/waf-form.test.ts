import { describe, expect, it } from 'vitest';

import {
  changeField,
  changeOp,
  editable,
  emptyCondition,
  emptyRule,
  emptyWaf,
  moveItem,
  needsLocation,
  opsFor,
  setTransforms,
  wafProblem,
} from './waf-form';
import { wafListOf, wafOf, wafRulesData } from './waf-map';

const limits = { manualRules: 50 };

describe('m7-09 WAF form', () => {
  it('r-WAF-01 offers the operators the field and the length transform allow', () => {
    const text = { ...emptyCondition(), field: 'uri' };
    expect(opsFor(text)).toContain('regex');
    expect(opsFor({ field: 'uri', transform: ['length'] })).not.toContain(
      'regex',
    );
    expect(opsFor({ field: 'ip', transform: [] })).toContain('in_cidr');
    expect(opsFor({ field: 'ip', transform: [] })).not.toContain('contains');
    expect(opsFor({ field: 'date', transform: [] })).not.toContain('regex');
  });

  it('keeps the operator across a field change only when the new field accepts it', () => {
    const regex = { ...emptyCondition(), op: 'regex', values: ['a'] };
    const toIp = changeField(regex, 'ip');
    expect(toIp.op).toBe('in_cidr');
    expect(toIp.values).toEqual([]);
    expect(changeField(regex, 'path').op).toBe('regex');
    const header = changeField(emptyCondition(), 'header');
    header.key = 'User-Agent';
    expect(changeField(header, 'uri').key).toBe('');
    const lowered = { ...emptyCondition(), transform: ['lower'] };
    expect(changeField(lowered, 'ip').transform).toEqual([]);
  });

  it('puts length last and falls back to a numeric operator', () => {
    const c = { ...emptyCondition(), op: 'regex', values: ['x'] };
    const next = setTransforms(c, ['url_decode', 'lower'], true);
    expect(next.transform).toEqual(['lower', 'url_decode', 'length']);
    expect(next.op).toBe('eq');
    expect(next.values).toEqual([]);
    expect(setTransforms(next, [], false).transform).toEqual([]);
  });

  it('drops values when the operator takes none, and extra values when it takes one', () => {
    const c = { ...emptyCondition(), values: ['a', 'b'] };
    expect(changeOp(c, 'exists').values).toEqual([]);
    expect(changeOp(c, 'eq').values).toEqual(['a']);
    expect(changeOp(c, 'in').values).toEqual(['a', 'b']);
  });

  it('r-WAF-01 refuses what the server would refuse, before asking it', () => {
    const waf = emptyWaf();
    expect(wafProblem(waf, limits)).toBe('name');
    waf.name = 'mine';
    expect(wafProblem(waf, limits)).toBe('');
    const rule = emptyRule();
    waf.rules = [rule];
    expect(wafProblem(waf, limits)).toBe('ruleName');
    rule.name = 'r';
    expect(wafProblem(waf, limits)).toBe('noValues');
    const c = rule.groups[0]?.[0];
    if (c) c.values = ['/admin'];
    expect(wafProblem(waf, limits)).toBe('');
    rule.status = 302;
    expect(needsLocation(rule)).toBe(true);
    expect(wafProblem(waf, limits)).toBe('location');
    rule.action = 'observe';
    expect(needsLocation(rule)).toBe(false);
    expect(wafProblem(waf, limits)).toBe('');
    rule.groups = [[{ ...emptyCondition(), field: 'header' }]];
    expect(wafProblem(waf, limits)).toBe('key');
    rule.groups = [];
    expect(wafProblem(waf, limits)).toBe('noGroups');
    rule.groups = [[]];
    expect(wafProblem(waf, limits)).toBe('noConditions');
    waf.rules = Array.from({ length: 3 }, () => structuredClone(emptyRule()));
    expect(wafProblem(waf, { manualRules: 2 })).toBe('tooManyRules');
  });

  it('r-WAF-03 checks the subscription address and ignores the rules of a subscribed library', () => {
    const waf = { ...emptyWaf(), name: 'feed', subscriptionUrl: 'ftp://x' };
    expect(wafProblem(waf, limits)).toBe('subscriptionUrl');
    waf.subscriptionUrl = 'https://example.com/rules.json';
    waf.rules = [emptyRule()];
    expect(wafProblem(waf, limits)).toBe('');
  });

  it('r-WAF-01 lets each portal change only its own libraries and never the preset', () => {
    const base = emptyWaf();
    const global = { ...base, system: true };
    const preset = { ...global, builtin: true };
    expect(editable(global, true)).toBe(true);
    expect(editable(global, false)).toBe(false);
    expect(editable(base, false)).toBe(true);
    expect(editable(base, true)).toBe(false);
    expect(editable(preset, true)).toBe(false);
  });

  it('moves rules and keeps the list when the move leaves it', () => {
    expect(moveItem([1, 2, 3], 0, 1)).toEqual([2, 1, 3]);
    expect(moveItem([1, 2, 3], 0, -1)).toEqual([1, 2, 3]);
    expect(moveItem([1, 2, 3], 2, 1)).toEqual([1, 2, 3]);
  });

  it('maps API messages both ways', () => {
    const row = wafOf({
      builtinCode: 'KNOWN_VULNS',
      id: '7',
      name: 'x',
      ruleCount: 1,
      rules: [
        {
          action: 'protect',
          actionConfig: { location: '', status: 0 },
          enable: true,
          id: 'r1',
          matcherGroups: [
            {
              matcher: [
                {
                  field: 'header',
                  key: 'User-Agent',
                  op: 'contains',
                  transform: ['lower'],
                  value: ['sqlmap'],
                },
              ],
            },
          ],
          name: 'scanner',
          source: 'SUBSCRIPTION',
        },
      ],
      system: true,
    });
    expect(row.builtin).toBe(true);
    expect(row.intervalMinutes).toBe(360);
    expect(row.rules[0]?.status).toBe(403);
    expect(row.rules[0]?.groups[0]?.[0]?.values).toEqual(['sqlmap']);
    const [data] = wafRulesData(row.rules);
    expect(data?.matcherGroups[0]?.matcher[0]).toEqual({
      field: 'header',
      key: 'User-Agent',
      op: 'contains',
      transform: ['lower'],
      value: ['sqlmap'],
    });
    expect(data?.actionConfig).toEqual({ location: '', status: 403 });
    const observed = {
      ...(row.rules[0] ?? emptyRule()),
      action: 'observe',
      status: 302,
    };
    expect(wafRulesData([observed])[0]?.actionConfig).toEqual({
      location: '',
      status: 0,
    });
    expect(wafListOf({}).items).toEqual([]);
  });
});
