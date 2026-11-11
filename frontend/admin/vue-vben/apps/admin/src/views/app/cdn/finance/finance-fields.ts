import type {
  CdnRechargeStatisticsInterval,
  CdnRechargeStatisticsRequest,
} from '#/api/composables/finance';

import { dateUtil } from '@vben/utils';

import { validFinanceUserID } from './display';

export const statisticsIntervals = [
  'RECHARGE_STATISTICS_INTERVAL_DAY',
  'RECHARGE_STATISTICS_INTERVAL_MONTH',
  'RECHARGE_STATISTICS_INTERVAL_YEAR',
] as const satisfies readonly CdnRechargeStatisticsInterval[];

export function validStatisticsTimeZone(value?: string) {
  if (!value || value === 'Local') throw new RangeError('INVALID_FINANCE_ZONE');
  try {
    new Intl.DateTimeFormat('en', { timeZone: value }).resolvedOptions();
  } catch (error) {
    throw new RangeError('INVALID_FINANCE_ZONE', { cause: error });
  }
  return value;
}

export function formatStatisticsDate(value: string, timeZone: string) {
  return dateUtil.utc(value).tz(timeZone).format('YYYY-MM-DD');
}

export function rechargeStatisticsRequest({
  endDate,
  interval,
  startDate,
  timeZone,
  userId,
}: {
  endDate: string;
  interval: CdnRechargeStatisticsInterval;
  startDate: string;
  timeZone: string;
  userId?: string;
}): CdnRechargeStatisticsRequest {
  const user = userId?.trim();
  if (user && !validFinanceUserID(user)) {
    throw new RangeError('INVALID_FINANCE_USER');
  }
  if (!startDate || !endDate || startDate >= endDate) {
    throw new RangeError('INVALID_FINANCE_DATES');
  }
  const start = dateUtil.tz(startDate, timeZone);
  const end = dateUtil.tz(endDate, timeZone);
  if (
    !start.isValid() ||
    !end.isValid() ||
    start.format('YYYY-MM-DD') !== startDate ||
    end.format('YYYY-MM-DD') !== endDate ||
    !start.isBefore(end)
  ) {
    throw new RangeError('INVALID_FINANCE_DATES');
  }
  return {
    endAt: end.toISOString(),
    interval,
    startAt: start.toISOString(),
    timeZone,
    ...(user ? { userId: user } : {}),
  };
}
