// M7-09 WAF 规则库: converts generated API messages to form rows and back. Keep
// this file the same in apps/admin and apps/user. Types are structural so both
// portals' generated clients fit.
import type { WafCondition, WafList, WafRow, WafRuleRow } from './waf-form';

interface ApiCondition {
  field?: string;
  key?: string;
  op?: string;
  transform?: string[];
  value?: string[];
}
interface ApiRule {
  action?: string;
  actionConfig?: { location?: string; status?: number };
  enable?: boolean;
  id?: string;
  matcherGroups?: { matcher?: ApiCondition[] }[];
  name?: string;
  source?: string;
}
interface ApiWaf {
  builtinCode?: string;
  id?: string;
  lastSyncedAt?: string;
  lastSyncError?: string;
  name?: string;
  remark?: string;
  revision?: string;
  ruleCount?: number;
  rules?: ApiRule[];
  subscriptionIntervalMinutes?: number;
  subscriptionUrl?: string;
  system?: boolean;
  usedBySites?: string;
}

const conditionOf = (c: ApiCondition): WafCondition => ({
  field: c.field ?? '',
  key: c.key ?? '',
  op: c.op ?? '',
  transform: c.transform ?? [],
  values: c.value ?? [],
});

const ruleOf = (r: ApiRule): WafRuleRow => ({
  action: r.action ?? 'protect',
  enable: r.enable ?? false,
  groups: (r.matcherGroups ?? []).map((g) =>
    (g.matcher ?? []).map((c) => conditionOf(c)),
  ),
  id: r.id ?? '',
  location: r.actionConfig?.location ?? '',
  name: r.name ?? '',
  source: r.source ?? 'MANUAL',
  status: r.actionConfig?.status || 403,
});

export const wafOf = (w: ApiWaf): WafRow => ({
  builtin: !!w.builtinCode,
  id: w.id ?? '',
  intervalMinutes: w.subscriptionIntervalMinutes || 360,
  lastSyncedAt: w.lastSyncedAt ?? '',
  lastSyncError: w.lastSyncError ?? '',
  name: w.name ?? '',
  remark: w.remark ?? '',
  revision: w.revision ?? '0',
  ruleCount: w.ruleCount ?? 0,
  rules: (w.rules ?? []).map((r) => ruleOf(r)),
  subscriptionUrl: w.subscriptionUrl ?? '',
  system: w.system ?? false,
  usedBySites: w.usedBySites ?? '0',
});

export const wafListOf = (response: {
  items?: ApiWaf[];
  limit?: string;
  manualRuleLimit?: string;
  subscriptionRuleLimit?: string;
}): WafList => ({
  items: (response.items ?? []).map((w) => wafOf(w)),
  limit: response.limit ?? '0',
  manualRuleLimit: response.manualRuleLimit ?? '0',
  subscriptionRuleLimit: response.subscriptionRuleLimit ?? '0',
});

/** The generated request type carries every field; server-owned ones stay unset. */
export const wafRulesData = (rules: WafRuleRow[]) =>
  rules.map((r) => ({
    action: r.action,
    actionConfig: {
      location: r.action === 'protect' ? r.location.trim() : '',
      status: r.action === 'protect' ? r.status : 0,
    },
    enable: r.enable,
    id: r.id,
    matcherGroups: r.groups.map((g) => ({
      matcher: g.map((c) => ({
        field: c.field,
        key: c.key,
        op: c.op,
        transform: c.transform,
        value: c.values,
      })),
    })),
    name: r.name,
    source: undefined,
  }));
