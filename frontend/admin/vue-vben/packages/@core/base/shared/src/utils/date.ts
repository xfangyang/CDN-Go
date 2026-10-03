import dayjs from 'dayjs';
import relativeTime from 'dayjs/plugin/relativeTime';
import timezone from 'dayjs/plugin/timezone';
import utc from 'dayjs/plugin/utc';

dayjs.extend(utc);
dayjs.extend(timezone);
dayjs.extend(relativeTime);

const dateUtil = dayjs;
let displayTimeZone = 'Asia/Shanghai';

export { dateUtil };

/** M0-04 / 6.2(7): use one deployment timezone independently of the browser. */
export function setDisplayTimeZone(timeZone: string) {
  new Intl.DateTimeFormat('en', { timeZone }).format();
  displayTimeZone = timeZone;
  dayjs.tz.setDefault(timeZone);
}

export function deploymentNow() {
  return dateUtil().tz(displayTimeZone);
}

export function formatDate(
  time: Date | number | string,
  format = 'YYYY-MM-DD',
) {
  if (time === null || time === undefined || time === '') return '';
  // Parse the instant first; dayjs.tz(string, zone) instead parses wall time.
  const date = dateUtil.utc(time).tz(displayTimeZone);
  return date.isValid() ? date.format(format) : '';
}

export function formatDateTime(time: Date | number | string) {
  return formatDate(time, 'YYYY-MM-DD HH:mm:ss');
}

/** Convert picker wall time in the deployment timezone to RFC3339 UTC. */
export function dateInputToUTC(value: Date | dayjs.Dayjs | string): string {
  const input = dateUtil.isDayjs(value)
    ? value.format('YYYY-MM-DD HH:mm:ss.SSS')
    : value;
  const date =
    typeof input === 'string' && !/(?:Z|[+-]\d{2}:?\d{2})$/i.test(input)
      ? dateUtil.tz(input, displayTimeZone)
      : dateUtil(input);
  if (!date.isValid()) throw new RangeError('INVALID_DATE');
  return date.utc().toISOString();
}

export function isDate(value: unknown): value is Date {
  return value instanceof Date;
}

export function isDayjsObject(value: unknown): value is dayjs.Dayjs {
  return dateUtil.isDayjs(value);
}
