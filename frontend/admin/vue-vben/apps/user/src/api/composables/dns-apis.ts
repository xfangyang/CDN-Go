// M6-06 / decision 0008: the customer's own DNS APIs for certificate DNS-01.
// Credentials are write-only; responses only carry their last four characters.
import type { cdnservicev1_UserDNSAPI as MyDNSAPI } from '@cdn/api/user';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';
import {
  PaginationQuery,
  toPaginationTotal,
} from '#/transport/rest/pagination';

export type { MyDNSAPI };

export const userDNSProviders = [
  'aliyun',
  'dnspod',
  'dnspod_intl',
  'huaweicloud',
  'cloudflare',
  'dnsla',
  'dns51',
  'dnscom',
  'jdcloud',
] as const;

const optionalKeys = new Set(['security_token', 'session_token']);

/** Credential keys accepted for a provider; dnspod has two login modes. */
export function userDNSCredentialKeys(provider: string, mode = 'api') {
  switch (provider) {
    case 'aliyun': {
      return ['access_key_id', 'access_key_secret', 'security_token'];
    }
    case 'cloudflare': {
      return ['api_token'];
    }
    case 'dns51':
    case 'dnscom': {
      return ['api_key', 'api_secret'];
    }
    case 'dnsla': {
      return ['api_id', 'api_secret'];
    }
    case 'dnspod': {
      return mode === 'token'
        ? ['login_token', 'contact_email']
        : ['secret_id', 'secret_key', 'session_token'];
    }
    case 'dnspod_intl': {
      return ['login_token', 'contact_email'];
    }
    case 'huaweicloud': {
      return ['access_key', 'secret_key', 'security_token'];
    }
    case 'jdcloud': {
      return ['access_key_id', 'access_key_secret'];
    }
    default: {
      return [];
    }
  }
}

export function isOptionalDNSCredential(key: string) {
  return optionalKeys.has(key);
}

/** Builds the credentials JSON the server parses; throws on a missing value. */
export function userDNSCredentialsJson(
  provider: string,
  mode: string,
  fields: Record<string, string | undefined>,
) {
  const keys = userDNSCredentialKeys(provider, mode);
  if (keys.length === 0) throw new Error('DNS_INVALID_PROVIDER');
  const credentials: Record<string, string> = {};
  let contactEmail = '';
  for (const key of keys) {
    const value = (fields[key] ?? '').trim();
    if (!value && !optionalKeys.has(key))
      throw new Error('DNS_CREDENTIALS_REQUIRED');
    if (key === 'contact_email') contactEmail = value;
    else if (value) credentials[key] = value;
  }
  return JSON.stringify({
    credentials,
    ...(contactEmail ? { contact_email: contactEmail } : {}),
  });
}

export function useMyDNSAPIs(page: Ref<number>, pageSize: number) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: async () => {
      const result = await userApi.myDNSAPIService.List(
        new PaginationQuery({
          orderBy: ['-id'],
          paging: { page: page.value, pageSize },
        }).toRawParams(),
      );
      return {
        items: result.items ?? [],
        total: toPaginationTotal(result.total),
      };
    },
    queryKey: computed(() => [
      'myDNSAPIs',
      auth.sessionVersion,
      page.value,
      pageSize,
    ]),
    refetchOnWindowFocus: false,
  });
}

export const myDNSAPIApi = {
  create: (data: MyDNSAPI) => userApi.myDNSAPIService.Create({ data }),
  get: (id: string) => userApi.myDNSAPIService.Get({ id }),
  /** Every API of the caller, for pickers. */
  async listAll() {
    const result = await userApi.myDNSAPIService.List(
      new PaginationQuery({
        orderBy: ['-id'],
        paging: { page: 1, pageSize: 100 },
      }).toRawParams(),
    );
    return result.items ?? [];
  },
  remove: (row: MyDNSAPI) =>
    userApi.myDNSAPIService.Delete({ id: row.id, revision: row.revision }),
  update: (row: MyDNSAPI, data: MyDNSAPI, paths: string[]) =>
    userApi.myDNSAPIService.Update({
      data,
      id: row.id,
      revision: row.revision,
      updateMask: paths.join(','),
    }),
};
