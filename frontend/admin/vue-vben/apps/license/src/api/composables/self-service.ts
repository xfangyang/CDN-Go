import type { licenseservicev1_SelfServiceBinding } from '@cdn/api/license/store';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { storeClient, storeWriteClient } from '../store-client';

export type StoreBinding = licenseservicev1_SelfServiceBinding;
export function useStoreBinding(id: Ref<string>) {
  return useQuery({
    queryKey: ['store', 'binding', id],
    enabled: computed(() => !!id.value),
    queryFn: async () => {
      try {
        return await storeClient.selfService.GetBinding({ id: id.value });
      } catch (error) {
        console.error('[StoreBinding]', error);
        throw error;
      }
    },
    retry: false,
    gcTime: 0,
    staleTime: 0,
  });
}
export function changeStoreBindingIP(
  id: string,
  targetIp: string,
  key: string,
) {
  return storeWriteClient(key).selfService.ChangeIP({ id, targetIp });
}
export function clearStoreBindingMachine(id: string, key: string) {
  return storeWriteClient(key).selfService.ClearMachine({ id });
}
