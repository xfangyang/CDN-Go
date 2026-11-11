import type {
  cdnservicev1_TrafficPack as CdnTrafficPack,
  cdnservicev1_UpgradePack as CdnUpgradePack,
  cdnservicev1_UpgradePackType as CdnUpgradePackType,
  cdnservicev1_UserTrafficPack as CdnUserTrafficPack,
  cdnservicev1_UserUpgradePack as CdnUserUpgradePack,
} from '@cdn/api/cdn/admin';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';

export type { CdnUpgradePackType };

export type PackKind = 'trafficPack' | 'upgradePack';
export type EntitlementPack = CdnTrafficPack | CdnUpgradePack;
export type SoldEntitlementPack = CdnUserTrafficPack | CdnUserUpgradePack;

type RevisionKey = { id: string; revision: string };

export type PackFields = Pick<CdnTrafficPack, 'trafficBytes' | 'validDays'> &
  Pick<CdnUpgradePack, 'quantity' | 'type'> &
  Pick<EntitlementPack, 'name' | 'planIds' | 'price'>;

function packService(kind: PackKind) {
  return kind === 'upgradePack'
    ? cdnApiClient.upgradePackService
    : cdnApiClient.trafficPackService;
}

export function fetchEntitlementPacks(kind: PackKind, query: PaginationQuery) {
  return packService(kind).List(query.toRawParams());
}

export function fetchSoldEntitlementPacks(
  kind: PackKind,
  query: PaginationQuery,
) {
  return packService(kind).ListSold(query.toRawParams());
}

export function fetchEntitlementPack(kind: PackKind, id: string) {
  return packService(kind).Get({ id });
}

export function useSaveEntitlementPack(kind: PackKind) {
  return useMutation({
    mutationFn: ({
      key,
      values,
    }: {
      key?: RevisionKey;
      values: Partial<PackFields>;
    }): Promise<EntitlementPack> => {
      const service = packService(kind);
      const data = values as CdnTrafficPack & CdnUpgradePack;
      return key
        ? service.Update({
            ...key,
            data,
            updateMask: makeUpdateMask(Object.keys(values), false),
          })
        : service.Create({ data });
    },
  });
}

export function useEntitlementPackStatus(kind: PackKind) {
  return useMutation({
    mutationFn: ({
      enabled,
      ...key
    }: { enabled: boolean } & RevisionKey): Promise<EntitlementPack> =>
      enabled ? packService(kind).Enable(key) : packService(kind).Disable(key),
  });
}
