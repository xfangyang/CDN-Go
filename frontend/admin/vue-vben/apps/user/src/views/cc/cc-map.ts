// M7-01 CC 规则: converts generated API messages to the form rows. Keep this
// file the same in apps/admin and apps/user. Types are structural so both
// portals' generated clients fit.
import type {
  CcCondition,
  CcFilterParams,
  CcFilterRow,
  CcGroupRow,
  CcList,
  CcMatcherRow,
  CcRuleRow,
} from './cc-form';

interface ApiCondition {
  field?: string;
  key?: string;
  op?: string;
  values?: string[];
}
interface ApiMatcher {
  conditions?: ApiCondition[];
  enabled?: boolean;
  id?: string;
  name?: string;
  remark?: string;
  requiredCapabilities?: string[];
  system?: boolean;
  usedByRules?: string;
}
interface ApiParams {
  allowedFailures?: number;
  ipAuth?: boolean;
  maxSkewSeconds?: number;
  maxUses?: number;
  mode?: string;
  signParam?: string;
  timeParam?: string;
  totalThreshold?: number;
  urlThreshold?: number;
  windowSeconds?: number;
}
interface ApiFilter {
  enabled?: boolean;
  hasSecret?: boolean;
  id?: string;
  name?: string;
  params?: ApiParams;
  remark?: string;
  secret?: string;
  system?: boolean;
  type?: string;
  usedByRules?: string;
}
interface ApiRule {
  action?: string;
  enabled?: boolean;
  filter1Id?: string;
  filter2Id?: string;
  matcherId?: string;
  matchMode?: string;
}
interface ApiGroup {
  builtinCode?: string;
  enabled?: boolean;
  id?: string;
  name?: string;
  remark?: string;
  revision?: string;
  rules?: ApiRule[];
  sort?: number;
  system?: boolean;
  visible?: boolean;
  usedBySites?: string;
}

const conditionOf = (c: ApiCondition): CcCondition => ({
  field: c.field ?? '',
  key: c.key ?? '',
  op: c.op ?? '',
  values: c.values ?? [],
});

export const matcherOf = (m: ApiMatcher): CcMatcherRow => ({
  conditions: (m.conditions ?? []).map((c) => conditionOf(c)),
  enabled: m.enabled ?? false,
  id: m.id ?? '',
  name: m.name ?? '',
  remark: m.remark ?? '',
  requiredCapabilities: m.requiredCapabilities ?? [],
  system: m.system ?? false,
  usedByRules: m.usedByRules ?? '0',
});

export const paramsOf = (p: ApiParams | undefined): CcFilterParams => ({
  allowedFailures: p?.allowedFailures ?? 0,
  ipAuth: p?.ipAuth ?? false,
  maxSkewSeconds: p?.maxSkewSeconds ?? 0,
  maxUses: p?.maxUses ?? 0,
  mode: p?.mode ?? '',
  signParam: p?.signParam ?? '',
  timeParam: p?.timeParam ?? '',
  totalThreshold: p?.totalThreshold ?? 0,
  urlThreshold: p?.urlThreshold ?? 0,
  windowSeconds: p?.windowSeconds ?? 0,
});

export const filterOf = (f: ApiFilter): CcFilterRow => ({
  enabled: f.enabled ?? false,
  hasSecret: f.hasSecret ?? false,
  id: f.id ?? '',
  name: f.name ?? '',
  params: paramsOf(f.params),
  remark: f.remark ?? '',
  // The server never returns a secret.
  secret: '',
  system: f.system ?? false,
  type: f.type ?? '',
  usedByRules: f.usedByRules ?? '0',
});

const ruleOf = (r: ApiRule): CcRuleRow => ({
  action: r.action ?? 'BLOCK',
  enabled: r.enabled ?? false,
  // The API uses "0" for "no second filter"; the form uses an empty string.
  filter1Id: r.filter1Id ?? '',
  filter2Id: r.filter2Id && r.filter2Id !== '0' ? r.filter2Id : '',
  matcherId: r.matcherId ?? '',
  matchMode: r.matchMode ?? 'STOP',
});

export const groupOf = (g: ApiGroup): CcGroupRow => ({
  builtinCode: g.builtinCode,
  enabled: g.enabled ?? false,
  id: g.id ?? '',
  name: g.name ?? '',
  remark: g.remark ?? '',
  revision: g.revision ?? '0',
  rules: (g.rules ?? []).map((r) => ruleOf(r)),
  sort: g.sort ?? 0,
  system: g.system ?? false,
  usedBySites: g.usedBySites ?? '0',
  visible: g.visible ?? true,
});

export function listOf<A, T>(
  response: { items?: A[]; limit?: string; ruleLimit?: string },
  convert: (a: A) => T,
): CcList<T> {
  return {
    items: (response.items ?? []).map((a) => convert(a)),
    limit: response.limit ?? '0',
    ruleLimit: response.ruleLimit,
  };
}

/** A form row's second filter as the API expects it: "0" means none. */
export const filter2ToApi = (id: string) => id || '0';
