export interface Validity {
  /** 剩余天数，过期为 0 / days left, 0 once expired */
  daysLeft: number;
  /** 已用比例 0–100 / share of the term used */
  used: number;
  state: 'ending' | 'expired' | 'running';
}

const DAY = 86_400_000;
const ENDING_DAYS = 30;

/** 授权有效期走到哪了；起止时间缺失时返回 undefined。 */
export function validity(
  from: string | undefined,
  to: string | undefined,
  now: number,
): undefined | Validity {
  const start = Date.parse(from ?? '');
  const end = Date.parse(to ?? '');
  if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) return;
  const used = Math.min(1, Math.max(0, (now - start) / (end - start)));
  const daysLeft = Math.max(0, Math.ceil((end - now) / DAY));
  let state: Validity['state'] = 'running';
  if (daysLeft === 0) state = 'expired';
  else if (daysLeft <= ENDING_DAYS) state = 'ending';
  return { daysLeft, used: Math.round(used * 100), state };
}
