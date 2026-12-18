// M7-09 WAF 规则库: shared types and form helpers. Keep this file the same in
// apps/admin and apps/user. The field and operator table mirrors backend
// biz/waf.go and docs/specs/waf-rule-schema.md; the server validates too.
// / R-WAF-01, R-WAF-03
import { toRaw } from 'vue';

export interface WafCondition {
  field: string;
  key: string;
  op: string;
  transform: string[];
  values: string[];
}

export interface WafRuleRow {
  action: string;
  enable: boolean;
  /** "或": the rule matches when any group matches. */
  groups: WafCondition[][];
  /** Empty on a new manual rule; the server numbers it. */
  id: string;
  location: string;
  name: string;
  source: string;
  /** protect only: 403, 404, 444, 301, 302 or 307. */
  status: number;
}

export interface WafRow {
  builtin: boolean;
  id: string;
  /** Admin portal only: the library follows an address when set. */
  intervalMinutes: number;
  lastSyncedAt: string;
  lastSyncError: string;
  name: string;
  remark: string;
  revision: string;
  ruleCount: number;
  rules: WafRuleRow[];
  subscriptionUrl: string;
  system: boolean;
  usedBySites: string;
}

export interface WafList {
  items: WafRow[];
  limit: string;
  manualRuleLimit: string;
  subscriptionRuleLimit: string;
}

/** What a portal offers; `sync` exists on the admin portal only. */
export interface WafApi {
  create: (data: WafRow) => Promise<WafRow>;
  delete: (id: string) => Promise<void>;
  get: (id: string) => Promise<WafRow>;
  list: () => Promise<WafList>;
  sync?: (id: string) => Promise<WafRow>;
  update: (id: string, data: WafRow) => Promise<WafRow>;
}

const TEXT_OPS = [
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
  'gt',
  'lt',
  'in',
];
const NUMBER_OPS = ['eq', 'ne', 'gt', 'lt', 'in', 'exists', 'not_exists'];
const IP_OPS = ['eq', 'ne', 'in', 'in_cidr', 'exists', 'not_exists'];
const TIME_OPS = ['eq', 'ne', 'gt', 'lt', 'in'];

export const WAF_FIELDS: { field: string; kind: 'ip' | 'text' | 'time' }[] = [
  { field: 'host', kind: 'text' },
  { field: 'scheme', kind: 'text' },
  { field: 'method', kind: 'text' },
  { field: 'uri', kind: 'text' },
  { field: 'path', kind: 'text' },
  { field: 'header', kind: 'text' },
  { field: 'arg', kind: 'text' },
  { field: 'cookie', kind: 'text' },
  { field: 'body', kind: 'text' },
  { field: 'ip', kind: 'ip' },
  { field: 'country', kind: 'text' },
  { field: 'province', kind: 'text' },
  { field: 'city', kind: 'text' },
  { field: 'isp', kind: 'text' },
  { field: 'asn', kind: 'text' },
  { field: 'tls_fingerprint', kind: 'text' },
  { field: 'date', kind: 'time' },
  { field: 'time', kind: 'time' },
  { field: 'weekday', kind: 'time' },
];

export const WAF_ACTIONS = ['protect', 'observe', 'pass'];
export const WAF_STATUSES = [403, 404, 444, 301, 302, 307];
export const WAF_TRANSFORMS = ['lower', 'url_decode'];

const kindOf = (field: string) =>
  WAF_FIELDS.find((f) => f.field === field)?.kind ?? 'text';

/** Fields that name a header, parameter or cookie. */
export const needsKey = (field: string) =>
  field === 'header' || field === 'arg' || field === 'cookie';

export const hasLength = (c: WafCondition) => c.transform.includes('length');

export function opsFor(c: Pick<WafCondition, 'field' | 'transform'>): string[] {
  if (c.transform.includes('length')) return NUMBER_OPS;
  switch (kindOf(c.field)) {
    case 'ip': {
      return IP_OPS;
    }
    case 'time': {
      return TIME_OPS;
    }
    default: {
      return TEXT_OPS;
    }
  }
}

export const needsValues = (op: string) =>
  op !== 'exists' && op !== 'not_exists';

/** One line per value; only these operators take a list. */
export const isListOp = (op: string) => op === 'in' || op === 'in_cidr';

export const textToValues = (text: string): string[] =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);

