import type {
  cdnservicev1_AdjustBalanceRequest as AdjustBalanceRequest,
  cdnservicev1_ApproveRechargeRequest as ApproveRechargeRequest,
  cdnservicev1_PaymentWalletInput as PaymentWalletInput,
  cdnservicev1_RechargeStatisticsRequest as RechargeStatisticsRequest,
  cdnservicev1_RejectRechargeRequest as RejectRechargeRequest,
} from '@cdn/api/cdn/admin';

import {
  createFinanceServiceClient,
  createReceivableServiceClient,
} from '@cdn/api/cdn/admin';
import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';
import { transport } from '#/api/client';
import {
  makeUpdateMask,
  type PaginationQuery,
  requestApi,
} from '#/transport/rest';

const finance = cdnApiClient.financeService;
const receivables = cdnApiClient.receivableService;

function financeWriteTransport(key: string): typeof transport {
  return {
    ...transport,
    unary(path, method, body) {
      return requestApi({
        body,
        headers: { 'Idempotency-Key': key },
        method,
        path,
      });
    },
  };
}

function financeAction(key: string) {
  return createFinanceServiceClient(financeWriteTransport(key));
}

export function fetchFinanceWallets(query: PaginationQuery) {
  return finance.ListWallets(query.toRawParams());
}

export function fetchFinanceWallet(id: string) {
  return finance.GetWallet({ id });
}

export function useSaveFinanceWallet() {
  return useMutation({
    mutationFn: ({
      data,
      id,
      revision,
    }: {
      data: PaymentWalletInput;
      id?: string;
      revision?: string;
    }) =>
      id
        ? finance.UpdateWallet({
            data,
            id,
            revision,
            updateMask: makeUpdateMask(Object.keys(data), false),
          })
        : finance.CreateWallet({ data }),
  });
}

export function fetchFinanceOrders(query: PaginationQuery) {
  return finance.ListOrders(query.toRawParams());
}

export function fetchFinanceOrder(id: string) {
  return finance.GetOrder({ id });
}

type ReviewRequest =
  | { key: string; mode: 'approve'; request: ApproveRechargeRequest }
  | { key: string; mode: 'reject'; request: RejectRechargeRequest };

export function useReviewRecharge() {
  return useMutation({
    mutationFn: (action: ReviewRequest) =>
      action.mode === 'approve'
        ? financeAction(action.key).ApproveRecharge(action.request)
        : financeAction(action.key).RejectRecharge(action.request),
  });
}

export function fetchFinanceLedger(query: PaginationQuery) {
  return finance.ListBalanceTxns(query.toRawParams());
}

export function fetchCustomerBalance(userId: string) {
  return finance.GetBalance({ userId });
}

export function useAdjustCustomerBalance() {
  return useMutation({
    mutationFn: ({
      key,
      request,
    }: {
      key: string;
      request: AdjustBalanceRequest;
    }) => financeAction(key).AdjustBalance(request),
  });
}

export function fetchRechargeStatistics(request: RechargeStatisticsRequest) {
  return finance.RechargeStatistics(request);
}

export function fetchRechargeStatisticsTimeZone() {
  return finance.GetRechargeStatisticsTimeZone({});
}

export type CdnCreateReceivableRequest = Parameters<
  typeof receivables.Create
>[0];
export type CdnReceivable = Awaited<ReturnType<typeof receivables.Create>>;
type SettleReceivableRequest = Parameters<typeof receivables.Settle>[0];

type ReceivableWrite =
  | { mode: 'create'; request: CdnCreateReceivableRequest }
  | { mode: 'settle'; request: SettleReceivableRequest };

export function fetchReceivables(query: PaginationQuery) {
  return receivables.List(query.toRawParams());
}

export function useWriteReceivable() {
  return useMutation({
    mutationFn: (action: { key: string } & ReceivableWrite) => {
      const client = createReceivableServiceClient(
        financeWriteTransport(action.key),
      );
      return action.mode === 'create'
        ? client.Create(action.request)
        : client.Settle(action.request);
    },
    retry: false,
  });
}

export {
  type cdnservicev1_AdminBalanceTxn as CdnAdminBalanceTxn,
  type cdnservicev1_AdminOrder as CdnAdminOrder,
  type cdnservicev1_Balance as CdnFinanceBalance,
  type cdnservicev1_Order as CdnFinanceOrder,
  type cdnservicev1_PaymentWallet as CdnFinanceWallet,
  type cdnservicev1_RechargeStatisticsBucket as CdnRechargeStatisticsBucket,
  type cdnservicev1_RechargeStatisticsInterval as CdnRechargeStatisticsInterval,
  type cdnservicev1_RechargeStatisticsRequest as CdnRechargeStatisticsRequest,
  type cdnservicev1_RechargeStatisticsResponse as CdnRechargeStatistics,
} from '@cdn/api/cdn/admin';
