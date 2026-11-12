import type { CdnCreateReceivableRequest } from '#/api';

import { dateInputToUTC, formatDateTime } from '@vben/utils';

import { validFinanceUserID, validPositiveFinanceAmount } from './display';

function receivableText(value: string) {
  // Match the whitespace and Unicode code point rules used by the service.
  const text = value
    .replace(/^\p{White_Space}+/u, '')
    .replace(/(\P{White_Space})\p{White_Space}+$/u, '$1');
  if ([...text].length > 512) throw new RangeError('RECEIVABLE_TEXT_TOO_LONG');
  return text;
}

function receivableDueAt(value: string) {
  try {
    const dueAt = dateInputToUTC(value);
    if (formatDateTime(dueAt) === value) return dueAt;
  } catch (error) {
    throw new RangeError('INVALID_RECEIVABLE_DUE_AT', { cause: error });
  }
  throw new RangeError('INVALID_RECEIVABLE_DUE_AT');
}

export function receivableCreateRequest(values: {
  amount?: string;
  dueAt?: string;
  remark?: string;
  userId?: string;
}): CdnCreateReceivableRequest {
  const userId = values.userId?.trim() ?? '';
  if (!validFinanceUserID(userId)) throw new RangeError('INVALID_FINANCE_USER');
  const amount = values.amount?.trim() ?? '';
  if (!validPositiveFinanceAmount(amount)) {
    throw new RangeError('INVALID_RECEIVABLE_AMOUNT');
  }
  const dueAt = receivableDueAt(values.dueAt?.trim() ?? '');
  const remark = receivableText(values.remark ?? '');
  return { amount, dueAt, remark, userId };
}

export function receivableSettlementNote(value: string) {
  const note = receivableText(value);
  if (!note) throw new RangeError('RECEIVABLE_SETTLEMENT_NOTE_REQUIRED');
  return note;
}
