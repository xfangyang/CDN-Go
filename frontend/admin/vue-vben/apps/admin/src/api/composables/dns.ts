import type {
  cdnservicev1_DNSAccount as CdnDNSAccount,
  cdnservicev1_DNSOwnershipPreview as CdnDNSOwnershipPreview,
  cdnservicev1_DNSRecordState as CdnDNSRecordState,
  cdnservicev1_RootDomain as CdnRootDomain,
  cdnservicev1_ConfirmDNSOwnershipRequest,
} from '@cdn/api/cdn/admin';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { queryClient } from '#/plugins/vue-query';
import { makeUpdateMask, type PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

export type {
  CdnDNSAccount,
  CdnDNSOwnershipPreview,
  CdnDNSRecordState,
  CdnRootDomain,
};
export const dnsProviders = [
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
export const dnsCredentialFields = [
  'access_key_id',
  'access_key_secret',
  'security_token',
  'secret_id',
  'secret_key',
  'session_token',
  'login_token',
  'access_key',
  'api_token',
  'api_id',
  'api_key',
  'api_secret',
  'contact_email',
] as const;
export function dnsCredentialKeys(provider: string, mode: string) {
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
export function dnsCredentialsInput(
  provider: string,
  mode: string,
  fields: Record<string, unknown>,
) {
  const keys = dnsCredentialKeys(provider, mode);
  if (keys.length === 0) throw new Error('DNS_INVALID_PROVIDER');
  const credentials: Record<string, string> = {};
  let contact_email: string | undefined;
  for (const key of keys) {
    const value =
      typeof fields[key] === 'string' ? (fields[key] as string) : '';
    if (!value && !['security_token', 'session_token'].includes(key))
      throw new Error('DNS_CREDENTIALS_REQUIRED');
    if (key === 'contact_email') contact_email = value;
    else if (value) credentials[key] = value;
  }
  return JSON.stringify({
    credentials,
    ...(contact_email ? { contact_email } : {}),
  });
}
function publicDNSAccount(row: CdnDNSAccount): CdnDNSAccount {
  const value = { ...row };
  delete value.credentialsJson;
  return value;
}
export function fetchDNSAccounts(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['dnsAccounts', query],
    retry: 0,
    staleTime: 0,
    queryFn: async () => {
      const response = await cdnApiClient.dNSAccountService.List(
        query.toRawParams(),
      );
      return { ...response, items: response.items?.map(publicDNSAccount) };
    },
  });
}
export async function fetchDNSAccount(id: string) {
  return publicDNSAccount(await cdnApiClient.dNSAccountService.Get({ id }));
}
export function fetchRootDomains(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['rootDomains', query],
    retry: 0,
    staleTime: 0,
    queryFn: () => cdnApiClient.rootDomainService.List(query.toRawParams()),
  });
}
export function fetchRootDomain(id: string) {
  return cdnApiClient.rootDomainService.Get({ id });
}
export function fetchDNSRecords(query: PaginationQuery) {
  return queryClient.fetchQuery({
    queryKey: ['dnsRecords', query],
    retry: 0,
    staleTime: 0,
    queryFn: () => cdnApiClient.dNSRecordService.List(query.toRawParams()),
  });
}
async function writeDNS<T>(call: () => Promise<T>): Promise<T> {
  try {
    return await call();
  } catch (error) {
    throw safeCdnRequestError(error);
  }
}
export function useCreateDNSAccount() {
  return useMutation({
    gcTime: 0,
    mutationFn: (data: Partial<CdnDNSAccount>) =>
      writeDNS(async () =>
        publicDNSAccount(
          await cdnApiClient.dNSAccountService.Create({
            data: data as CdnDNSAccount,
          }),
        ),
      ),
  });
}
export function useUpdateDNSAccount() {
  return useMutation({
    gcTime: 0,
    mutationFn: ({
      id,
      revision,
      values,
    }: {
      id: string;
      revision: string;
      values: Record<string, unknown>;
    }) =>
      writeDNS(async () =>
        publicDNSAccount(
          await cdnApiClient.dNSAccountService.Update({
            id,
            revision,
            data: values as CdnDNSAccount,
            updateMask: makeUpdateMask(Object.keys(values), false),
          }),
        ),
      ),
  });
}
export function useDeleteDNSAccount() {
  return useMutation({
    mutationFn: (id: string) =>
      writeDNS(() => cdnApiClient.dNSAccountService.Delete({ id })),
  });
}
export function useTestDNSConnection() {
  return useMutation({
    mutationFn: (id: string) =>
      writeDNS(() => cdnApiClient.dNSAccountService.TestConnection({ id })),
  });
}
export function useCreateRootDomain() {
  return useMutation({
    mutationFn: (data: Partial<CdnRootDomain>) =>
      writeDNS(() =>
        cdnApiClient.rootDomainService.Create({ data: data as CdnRootDomain }),
      ),
  });
}
export function useUpdateRootDomain() {
  return useMutation({
    mutationFn: ({
      id,
      revision,
      values,
    }: {
      id: string;
      revision: string;
      values: Record<string, unknown>;
    }) =>
      writeDNS(() =>
        cdnApiClient.rootDomainService.Update({
          id,
          revision,
          data: values as CdnRootDomain,
          updateMask: makeUpdateMask(Object.keys(values), false),
        }),
      ),
  });
}
export function useDeleteRootDomain() {
  return useMutation({
    mutationFn: (id: string) =>
      writeDNS(() => cdnApiClient.rootDomainService.Delete({ id })),
  });
}
export function usePreviewDNSOwnership() {
  return useMutation({
    mutationFn: ({
      id,
      providerRecordId,
    }: {
      id: string;
      providerRecordId: string;
    }) =>
      writeDNS(() =>
        cdnApiClient.dNSRecordService.PreviewOwnership({
          id,
          providerRecordId,
        }),
      ),
  });
}
export function useConfirmDNSOwnership() {
  return useMutation({
    mutationFn: (input: cdnservicev1_ConfirmDNSOwnershipRequest) =>
      writeDNS(() => cdnApiClient.dNSRecordService.ConfirmOwnership(input)),
  });
}
export function dnsStateName(row: CdnDNSRecordState) {
  if (
    row.desiredGeneration &&
    row.desiredGeneration !== '0' &&
    row.desiredGeneration === row.readbackGeneration
  )
    return 'verified';
  if (
    row.intentGeneration &&
    row.intentGeneration !== '0' &&
    !row.providerRecordId
  )
    return 'uncertain';
  return 'pending';
}
