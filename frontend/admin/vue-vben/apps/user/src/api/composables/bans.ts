// M7-07: the customer's block log: current and past blocks, unblocking and statistics.
import type {
  cdnservicev1_Ban as MyBan,
  cdnservicev1_BanStats as MyBanStats,
  cdnservicev1_BanView as MyBanView,
} from '@cdn/api/user';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';
import { toPaginationTotal } from '#/transport/rest/pagination';

export type { MyBan, MyBanStats, MyBanView };

export interface MyBanFilter {
  ip: string;
  siteId: string;
}

/** The largest page the server returns; the export asks for it. */
export const BAN_EXPORT_PAGE_SIZE = 1000;

export function banListRequest(
  view: MyBanView,
  filter: MyBanFilter,
  page: number,
  pageSize: number,
) {
  return {
    ip: filter.ip.trim() || undefined,
    page,
    pageSize,
    siteId: filter.siteId || undefined,
    userId: undefined,
    view,
  };
}

export function useMyBans(
  view: Ref<MyBanView>,
  filter: Ref<MyBanFilter>,
  page: Ref<number>,
  pageSize: number,
) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const result = await userApi.myBanService.List(
        banListRequest(view.value, filter.value, page.value, pageSize),
      );
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'myBans',
      auth.sessionVersion,
      view.value,
      filter.value.ip,
      filter.value.siteId,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useMyBanStats(days: Ref<number>, siteId: Ref<string>) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: () =>
      userApi.myBanService.Stats({
        days: days.value,
        siteId: siteId.value || undefined,
        userId: undefined,
      }),
    queryKey: computed(() => [
      'myBanStats',
      auth.sessionVersion,
      days.value,
      siteId.value,
    ]),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export const myBanApi = {
  /** Every current block of the filter, up to one page, for the export. */
  exportCurrent: async (filter: MyBanFilter) => {
    const result = await userApi.myBanService.List(
      banListRequest('BAN_VIEW_CURRENT', filter, 1, BAN_EXPORT_PAGE_SIZE),
    );
    return result.items ?? [];
  },
  unblockIp: (siteId: string, ip: string) =>
    userApi.myBanService.Unblock({ ip, kind: 'UNBLOCK_KIND_IP', siteId }),
  unblockSite: (siteId: string) =>
    userApi.myBanService.Unblock({
      ip: undefined,
      kind: 'UNBLOCK_KIND_SITE',
      siteId,
    }),
};
