// M4-06 / U-065: the editor owns the exact closed version-1 condition tree.
export type L2ConditionNode =
  | { all: L2ConditionNode[] }
  | { any: L2ConditionNode[] }
  | { area_id: { eq: string } | { in: string[] } }
  | { is_overseas: boolean }
  | { labels: { all: string[] } | { any: string[] } };
export interface L2Expression {
  match: L2ConditionNode;
  version: 1;
}
export type L2ConditionKind =
  | 'all'
  | 'any'
  | 'area_eq'
  | 'area_in'
  | 'labels_all'
  | 'labels_any'
  | 'overseas';

export function validL2Id(value: unknown): value is string {
  return (
    typeof value === 'string' &&
    /^[1-9]\d*$/.test(value) &&
    BigInt(value) <= 9_223_372_036_854_775_807n
  );
}
export function normalizeNodeLabels(values: string[]): string[] {
  const labels = values.map((value) => value.trim());
  if (
    labels.some(
      (value) =>
        !value ||
        [...value].some((character) => {
          const code = character.codePointAt(0) ?? 0;
          return code < 32 || code === 127;
        }),
    )
  )
    throw new Error('L2_LABEL_INVALID');
  return [...new Set(labels)].sort();
}
// Ant Select tags otherwise suggests Case when entering case and loses the
// distinct administrator value on Enter. / U-065.
export function filterL2LabelOption(
  input: string,
  option: { value?: unknown },
) {
  return String(option.value ?? '').includes(input);
}
export function l2ConditionKind(node: L2ConditionNode): L2ConditionKind {
  if ('all' in node) return 'all';
  if ('any' in node) return 'any';
  if ('area_id' in node) return 'eq' in node.area_id ? 'area_eq' : 'area_in';
  if ('labels' in node)
    return 'all' in node.labels ? 'labels_all' : 'labels_any';
  return 'overseas';
}
export function newL2Condition(kind: L2ConditionKind): L2ConditionNode {
  switch (kind) {
    case 'all': {
      return { all: [{ is_overseas: true }] };
    }
    case 'any': {
      return { any: [{ is_overseas: true }] };
    }
    case 'area_eq': {
      return { area_id: { eq: '' } };
    }
    case 'area_in': {
      return { area_id: { in: [] } };
    }
    case 'labels_all': {
      return { labels: { all: [] } };
    }
    case 'labels_any': {
      return { labels: { any: [] } };
    }
    default: {
      return { is_overseas: true };
    }
  }
}
export function validateL2Expression(value: unknown): value is L2Expression {
  const object = (v: unknown): v is Record<string, unknown> =>
    !!v && typeof v === 'object' && !Array.isArray(v);
  const list = (v: unknown, ids: boolean) => {
    if (!Array.isArray(v) || v.length === 0) return false;
    if (ids)
      return (
        v.every((entry) => validL2Id(entry)) && new Set(v).size === v.length
      );
    if (!v.every((entry) => typeof entry === 'string')) return false;
    try {
      return (
        normalizeNodeLabels(v).length === v.length &&
        v.every((entry) => entry.trim() === entry)
      );
    } catch {
      // Pure local validation: malformed labels are an invalid editor value.
      return false;
    }
  };
  let count = 0;
  const visit = (v: unknown, depth: number): boolean => {
    count++;
    if (depth > 16 || count > 256 || !object(v) || Object.keys(v).length !== 1)
      return false;
    if ('all' in v || 'any' in v) {
      const children = v.all ?? v.any;
      return (
        Array.isArray(children) &&
        children.length > 0 &&
        children.every((child) => visit(child, depth + 1))
      );
    }
    if ('is_overseas' in v) return typeof v.is_overseas === 'boolean';
    if ('area_id' in v) {
      const area = v.area_id;
      return (
        object(area) &&
        Object.keys(area).length === 1 &&
        ('eq' in area
          ? validL2Id(area.eq)
          : 'in' in area && list(area.in, true))
      );
    }
    if ('labels' in v) {
      const labels = v.labels;
      return (
        object(labels) &&
        Object.keys(labels).length === 1 &&
        ('all' in labels
          ? list(labels.all, false)
          : 'any' in labels && list(labels.any, false))
      );
    }
    return false;
  };
  return (
    object(value) &&
    Object.keys(value).length === 2 &&
    value.version === 1 &&
    visit(value.match, 0)
  );
}
export function parseL2Expression(raw: string): L2Expression {
  const value: unknown = JSON.parse(raw);
  if (!validateL2Expression(value)) throw new Error('L2_EXPRESSION_INVALID');
  return value;
}
export function serializeL2Expression(match: L2ConditionNode): string {
  const expression: L2Expression = { version: 1, match };
  if (!validateL2Expression(expression))
    throw new Error('L2_EXPRESSION_INVALID');
  return JSON.stringify(expression);
}
// Compare only editable fields; values remain strings, including uint64 IDs.
export function changedCdnFields(
  original: Record<string, unknown>,
  values: Record<string, unknown>,
): Record<string, unknown> {
  return Object.fromEntries(
    Object.entries(values).filter(
      ([key, value]) => JSON.stringify(value) !== JSON.stringify(original[key]),
    ),
  );
}
