import type {
  licenseservicev1_SellerAccount as Account,
  licenseservicev1_LicenseActionRequest as ActionRequest,
  licenseservicev1_Customer as Customer,
  licenseservicev1_License as License,
  licenseservicev1_PaymentWallet as PaymentWallet,
  licenseservicev1_Role as Role,
  licenseservicev1_StorePackage as StorePackage,
  licenseservicev1_StoreSetting as StoreSetting,
  licenseservicev1_Template as Template,
} from '@cdn/api/license';

import { PaginationQuery } from '#/transport/rest/pagination';

import { sellerApi } from './seller';

export type {
  Account,
  ActionRequest,
  Customer,
  License,
  Role,
  StoreSetting,
  Template,
};

export async function fetchSellerOptions(kind: 'accounts' | 'roles') {
  const options: { label: string; value: string }[] = [];
  for (let page = 1; ; page++) {
    const query = new PaginationQuery({
      paging: { page, pageSize: 100 },
      orderBy: ['id'],
    }).toRawParams();
    const result = await (kind === 'roles'
      ? sellerApi.permissionService.List(query)
      : sellerApi.permissionService.ListRoles(query));
    for (const item of result.items || []) {
      options.push({
        label: (kind === 'roles' ? item.code : item.name) || '',
        value: item.id || '',
      });
    }
    if (BigInt(options.length) >= BigInt(result.total || '0')) return options;
    if (!result.items?.length) throw new Error('INVALID_PAGINATION');
  }
}

export async function fetchResource(resource: string, query: PaginationQuery) {
  const q = query.toRawParams();
  switch (resource) {
    case 'accounts': {
      return sellerApi.permissionService.ListAccounts(q);
    }
    case 'change-logs': {
      return sellerApi.changeLogService.List(q);
    }
    case 'check-events': {
      return sellerApi.checkEventService.List(q);
    }

    case 'customers': {
      return sellerApi.customerService.List(q);
    }
    case 'licenses': {
      return sellerApi.licenseService.List(q);
    }
    case 'payment-wallets': {
      return sellerApi.paymentWalletService.List(q);
    }
    case 'permissions': {
      return sellerApi.permissionService.List(q);
    }
    case 'roles': {
      return sellerApi.permissionService.ListRoles(q);
    }
    case 'store-accounts': {
      return sellerApi.storeAccountService.List(q);
    }
    case 'store-packages': {
      return sellerApi.storePackageService.List(q);
    }
    case 'templates': {
      return sellerApi.templateService.List(q);
    }
    default: {
      throw new Error('INVALID_REQUEST');
    }
  }
}

export async function saveResource(
  resource: string,
  data: Record<string, unknown>,
  original?: Record<string, unknown>,
) {
  const id = original?.id as string | undefined;
  const revision = original?.revision as string | undefined;
  switch (resource) {
    case 'accounts': {
      const { initialPassword, ...accountData } = data;
      return id
        ? sellerApi.permissionService.UpdateAccount({
            id,
            revision,
            data: accountData as Account,
          })
        : sellerApi.permissionService.CreateAccount({
            data: accountData as Account,
            initialPassword: initialPassword as string,
          });
    }
    case 'customers': {
      const value = data as Customer;
      return id
        ? sellerApi.customerService.Update({
            id,
            revision,
            data: value,
            updateMask: Object.keys(data)
              .filter((key) => data[key] !== original?.[key])
              .join(','),
          })
        : sellerApi.customerService.Create({ data: value });
    }

    case 'licenses': {
      return sellerApi.licenseService.Create({ data: data as License });
    }
    case 'payment-wallets': {
      return id
        ? sellerApi.paymentWalletService.Update({
            id,
            revision,
            data: data as PaymentWallet,
            updateMask: Object.keys(data)
              .filter((key) => data[key] !== original?.[key])
              .join(','),
          })
        : sellerApi.paymentWalletService.Create({
            data: data as PaymentWallet,
          });
    }
    case 'roles': {
      return id
        ? sellerApi.permissionService.UpdateRole({
            id,
            revision,
            data: data as Role,
          })
        : sellerApi.permissionService.CreateRole({ data: data as Role });
    }
    case 'store-packages': {
      return id
        ? sellerApi.storePackageService.Update({
            id,
            revision,
            data: data as StorePackage,
            updateMask: Object.keys(data)
              .filter((key) => data[key] !== original?.[key])
              .join(','),
          })
        : sellerApi.storePackageService.Create({ data: data as StorePackage });
    }
    case 'templates': {
      const value = {
        ...data,
        features:
          typeof data.features === 'string'
            ? data.features
                .split(',')
                .map((f) => f.trim())
                .filter(Boolean)
            : data.features,
      } as Template;
      return id
        ? sellerApi.templateService.Update({
            id,
            revision,
            data: value,
            updateMask: Object.keys(value)
              .filter(
                (key) =>
                  JSON.stringify(value[key as keyof Template]) !==
                  JSON.stringify(original?.[key]),
              )
              .join(','),
          })
        : sellerApi.templateService.Create({ data: value });
    }
    default: {
      throw new Error('INVALID_REQUEST');
    }
  }
}
/** 销售方发放激活码；明文只在这次响应里返回。 */
export function issueActivationCode(request: ActionRequest) {
  return sellerApi.licenseService.IssueActivationCode(request);
}
export async function licenseAction(action: string, request: ActionRequest) {
  switch (action) {
    case 'extend': {
      return sellerApi.licenseService.Extend(request);
    }
    case 'node_limit': {
      return sellerApi.licenseService.SetNodeLimit(request);
    }
    case 'resume': {
      return sellerApi.licenseService.Resume(request);
    }
    case 'revoke': {
      return sellerApi.licenseService.Revoke(request);
    }
    case 'suspend': {
      return sellerApi.licenseService.Suspend(request);
    }
    case 'unbind': {
      return sellerApi.licenseService.Unbind(request);
    }
    default: {
      throw new Error('INVALID_REQUEST');
    }
  }
}
