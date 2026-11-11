import { useUserStore } from '@vben/stores';

import { createPackagePurchaseServiceClient } from '@cdn/api/cdn/admin';
import { useMutation } from '@tanstack/vue-query';

import { transport } from '#/api/client';
import { requestApi } from '#/transport/rest';

type PackagePurchaseService = ReturnType<
  typeof createPackagePurchaseServiceClient
>;
export type CdnPackageAssignRequest = Parameters<
  PackagePurchaseService['Assign']
>[0];
export type CdnPackageExtendRequest = Parameters<
  PackagePurchaseService['Extend']
>[0];
export type CdnAdminPackagePurchaseResult = Awaited<
  ReturnType<PackagePurchaseService['Assign']>
>;
export type { cdnservicev1_PackageBillingPeriod as CdnPackageBillingPeriod } from '@cdn/api/cdn/admin';

type Attempt<Request> = { key: string; rejected: boolean; request: Request };
const assignments = new Map<string, Attempt<CdnPackageAssignRequest>>();
const extensions = new Map<string, Attempt<CdnPackageExtendRequest>>();

function purchaseAction(key: string) {
  return createPackagePurchaseServiceClient({
    ...transport,
    unary(path, method, body) {
      return requestApi({
        body,
        headers: { 'Idempotency-Key': key },
        method,
        path,
      });
    },
  });
}

async function submitPurchase<Request>(
  attempts: Map<string, Attempt<Request>>,
  fingerprint: string,
  request: Request,
  send: (
    client: PackagePurchaseService,
    request: Request,
  ) => Promise<CdnAdminPackagePurchaseResult>,
) {
  const previous = attempts.get(fingerprint);
  // A lost reply can change the revision seen when the drawer is reopened.
  // Replay the original request until the server confirms its outcome.
  const sameRequest =
    JSON.stringify(previous?.request) === JSON.stringify(request);
  const attempt =
    previous && (!previous.rejected || sameRequest)
      ? previous
      : { key: crypto.randomUUID(), rejected: false, request };
  attempts.set(fingerprint, attempt);
  try {
    const result = await send(purchaseAction(attempt.key), attempt.request);
    if (
      !result.order?.orderNo ||
      !result.package?.package?.id ||
      !result.term
    ) {
      throw new Error('PACKAGE_PURCHASE_RESULT_MISSING');
    }
    if (attempts.get(fingerprint) === attempt) attempts.delete(fingerprint);
    return result;
  } catch (error) {
    const reason =
      error && typeof error === 'object' && 'reason' in error
        ? error.reason
        : undefined;
    // A revision conflict permits a new reviewed request with a fresh revision.
    attempt.rejected = reason === 'USER_PACKAGE_CONFLICT_REVISION';
    throw error;
  }
}

export function useAssignUserPackage() {
  const user = useUserStore();
  return useMutation({
    mutationFn: (request: CdnPackageAssignRequest) => {
      const operator = user.userInfo?.id;
      if (!operator) throw new Error('PACKAGE_PURCHASE_OPERATOR_REQUIRED');
      return submitPurchase(
        assignments,
        JSON.stringify([operator, request]),
        request,
        (client, data) => client.Assign(data),
      );
    },
    retry: false,
  });
}

export function useExtendUserPackage() {
  const user = useUserStore();
  return useMutation({
    mutationFn: (request: CdnPackageExtendRequest) => {
      const operator = user.userInfo?.id;
      if (!operator) throw new Error('PACKAGE_PURCHASE_OPERATOR_REQUIRED');
      return submitPurchase(
        extensions,
        JSON.stringify([operator, request.id, request.days]),
        request,
        (client, data) => client.Extend(data),
      );
    },
    retry: false,
  });
}
