import { describe, expect, it } from 'vitest';

import { ACL_FIELDS, aclProblem, emptyAcl, emptyAclRule } from './acl-form';
import { aclListOf, aclOf } from './acl-map';

describe('m7-06 ACL form', () => {
  it('offers no count-type fields, which need CC sliding windows', () => {
    const fields = ACL_FIELDS.map((f) => f.field);
    expect(fields).toContain('ip');
    expect(fields).not.toContain('status_404_count');
    expect(fields).not.toContain('unique_ua_count');
    expect(fields).not.toContain('unique_tls_fingerprint_count');
  });

  it('r-ACL-02 refuses an ACL with no rules or an incomplete rule', () => {
    const acl = emptyAcl(false);
    acl.name = 'x';
    acl.rules = [];
    expect(aclProblem(acl, 100)).toBe('noRules');
    const rule = emptyAclRule();
    acl.rules = [rule];
    expect(aclProblem(acl, 100)).toBe('noValues');
    rule.conditions = [
      { field: 'ip', key: '', op: 'in_cidr', values: ['203.0.113.0/24'] },
    ];
    expect(aclProblem(acl, 100)).toBe('');
    acl.rules.push(structuredClone(rule));
    expect(aclProblem(acl, 1)).toBe('tooManyRules');
    acl.name = ' ';
    expect(aclProblem(acl, 100)).toBe('name');
  });

  it('maps API messages and fills defaults', () => {
    const row = aclOf({
      id: '3',
      name: 'lab',
      rules: [
        {
          action: 'DENY',
          conditions: [{ field: 'ip', op: 'eq', values: ['1.2.3.4'] }],
        },
      ],
    });
    expect(row.defaultAction).toBe('ALLOW');
    expect(row.rules[0]?.conditions[0]?.key).toBe('');
    expect(aclListOf({}).items).toEqual([]);
    expect(aclListOf({ limit: '5' }).ruleLimit).toBe('0');
  });
});
