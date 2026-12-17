// M7-01 CC 规则: shared types and form helpers for the matcher, filter and
// rule-group tabs. Keep this file the same in apps/admin and apps/user. The
// field and operator table mirrors backend biz/cc.go; the server validates too.

import { toRaw } from 'vue';

export interface CcCondition {
  field: string;
  key: string;
  op: string;
  values: string[];
}

export interface CcMatcherRow {
  conditions: CcCondition[];
  enabled: boolean;
  id: string;
  name: string;
  remark: string;
  requiredCapabilities: string[];
  system: boolean;
  usedByRules: string;
}

export interface CcFilterParams {
  allowedFailures: number;
  ipAuth: boolean;
  maxSkewSeconds: number;
  maxUses: number;
  mode: string;
  signParam: string;
  timeParam: string;
  totalThreshold: number;
  urlThreshold: number;
  windowSeconds: number;
}

export interface CcFilterRow {
  enabled: boolean;
  /** URL_AUTH: a signing secret is stored. The secret itself is never returned. */
  hasSecret: boolean;
  id: string;
  name: string;
  params: CcFilterParams;
  remark: string;
  /** URL_AUTH: write only; empty on edit keeps the stored secret. */
  secret: string;
  system: boolean;
  type: string;
  usedByRules: string;
}

export interface CcRuleRow {
  action: string;
  enabled: boolean;
  filter1Id: string;
  filter2Id: string;
  matcherId: string;
  matchMode: string;
}

export interface CcGroupRow {
  builtinCode?: string;
  enabled: boolean;
  id: string;
  name: string;
  remark: string;
  revision: string;
  rules: CcRuleRow[];
  sort: number;
  system: boolean;
  /** Sites that run the group; a used group cannot be deleted. */
  usedBySites: string;
  visible: boolean;
}

export interface CcList<T> {
  items: T[];
  limit: string;
  ruleLimit?: string;
}

/** What a portal offers; the admin portal changes system objects only. */
export interface CcApi {
  createFilter: (data: CcFilterRow) => Promise<CcFilterRow>;
  createGroup: (data: CcGroupRow) => Promise<CcGroupRow>;
  createMatcher: (data: CcMatcherRow) => Promise<CcMatcherRow>;
  deleteFilter: (id: string) => Promise<void>;
  deleteGroup: (id: string) => Promise<void>;
  deleteMatcher: (id: string) => Promise<void>;
  listFilters: () => Promise<CcList<CcFilterRow>>;
  listGroups: () => Promise<CcList<CcGroupRow>>;
  listMatchers: () => Promise<CcList<CcMatcherRow>>;
  updateFilter: (id: string, data: CcFilterRow) => Promise<CcFilterRow>;
  updateGroup: (id: string, data: CcGroupRow) => Promise<CcGroupRow>;
  updateMatcher: (id: string, data: CcMatcherRow) => Promise<CcMatcherRow>;
}

const STRING_OPS = [
  'eq',
  'ne',
  'contains',
  'not_contains',
  'prefix',
  'suffix',
  'regex',
  'not_regex',
  'exists',
  'not_exists',
];
const TEXT_OPS = STRING_OPS.slice(0, 8);
const EXACT_OPS = ['eq', 'ne'];
const COUNT_OPS = ['gt', 'eq', 'ne'];

export const CC_FIELDS: { field: string; ops: string[] }[] = [
  { field: 'ip', ops: ['eq', 'ne', 'in_cidr', 'not_in_cidr'] },
  { field: 'host', ops: TEXT_OPS },
  { field: 'uri', ops: TEXT_OPS },
  { field: 'uri_path', ops: TEXT_OPS },
  { field: 'header', ops: STRING_OPS },
  { field: 'unique_ua_count', ops: COUNT_OPS },
  { field: 'status_404_count', ops: COUNT_OPS },
  { field: 'method', ops: EXACT_OPS },
  { field: 'ua', ops: STRING_OPS },
  { field: 'referer', ops: STRING_OPS },
  { field: 'country', ops: EXACT_OPS },
  { field: 'asn', ops: EXACT_OPS },
  { field: 'province', ops: EXACT_OPS },
  { field: 'city', ops: EXACT_OPS },
  { field: 'isp', ops: EXACT_OPS },
  { field: 'http_version', ops: EXACT_OPS },
  { field: 'accept_language', ops: STRING_OPS },
  { field: 'tls_fingerprint', ops: STRING_OPS },
  { field: 'unique_tls_fingerprint_count', ops: COUNT_OPS },
];

export const CC_FILTER_TYPES = [
  'RATE',
  'JS',
  'SHIELD5',
  'CLICK',
  'CLICK_SIMPLE',
  'SLIDE',
  'SLIDE_SIMPLE',
  'CAPTCHA',
  'ROTATE',
  'REDIRECT302',
  'URL_AUTH',
];

export const opsFor = (field: string): string[] =>
  CC_FIELDS.find((f) => f.field === field)?.ops ?? [];

export const needsValues = (op: string) =>
  op !== 'exists' && op !== 'not_exists';

