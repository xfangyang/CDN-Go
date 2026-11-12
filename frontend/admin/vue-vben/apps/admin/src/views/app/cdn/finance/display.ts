import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

export const pendingReview = 'ORDER_STATUS_PENDING_REVIEW';

const statuses = [
  'ORDER_STATUS_AWAITING_TRANSFER',
  pendingReview,
  'ORDER_STATUS_APPROVED',
  'ORDER_STATUS_REJECTED',
  'ORDER_STATUS_CANCELLED',
  'ORDER_STATUS_PAID',
];

const orderTypes = [
  'ORDER_TYPE_RECHARGE',
  'ORDER_TYPE_PACKAGE_NEW',
  'ORDER_TYPE_PACKAGE_RENEW',
  'ORDER_TYPE_PACKAGE_CHANGE',
  'ORDER_TYPE_UPGRADE_PACK',
  'ORDER_TYPE_TRAFFIC_PACK',
  'ORDER_TYPE_ADMIN_ASSIGN',
  'ORDER_TYPE_RECEIVABLE',
];

const ledgerTypes = [
  'BALANCE_TXN_TYPE_RECHARGE',
  'BALANCE_TXN_TYPE_ADMIN_CREDIT',
  'BALANCE_TXN_TYPE_ADMIN_DEBIT',
  'BALANCE_TXN_TYPE_PURCHASE',
  'BALANCE_TXN_TYPE_REFUND',
];

export function financeLabel(value?: string) {
  return value ? $t(`finance.value.${value}`) : '—';
}

export function financeStatusOptions() {
  return statuses.map((value) => ({ label: financeLabel(value), value }));
}

export function financeOrderTypeOptions() {
  return orderTypes.map((value) => ({ label: financeLabel(value), value }));
}

export function financeLedgerTypeOptions() {
  return ledgerTypes.map((value) => ({ label: financeLabel(value), value }));
}

// Amounts and sums travel as decimal strings, including values beyond Number precision.
export function displayFinanceAmount(value?: string): string {
  const parts = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value ?? '');
  if (!parts) return '—';
  const [, sign, whole = '0', fraction = ''] = parts;
  let cents =
    BigInt(whole) * 100n + BigInt(fraction.padEnd(2, '0').slice(0, 2));
  if ((fraction[2] ?? '0') >= '5') cents += 1n;
  const prefix = sign && cents > 0n ? '-' : '';
  return `${prefix}${cents / 100n}.${(cents % 100n).toString().padStart(2, '0')}`;
}

export function validPositiveFinanceAmount(value: string) {
  if (!/^\d+(?:\.\d{1,6})?$/.test(value) || value.length > 64) {
    return false;
  }
  const [whole = '0'] = value.split('.');
  return BigInt(whole) < 100_000_000_000_000n && /[1-9]/.test(value);
}

export function validFinanceUserID(value: string) {
  return /^[1-9]\d{0,9}$/.test(value) && BigInt(value) <= 4_294_967_295n;
}

type FinanceAction =
  'adjust' | 'approve' | 'createReceivable' | 'reject' | 'settleReceivable';
const actionAttempts = new Map<string, string>();

export function financeActionKey(action: FinanceAction, request: object) {
  const fingerprint = JSON.stringify([action, request]);
  const previous = actionAttempts.get(fingerprint);
  if (previous) return previous;
  const key = crypto.randomUUID();
  actionAttempts.set(fingerprint, key);
  return key;
}

export function finishFinanceAction(action: FinanceAction, request: object) {
  actionAttempts.delete(JSON.stringify([action, request]));
}

function financeErrorReason(error: unknown) {
  return error && typeof error === 'object' && 'reason' in error
    ? error.reason
    : undefined;
}

export function isStatisticsZoneError(error: unknown) {
  const reason = financeErrorReason(error);
  return (
    reason === 'FINANCE_ERROR_REASON_STATISTICS_TIME_ZONE_INVALID' ||
    reason === 'FINANCE_ERROR_REASON_STATISTICS_TIME_ZONE_CHANGED'
  );
}

export function reportFinanceError(error: unknown, fallback: string) {
  console.error(safeCdnRequestError(error));
  if (error instanceof RangeError) {
    if (error.message === 'INVALID_FINANCE_USER')
      return $t('finance.invalidUser');
    if (error.message === 'INVALID_FINANCE_DATES')
      return $t('finance.invalidDates');
    if (error.message === 'INVALID_FINANCE_ZONE') {
      return $t(
        'finance.error.FINANCE_ERROR_REASON_STATISTICS_TIME_ZONE_INVALID',
      );
    }
    if (error.message === 'INVALID_RECEIVABLE_DUE_AT')
      return $t('finance.receivable.invalidDueAt');
    if (error.message === 'INVALID_RECEIVABLE_AMOUNT')
      return $t('finance.invalidAmount');
    if (error.message === 'RECEIVABLE_TEXT_TOO_LONG')
      return $t('finance.receivable.textLimit');
    if (error.message === 'RECEIVABLE_SETTLEMENT_NOTE_REQUIRED')
      return $t('finance.receivable.noteRequired');
  }
  const reason = financeErrorReason(error);
  const localized =
    typeof reason === 'string' &&
    (/^FINANCE_ERROR_REASON_[A-Z_]+$/.test(reason) ||
      /^CDN_ADMIN_ERROR_REASON_IDEMPOTENCY_[A-Z_]+$/.test(reason));
  return localized ? $t(`finance.error.${reason}`) : $t(fallback);
}
