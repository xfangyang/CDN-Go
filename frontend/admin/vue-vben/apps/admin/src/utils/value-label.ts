import { $t, $te } from '#/locales';

// 接口返回的内部值（枚举、任务类型）换成文字；不认识的原样显示，不隐藏信息。
// Internal values are shown as words; an unknown one is shown as it came.
export function valueLabel(group: string, value: unknown): string {
  const text = String(value ?? '');
  const key = `values.${group}.${text}`;
  return text && $te(key) ? $t(key) : text;
}

/** vxe column formatter for one group of values. */
export function valueColumn(group: string) {
  return ({ cellValue }: { cellValue: unknown }) =>
    valueLabel(group, cellValue);
}