/** One value per line; blank lines are dropped. */
export const textToValues = (text: string): string[] =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

export const valuesToText = (values: string[]): string => values.join('\n');

export function emptyCondition(): CcCondition {
  return { field: 'uri_path', key: '', op: 'prefix', values: [] };
}

/** Changing the field keeps the operator when the new field accepts it. */
export function changeField(c: CcCondition, field: string): CcCondition {
  const ops = opsFor(field);
  return {
    field,
    key: field === 'header' ? c.key : '',
    op: ops.includes(c.op) ? c.op : (ops[0] ?? ''),
    values: needsValues(ops.includes(c.op) ? c.op : (ops[0] ?? ''))
      ? c.values
      : [],
  };
}

export function changeOp(c: CcCondition, op: string): CcCondition {
  return { ...c, op, values: needsValues(op) ? c.values : [] };
}

export function emptyParams(): CcFilterParams {
  return {
    allowedFailures: 0,
    ipAuth: false,
    maxSkewSeconds: 0,
    maxUses: 0,
    mode: '',
    signParam: '',
    timeParam: '',
    totalThreshold: 0,
    urlThreshold: 0,
    windowSeconds: 0,
  };
}

/** Sensible starting values when a type is picked. */
export function defaultParams(type: string): CcFilterParams {
  const p = emptyParams();
  if (type === 'RATE') {
    return { ...p, totalThreshold: 200, urlThreshold: 60, windowSeconds: 10 };
  }
  if (type === 'URL_AUTH') {
    return {
      ...p,
      allowedFailures: 3,
      maxSkewSeconds: 300,
      mode: 'A',
      signParam: 'sign',
      timeParam: 't',
      windowSeconds: 60,
    };
  }
  return { ...p, allowedFailures: 3, windowSeconds: 60 };
}

/** Which parameter inputs a filter type shows. */
export function paramInputs(type: string): string[] {
  if (type === 'RATE')
    return ['windowSeconds', 'totalThreshold', 'urlThreshold'];
  if (type === 'URL_AUTH') {
    return [
      'mode',
      'signParam',
      'timeParam',
      'maxSkewSeconds',
      'maxUses',
      'ipAuth',
      'windowSeconds',
      'allowedFailures',
    ];
  }
  return ['windowSeconds', 'allowedFailures'];
}

/** Hides parameters a type does not use, so they are sent as zero. */
export function paramsForType(type: string, p: CcFilterParams): CcFilterParams {
  const shown = new Set(paramInputs(type));
  const out = emptyParams();
  for (const key of Object.keys(out) as (keyof CcFilterParams)[]) {
    if (!shown.has(key)) continue;
    (out as unknown as Record<string, unknown>)[key] = p[key];
  }
  if (type === 'URL_AUTH' && out.mode === 'B') out.timeParam = '';
  return out;
}

export function emptyRule(): CcRuleRow {
  return {
    action: 'BLOCK',
    enabled: true,
    filter1Id: '',
    filter2Id: '',
    matcherId: '',
    matchMode: 'STOP',
  };
}

/** Moves a rule one place; out-of-range moves leave the order unchanged. */
export function moveRule<T>(rules: T[], index: number, delta: -1 | 1): T[] {
  const target = index + delta;
  if (
    index < 0 ||
    index >= rules.length ||
    target < 0 ||
    target >= rules.length
  ) {
    return [...rules];
  }
  const out = [...rules];
  const [item] = out.splice(index, 1);
  out.splice(target, 0, item as T);
  return out;
}

/** Client-side checks for what the form can see; the server checks the rest. */
export function groupProblem(group: CcGroupRow, ruleLimit: number): string {
  if (!group.name.trim()) return 'name';
  if (group.rules.length === 0) return 'noRules';
  if (ruleLimit > 0 && group.rules.length > ruleLimit) return 'tooManyRules';
  for (const rule of group.rules) {
    if (!rule.matcherId || !rule.filter1Id) return 'incompleteRule';
    if (rule.filter2Id && rule.filter2Id === rule.filter1Id)
      return 'sameFilter';
  }
  return '';
}

/** URL authentication secret: 8–128 visible ASCII characters, no spaces. */
export const SECRET_PATTERN = /^[\u0021-\u007E]{8,128}$/;

/** Client-side check of a filter form; the server checks the rest. */
export function filterProblem(f: CcFilterRow): string {
  if (!f.name.trim()) return 'name';
  if (f.type !== 'URL_AUTH') return '';
  if (!f.secret) return f.hasSecret ? '' : 'secretRequired';
  return SECRET_PATTERN.test(f.secret) ? '' : 'secretInvalid';
}

export function matcherProblem(m: CcMatcherRow): string {
  if (!m.name.trim()) return 'name';
  if (m.conditions.length === 0) return 'noConditions';
  for (const c of m.conditions) {
    if (c.field === 'header' && !c.key.trim()) return 'headerName';
    if (needsValues(c.op) && c.values.length === 0) return 'noValues';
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
