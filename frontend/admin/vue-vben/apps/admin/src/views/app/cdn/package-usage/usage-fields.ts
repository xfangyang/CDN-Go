import { dateUtil } from '@vben/utils';

export const usagePresets = [
  'today',
  'yesterday',
  'week',
  'month',
  'custom',
] as const;
export const usageDateTimeFormat = 'YYYY-MM-DD HH:mm:ss';
const daysBack = { month: 29, today: 0, week: 6, yesterday: 1 } as const;

function customTime(value: unknown, timeZone: string) {
  if (typeof value !== 'string') throw new RangeError('INVALID_USAGE_RANGE');
  const date = dateUtil.tz(value, timeZone);
  if (!date.isValid() || date.format(usageDateTimeFormat) !== value) {
    throw new RangeError('INVALID_USAGE_RANGE');
  }
  return date;
}

export function usageRange(
  preset: unknown,
  timeZone: string,
  custom: unknown,
  now = dateUtil(),
) {
  let start: ReturnType<typeof dateUtil>;
  let end = now;
  if (preset === 'custom') {
    if (!Array.isArray(custom) || custom.length !== 2) {
      throw new RangeError('INVALID_USAGE_RANGE');
    }
    start = customTime(custom[0], timeZone);
    end = customTime(custom[1], timeZone);
  } else {
    if (typeof preset !== 'string' || !Object.hasOwn(daysBack, preset)) {
      throw new RangeError('INVALID_USAGE_RANGE');
    }
    const localDate = dateUtil.utc(now.tz(timeZone).format('YYYY-MM-DD'));
    const midnight = (days: number) =>
      dateUtil.tz(
        localDate.subtract(days, 'day').format('YYYY-MM-DD'),
        timeZone,
      );
    start = midnight(daysBack[preset as keyof typeof daysBack]);
    if (preset === 'yesterday') end = midnight(0);
  }
  if (!start.isBefore(end)) throw new RangeError('INVALID_USAGE_RANGE');
  return { endAt: end.toISOString(), startAt: start.toISOString() };
}

export function formatUsageBandwidth(value?: number) {
  return typeof value === 'number' && Number.isFinite(value)
    ? new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 }).format(
        value,
      )
    : undefined;
}
