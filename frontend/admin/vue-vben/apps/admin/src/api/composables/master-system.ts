import type {
  cdnservicev1_CdnAnnouncement as CdnAnnouncement,
  cdnservicev1_CdnMessage as CdnMessage,
  cdnservicev1_CdnNotificationTask as CdnNotificationTask,
  cdnservicev1_SystemSetting as SystemSetting,
} from '@cdn/api/cdn/admin';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask, PaginationQuery } from '#/transport/rest';

export type { CdnAnnouncement, CdnMessage, CdnNotificationTask, SystemSetting };
export { systemMessageTypes } from '#/utils/notification-types';
export function useSystemSection(section: string) {
  return useQuery({
    queryKey: ['systemSection', section],
    queryFn: () => cdnApiClient.settingService.GetSection({ section }),
    retry: false,
    refetchOnWindowFocus: false,
  });
}
export function useUpdateSystemSection() {
  return useMutation({
    mutationFn: ({
      section,
      revision,
      values,
      secret,
    }: {
      revision: string;
      secret?: string;
      section: string;
      values: Record<string, unknown>;
    }) =>
      cdnApiClient.settingService.UpdateSection({
        section,
        revision,
        data: { values } as SystemSetting,
        secret,
        updateMask: makeUpdateMask(
          [...Object.keys(values), ...(secret === undefined ? [] : ['secret'])],
          false,
        ),
      }),
  });
}
export function fetchCdnAnnouncements(query: PaginationQuery) {
  return cdnApiClient.announcementService.List(query.toRawParams());
}
export function fetchCdnAnnouncement(id: string) {
  return cdnApiClient.announcementService.Get({ id });
}
export function useCreateCdnAnnouncement() {
  return useMutation({
    mutationFn: (data: Partial<CdnAnnouncement>) =>
      cdnApiClient.announcementService.Create({
        data: data as CdnAnnouncement,
      }),
  });
}
export function useUpdateCdnAnnouncement() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      values,
    }: {
      id: string;
      revision: string;
      values: Partial<CdnAnnouncement>;
    }) =>
      cdnApiClient.announcementService.Update({
        id,
        revision,
        data: values as CdnAnnouncement,
        updateMask: makeUpdateMask(Object.keys(values), false),
      }),
  });
}
export function fetchCdnMessages(query: PaginationQuery) {
  return cdnApiClient.customerMessageService.List(query.toRawParams());
}
export function fetchCdnMessage(id: string) {
  return cdnApiClient.customerMessageService.Get({ id });
}
export function fetchCdnNotificationTasks(query: PaginationQuery) {
  return cdnApiClient.notificationTaskService.List(query.toRawParams());
}
export function fetchCdnNotificationTask(id: string) {
  return cdnApiClient.notificationTaskService.Get({ id });
}
export async function fetchSystemOwners(search: string) {
  const base = new PaginationQuery({
    paging: { page: 1, pageSize: 20 },
  }).toRawParams();
  const conditions = ['username', 'nickname', 'email', 'mobile'].map(
    (field) => ({ field, op: 'CONTAINS', value: search }),
  );
  if (/^[1-9]\d*$/.test(search))
    conditions.push({ field: 'user_id', op: 'EQ', value: search });
  const request = search
    ? { ...base, filterExpr: { type: 'OR', conditions } }
    : base;
  const result = await cdnApiClient.customerService.List(
    request as Parameters<typeof cdnApiClient.customerService.List>[0],
  );
  return (result.items || []).map((row) => ({
    value: row.userId || '',
    label: `${row.userId} · ${row.username || row.nickname || row.email || ''}`,
  }));
}
