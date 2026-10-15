import type {
  licenseservicev1_CreateOrderRequest,
  licenseservicev1_Order,
  licenseservicev1_StoreAccount,
  licenseservicev1_StorePackage,
} from '@cdn/api/license/store';

import { useQuery } from '@tanstack/vue-query';

import { PaginationQuery } from '#/transport/rest/pagination';

import { storeClient, storeWriteClient } from '../store-client';

export { useStoreAuth } from '#/stores/store-auth';
export { storeClient as storeApi } from '../store-client';
export type StoreProfile = licenseservicev1_StoreAccount;
export type StoreOrder = licenseservicev1_Order;
export type StorePackage = licenseservicev1_StorePackage;
export function useStoreCatalog() {
  return useQuery({
    queryKey: ['store', 'catalog'],
    queryFn: async () => {
      try {
        return await storeClient.storeCatalogService.Packages({});
      } catch (error) {
        console.error('[StoreCatalog]', error);
        throw error;
      }
    },
    retry: false,
  });
}
export function fetchStoreResource(
  resource: 'licenses' | 'orders',
  query: PaginationQuery,
) {
  return resource === 'orders'
    ? storeClient.storeOrderService.List(query.toRawParams())
    : storeClient.storeLicenseService.List(query.toRawParams());
}
export function createStoreOrder(
  request: licenseservicev1_CreateOrderRequest,
  key: string,
) {
  return storeWriteClient(key).storeOrderService.Create(request);
}
export function proofStoreOrder(
  id: string,
  transactionHash: string,
  key: string,
) {
  return storeWriteClient(key).storeOrderService.SubmitProof({
    id,
    transactionHash,
  });
}
export function cancelStoreOrder(id: string, key: string) {
  return storeWriteClient(key).storeOrderService.Cancel({ id });
}
export function claimStoreCode(id: string, reclaim: boolean) {
  return storeClient.storeOrderService.Claim({ id, reclaim });
}
export function formatStoreAmount(raw?: string) {
  const [integer = '0', fraction = ''] = (raw || '0').split('.');
  let cents =
    BigInt(integer) * 100n + BigInt(fraction.padEnd(2, '0').slice(0, 2));
  if ((fraction[2] || '0') >= '5') cents += 1n;
  return `${cents / 100n}.${(cents % 100n).toString().padStart(2, '0')}`;
}
