import type {
  cdnservicev1_CancelRechargeRequest as CancelRechargeRequest,
  cdnservicev1_CreateRechargeRequest as CreateRechargeRequest,
  cdnservicev1_Order as Order,
  cdnservicev1_OrderStatus as OrderStatus,
  cdnservicev1_OrderType as OrderType,
  cdnservicev1_PaymentDestination as PaymentDestination,
  cdnservicev1_SubmitRechargeProofRequest as SubmitRechargeProofRequest,
} from '@cdn/api/user';

import type { Ref } from 'vue';
import { computed } from 'vue';

import { createMyFinanceServiceClient } from '@cdn/api/user';
import { useMutation, useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { $t } from '#/locales';
import { userQueryClient } from '#/plugins/vue-query';
import { useUserAuth } from '#/stores/auth';
import { createUserTransport, UserApiError } from '#/transport/rest/client';
import {
  PaginationQuery,
  toPaginationTotal,
} from '#/transport/rest/pagination';

export type UserFinanceOrder = { id: string } & Order;
export type UserPaymentDestination = {
  address: string;
  id: string;
} & PaymentDestination;

export const rechargeOrderType = 'ORDER_TYPE_RECHARGE';
export const awaitingTransfer = 'ORDER_STATUS_AWAITING_TRANSFER';
const orderTypes = [
  rechargeOrderType,
  'ORDER_TYPE_PACKAGE_NEW',
  'ORDER_TYPE_PACKAGE_RENEW',
  'ORDER_TYPE_PACKAGE_CHANGE',
  'ORDER_TYPE_UPGRADE_PACK',
  'ORDER_TYPE_TRAFFIC_PACK',
  'ORDER_TYPE_ADMIN_ASSIGN',
] as const satisfies readonly OrderType[];
const orderStatuses = [
  awaitingTransfer,
  'ORDER_STATUS_PENDING_REVIEW',
  'ORDER_STATUS_APPROVED',
  'ORDER_STATUS_REJECTED',
  'ORDER_STATUS_CANCELLED',
  'ORDER_STATUS_PAID',
] as const satisfies readonly OrderStatus[];
const orderPaymentMethods = [
  'ORDER_PAYMENT_METHOD_BALANCE',
  'ORDER_PAYMENT_METHOD_NONE',
  'ORDER_PAYMENT_METHOD_USDT_TRANSFER',
] as const;
const financeValues = new Set<string>([
  ...orderPaymentMethods,
  ...orderStatuses,
  ...orderTypes,
]);
const orderStatusColors: Partial<Record<OrderStatus, string>> = {
  ORDER_STATUS_APPROVED: 'green',
  ORDER_STATUS_AWAITING_TRANSFER: 'blue',
  ORDER_STATUS_PAID: 'green',
  ORDER_STATUS_PENDING_REVIEW: 'gold',
  ORDER_STATUS_REJECTED: 'red',
};

export function userFinanceLabel(value?: string) {
  return value && financeValues.has(value)
    ? $t(`finance.values.${value}`)
    : $t('finance.unknown');
}

export function userFinanceStatusColor(status?: OrderStatus) {
  return status && orderStatusColors[status];
}

export function userFinanceOrderOptions(rechargesOnly: boolean) {
  const statuses = rechargesOnly
    ? orderStatuses.filter((value) => value !== 'ORDER_STATUS_PAID')
    : orderStatuses;
  return {
    statuses: statuses.map((value) => ({
      label: userFinanceLabel(value),
      value,
    })),
    types: orderTypes.map((value) => ({
      label: userFinanceLabel(value),
      value,
    })),
  };
}

const financeErrors: Record<string, string> = {
  CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_CONFLICT: 'finance.idempotencyConflict',
  CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_IN_PROGRESS:
    'finance.idempotencyInProgress',
  FINANCE_ERROR_REASON_INVALID_AMOUNT: 'finance.invalidAmount',
  FINANCE_ERROR_REASON_INVALID_HASH: 'finance.invalidHash',
  FINANCE_ERROR_REASON_INVALID_ORDER_STATE: 'finance.orderStateChanged',
  FINANCE_ERROR_REASON_NOT_FOUND: 'finance.notFound',
  FINANCE_ERROR_REASON_WALLET_UNAVAILABLE: 'finance.walletUnavailable',
};

export function userFinanceErrorMessage(error: unknown, fallback: string) {
  const reason = error instanceof UserApiError ? error.reason : undefined;
  const message =
    reason && Object.hasOwn(financeErrors, reason)
      ? financeErrors[reason]
      : undefined;
  return $t(message || fallback);
}

export function userFinanceReason(error: unknown, reason: string) {
  return error instanceof UserApiError && error.reason === reason;
}

// §6.2 / U-070: display amounts without converting monetary values to Number.
export function formatUserFinanceMoney(
  value?: string,
  currency?: string,
  places: 2 | 6 = 2,
): string {
  if (typeof value !== 'string') return '—';
  const parts = /^(-?)(\d+)(?:\.(\d{1,6}))?$/.exec(value);
  if (!parts) return '—';
  const [, sign, whole = '0', fraction = ''] = parts;
  const scale = 10n ** BigInt(places);
  let minor = BigInt(whole) * scale;
  minor += BigInt(fraction.padEnd(places, '0').slice(0, places));
  if ((fraction[places] ?? '0') >= '5') minor += 1n;
  const prefix = sign && minor > 0n ? '-' : '';
  const remainder = (minor % scale).toString().padStart(places, '0');
  const text = `${prefix}${minor / scale}.${remainder}`;
  return currency ? `${text} ${currency}` : text;
}

export function normalizeRechargeAmount(value: unknown) {
  if (typeof value !== 'string') return undefined;
  const input = value.trim();
  if (
    input.length > 64 ||
    !/^\d+(?:\.\d{1,6})?$/.test(input) ||
    !/[1-9]/.test(input)
  ) {
    return undefined;
  }
  const [whole = '0'] = input.split('.');
  return BigInt(whole) < 100_000_000_000_000n
    ? formatUserFinanceMoney(input, undefined, 6)
    : undefined;
}

export function normalizeRechargeHash(value: unknown) {
  if (typeof value !== 'string') return undefined;
  const hash = value.trim().toLowerCase();
  return /^[a-f\d]{64}$/.test(hash) ? hash : undefined;
}

function validFinanceID(value: unknown): value is string {
  return (
    typeof value === 'string' &&
    /^[1-9]\d{0,18}$/.test(value) &&
    BigInt(value) <= 9_223_372_036_854_775_807n
  );
}

function asFinanceOrder(row: Order, id?: string): UserFinanceOrder {
  if (!validFinanceID(row.id) || (id !== undefined && row.id !== id)) {
    throw new Error('INVALID_USER_FINANCE_ORDER');
  }
  return { ...row, id: row.id };
}

const finance = () => userApi.myFinanceService;
const balanceKey = (version: number) =>
  ['userFinanceBalance', version] as const;
const orderKey = (version: number, id?: string) =>
  ['userFinanceOrder', version, id] as const;

export async function fetchUserFinanceOrders(query: PaginationQuery) {
  const response = await finance().ListOrders(query.toRawParams());
  return {
    items: (response.items ?? []).map((row) => asFinanceOrder(row)),
    total: response.total,
  };
}

export function useUserFinanceBalance() {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: () => finance().GetBalance({}),
    queryKey: computed(() => balanceKey(auth.sessionVersion)),
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useUserFinanceOrder(id: Ref<string | undefined>) {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token && validFinanceID(id.value)),
    queryKey: computed(() => orderKey(auth.sessionVersion, id.value)),
    async queryFn({ queryKey: [, version, selected] }) {
      if (!validFinanceID(selected) || version !== auth.sessionVersion) {
        throw new Error('INVALID_USER_FINANCE_ORDER');
      }
      return asFinanceOrder(
        await finance().GetOrder({ id: selected }),
        selected,
      );
    },
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

async function readPaymentDestinations() {
  const auth = useUserAuth();
  const version = auth.sessionVersion;
  const wallets = new Map<string, UserPaymentDestination>();
  const pageSize = 100;
  let pages = 1;
  for (let page = 1; page <= pages; page++) {
    const response = await finance().ListWallets(
      new PaginationQuery({
        orderBy: ['id'],
        paging: { page, pageSize },
      }).toRawParams(),
    );
    if (version !== auth.sessionVersion) throw new Error('SESSION_CHANGED');
    if (page === 1) {
      pages = Math.ceil(toPaginationTotal(response.total) / pageSize);
    }
    if (!response.items?.length) break;
    for (const item of response.items) {
      if (
        !validFinanceID(item.id) ||
        !item.address ||
        item.currency !== 'USDT' ||
        item.network !== 'TRC20'
      ) {
        throw new Error('INVALID_USER_PAYMENT_DESTINATION');
      }
      wallets.set(item.id, { ...item, address: item.address, id: item.id });
    }
  }
  return [...wallets.values()];
}

export function useUserPaymentDestinations() {
  const auth = useUserAuth();
  return useQuery({
    enabled: computed(() => !!auth.token),
    queryFn: readPaymentDestinations,
    queryKey: computed(() => ['userPaymentDestinations', auth.sessionVersion]),
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export type UserRechargeAction =
  | { kind: 'cancel'; request: CancelRechargeRequest }
  | { kind: 'create'; request: CreateRechargeRequest }
  | { kind: 'proof'; request: SubmitRechargeProofRequest };

// R-FIN-08: an ambiguous response keeps the key for the same action/payload.
export function createUserRechargeSubmitter() {
  const auth = useUserAuth();
  const attempts = new Map<string, string>();
  let version = auth.sessionVersion;
  return async (action: UserRechargeAction) => {
    if (!auth.token) throw new Error('SESSION_CHANGED');
    if (action.kind !== 'create' && !validFinanceID(action.request.id)) {
      throw new Error('INVALID_USER_FINANCE_ORDER');
    }
    const current = auth.sessionVersion;
    if (current !== version) {
      attempts.clear();
      version = current;
    }
    const fingerprint = JSON.stringify([action.kind, action.request]);
    const key = attempts.get(fingerprint) ?? crypto.randomUUID();
    attempts.set(fingerprint, key);
    const client = createMyFinanceServiceClient(
      createUserTransport({ 'Idempotency-Key': key }),
    );
    let response: Order;
    switch (action.kind) {
      case 'cancel': {
        response = await client.CancelRecharge(action.request);
        break;
      }
      case 'create': {
        response = await client.CreateRecharge(action.request);
        break;
      }
      case 'proof': {
        response = await client.SubmitRechargeProof(action.request);
        break;
      }
    }
    if (current !== auth.sessionVersion) throw new Error('SESSION_CHANGED');
    const order = asFinanceOrder(
      response,
      action.kind === 'create' ? undefined : action.request.id,
    );
    attempts.delete(fingerprint);
    userQueryClient.setQueryData(orderKey(current, order.id), order);
    void userQueryClient.invalidateQueries({ queryKey: balanceKey(current) });
    return order;
  };
}

export function useUserRechargeAction() {
  return useMutation({
    mutationFn: createUserRechargeSubmitter(),
    retry: false,
  });
}
