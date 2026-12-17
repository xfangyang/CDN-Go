// M7-06 ACL: shared types and form helpers. Keep this file the same in
// apps/admin and apps/user. ACL conditions use the CC matcher fields and
// operators, without the count-type fields. / R-ACL-01, R-ACL-02
import type { CcCondition } from '../cc/cc-form';

import { toRaw } from 'vue';

import { CC_FIELDS, needsValues } from '../cc/cc-form';

export interface AclRuleRow {
  action: string;
  conditions: CcCondition[];
}

export interface AclRow {
  defaultAction: string;
  enabled: boolean;
  id: string;
  name: string;
  remark: string;
  revision: string;
  rules: AclRuleRow[];
  system: boolean;
  usedBySites: string;
}

export interface AclList {
  items: AclRow[];
  limit: string;
  ruleLimit: string;
}

/** What a portal offers; the admin portal changes system ACLs only. */
export interface AclApi {
  create: (data: AclRow) => Promise<AclRow>;
  delete: (id: string) => Promise<void>;
  list: () => Promise<AclList>;
  update: (id: string, data: AclRow) => Promise<AclRow>;
}

const COUNT_FIELDS = new Set([
  'status_404_count',
  'unique_tls_fingerprint_count',
  'unique_ua_count',
]);

/** Fields an ACL rule can test; counters need CC's sliding windows. */
export const ACL_FIELDS = CC_FIELDS.filter((f) => !COUNT_FIELDS.has(f.field));

export const ACL_ACTIONS = ['ALLOW', 'DENY'];

export function emptyAclRule(): AclRuleRow {
  return {
    action: 'DENY',
    conditions: [{ field: 'ip', key: '', op: 'in_cidr', values: [] }],
  };
}

export function emptyAcl(system: boolean): AclRow {
  return {
    defaultAction: 'ALLOW',
    enabled: true,
    id: '',
    name: '',
    remark: '',
    revision: '0',
    rules: [emptyAclRule()],
    system,
    usedBySites: '0',
  };
}

/** Client-side checks for what the form can see; the server checks the rest. */
export function aclProblem(acl: AclRow, ruleLimit: number): string {
  if (!acl.name.trim()) return 'name';
  if (acl.rules.length === 0) return 'noRules';
  if (ruleLimit > 0 && acl.rules.length > ruleLimit) return 'tooManyRules';
  for (const rule of acl.rules) {
    if (rule.conditions.length === 0) return 'noConditions';
    for (const c of rule.conditions) {
      if (c.field === 'header' && !c.key.trim()) return 'headerName';
      if (needsValues(c.op) && c.values.length === 0) return 'noValues';
    }
  }
  return '';
}

/**
 * Copies a list row into a form. `structuredClone` throws on the reactive proxies Vue
 * wraps list rows in, so the proxy is unwrapped first (rows hold only plain values).
 */
export function cloneRow<T extends object>(row: T): T {
  return structuredClone(toRaw(row));
}