export const valuesToText = (values: string[]): string => values.join('\n');

export function emptyCondition(): WafCondition {
  return { field: 'uri', key: '', op: 'contains', transform: [], values: [] };
}

/** Changing the field keeps the operator when the new field accepts it. */
export function changeField(c: WafCondition, field: string): WafCondition {
  const next: WafCondition = {
    ...c,
    field,
    key: needsKey(field) ? c.key : '',
    // Transforms apply to text fields only.
    transform: kindOf(field) === 'text' ? c.transform : [],
  };
  if (!opsFor(next).includes(next.op)) {
    next.op = kindOf(field) === 'ip' ? 'in_cidr' : 'eq';
    next.values = [];
  }
  return next;
}

export function changeOp(c: WafCondition, op: string): WafCondition {
  const next = { ...c, op };
  if (!needsValues(op)) next.values = [];
  else if (!isListOp(op) && next.values.length > 1) {
    next.values = next.values.slice(0, 1);
  }
  return next;
}

/** `lower` / `url_decode` switches; `length` is always last and turns the value into a number. */
export function setTransforms(
  c: WafCondition,
  names: string[],
  length: boolean,
): WafCondition {
  const transform = WAF_TRANSFORMS.filter((t) => names.includes(t));
  if (length) transform.push('length');
  const next = { ...c, transform };
  if (!opsFor(next).includes(next.op)) {
    next.op = 'eq';
    next.values = [];
  }
  return next;
}

export function emptyRule(): WafRuleRow {
  return {
    action: 'protect',
    enable: true,
    groups: [[emptyCondition()]],
    id: '',
    location: '',
    name: '',
    source: 'MANUAL',
    status: 403,
  };
}

export function emptyWaf(): WafRow {
  return {
    builtin: false,
    id: '',
    intervalMinutes: 360,
    lastSyncedAt: '',
    lastSyncError: '',
    name: '',
    remark: '',
    revision: '0',
    ruleCount: 0,
    rules: [],
    subscriptionUrl: '',
    system: false,
    usedBySites: '0',
  };
}

export const isSubscribed = (row: Pick<WafRow, 'subscriptionUrl'>) =>
  row.subscriptionUrl !== '';

/** The admin portal changes global libraries, a customer their own; the preset is never changed. */
export const editable = (row: WafRow, admin: boolean) =>
  !row.builtin && (admin ? row.system : !row.system);

/** The rules of a subscribed library come from the address, not from the form. */
export const rulesEditable = (row: WafRow) => !isSubscribed(row);

const REDIRECTS = new Set([301, 302, 307]);
export const needsLocation = (rule: WafRuleRow) =>
  rule.action === 'protect' && REDIRECTS.has(rule.status);

/** Client-side checks for what the form can see; the server checks the rest. */
export function wafProblem(
  row: WafRow,
  limits: { manualRules: number },
): string {
  if (!row.name.trim()) return 'name';
  if (isSubscribed(row)) {
    return /^https?:\/\//i.test(row.subscriptionUrl.trim())
      ? ''
      : 'subscriptionUrl';
  }
  if (limits.manualRules > 0 && row.rules.length > limits.manualRules) {
    return 'tooManyRules';
  }
  for (const rule of row.rules) {
    if (!rule.name.trim()) return 'ruleName';
    if (rule.groups.length === 0) return 'noGroups';
    if (needsLocation(rule) && !rule.location.trim()) return 'location';
    for (const group of rule.groups) {
      if (group.length === 0) return 'noConditions';
      for (const c of group) {
        if (needsKey(c.field) && !c.key.trim()) return 'key';
        if (needsValues(c.op) && c.values.length === 0) return 'noValues';
      }
    }
  }
  return '';
}

export function moveItem<T>(items: T[], index: number, delta: -1 | 1): T[] {
  const target = index + delta;
  if (
    index < 0 ||
    index >= items.length ||
    target < 0 ||
    target >= items.length
  ) {
    return [...items];
  }
  const out = [...items];
  const [item] = out.splice(index, 1);
  out.splice(target, 0, item as T);
  return out;
}

/**
 * Copies a row into a form. `structuredClone` throws on the reactive proxies Vue
 * wraps list rows in, so the proxy is unwrapped first (rows hold only plain values).
 */
export function cloneRow<T extends object>(row: T): T {
  return structuredClone(toRaw(row));
}
