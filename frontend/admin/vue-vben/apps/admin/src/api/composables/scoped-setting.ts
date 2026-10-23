import type {
  cdnservicev1_GetScopedSettingRequest,
  cdnservicev1_ScopedSetting,
  cdnservicev1_UpdateScopedSettingRequest,
} from '@cdn/api/cdn/admin';

import type { Ref } from 'vue';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask } from '#/transport/rest';

export type ScopedSetting = cdnservicev1_ScopedSetting;
export type SettingTarget = cdnservicev1_GetScopedSettingRequest;
export interface SettingField {
  path: string;
  kind: string;
  default: unknown;
  min?: number;
  max?: number;
  step?: number;
  choices?: string[];
}
export function useScopedSetting(target: Ref<SettingTarget>) {
  return useQuery({
    queryKey: ['scoped-setting', target],
    queryFn: () => cdnApiClient.scopedSettingService.Get(target.value),
    retry: false,
  });
}
export function useUpdateScopedSetting() {
  return useMutation({
    mutationFn: (
      req: Omit<cdnservicev1_UpdateScopedSettingRequest, 'updateMask'>,
    ) =>
      cdnApiClient.scopedSettingService.Update({
        ...req,
        updateMask: makeUpdateMask(['valuesJson'], false),
      }),
  });
}
export function settingValue(
  values: Record<string, unknown>,
  path: string,
): unknown {
  let current: unknown = values;
  for (const key of path.split('.')) {
    current =
      current && typeof current === 'object'
        ? (current as Record<string, unknown>)[key]
        : undefined;
  }
  return current;
}
export function settingPatch(
  path: string,
  value: unknown,
): Record<string, unknown> {
  const parts = path.split('.');
  const root: Record<string, unknown> = {};
  let obj = root;
  for (const key of parts.slice(0, -1)) {
    const next: Record<string, unknown> = {};
    obj[key] = next;
    obj = next;
  }
  const last = parts.at(-1);
  if (!last) throw new Error('INVALID_PATH');
  obj[last] = value;
  return root;
}
export function parseSettingInput(
  field: SettingField,
  value: unknown,
): unknown {
  if (field.kind === 'worker') {
    if (value === 'auto') return value;
    if (!/^[1-9]\d*$/.test(String(value))) throw new Error('INVALID_WORKER');
    return Number(value);
  }
  if (field.kind === 'ports' || field.kind === 'ranges') {
    if (String(value).trim() === '') return [];
    return String(value)
      .split(',')
      .map((v) => {
        const item = v.trim();
        if (/^\d+$/.test(item)) return Number(item);
        if (field.kind === 'ranges' && /^\d+-\d+$/.test(item)) return item;
        throw new Error('INVALID_PORT');
      });
  }
  return value;
}
export function settingPreview(html: string): string {
  return `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">${html}`;
}
