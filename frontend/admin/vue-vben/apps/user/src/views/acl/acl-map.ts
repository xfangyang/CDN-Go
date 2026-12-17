// M7-06 ACL: converts generated API messages to form rows. Keep this file the
// same in apps/admin and apps/user. Types are structural so both portals'
// generated clients fit.
import type { AclList, AclRow, AclRuleRow } from './acl-form';

interface ApiCondition {
  field?: string;
  key?: string;
  op?: string;
  values?: string[];
}
interface ApiRule {
  action?: string;
  conditions?: ApiCondition[];
}
interface ApiAcl {
  defaultAction?: string;
  enabled?: boolean;
  id?: string;
  name?: string;
  remark?: string;
  revision?: string;
  rules?: ApiRule[];
  system?: boolean;
  usedBySites?: string;
}

const ruleOf = (r: ApiRule): AclRuleRow => ({
  action: r.action ?? 'DENY',
  conditions: (r.conditions ?? []).map((c) => ({
    field: c.field ?? '',
    key: c.key ?? '',
    op: c.op ?? '',
    values: c.values ?? [],
  })),
});

export const aclOf = (a: ApiAcl): AclRow => ({
  defaultAction: a.defaultAction ?? 'ALLOW',
  enabled: a.enabled ?? false,
  id: a.id ?? '',
  name: a.name ?? '',
  remark: a.remark ?? '',
  revision: a.revision ?? '0',
  rules: (a.rules ?? []).map((r) => ruleOf(r)),
  system: a.system ?? false,
  usedBySites: a.usedBySites ?? '0',
});

export const aclListOf = (response: {
  items?: ApiAcl[];
  limit?: string;
  ruleLimit?: string;
}): AclList => ({
  items: (response.items ?? []).map((a) => aclOf(a)),
  limit: response.limit ?? '0',
  ruleLimit: response.ruleLimit ?? '0',
});
