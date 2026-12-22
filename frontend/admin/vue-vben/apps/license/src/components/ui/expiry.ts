/** 概览页用：授权什么时候到期。 / When licences run out. */
export interface Term {
  expiresAt?: string;
  status?: string;
}

const DAY = 86_400_000;

// 吊销的授权不会续费，不计入。 / Revoked licences will never renew.
function liveEnds(terms: readonly Term[], now: number) {
  return terms
    .filter((term) => term.status !== 'LICENSE_STATUS_REVOKED')
    .map((term) => Date.parse(term.expiresAt ?? ''))
    .filter((end) => Number.isFinite(end) && end > now);
}

/** 未来 days 天内到期的授权数。 / Licences ending within the next days. */
export function endingSoon(terms: readonly Term[], now: number, days = 30) {
  return liveEnds(terms, now).filter((end) => end - now <= days * DAY).length;
}

/** 从本月起逐月的到期数量。 / Expiries per calendar month, from this month. */
export function expiryByMonth(
  terms: readonly Term[],
  now: number,
  months = 12,
) {
  const today = new Date(now);
  const buckets = Array.from({ length: months }, (_, index) => {
    const date = new Date(today.getFullYear(), today.getMonth() + index, 1);
    return { count: 0, month: date.getMonth() + 1, year: date.getFullYear() };
  });
  for (const end of liveEnds(terms, now)) {
    const date = new Date(end);
    const index =
      (date.getFullYear() - today.getFullYear()) * 12 +
      date.getMonth() -
      today.getMonth();
    const bucket = buckets[index];
    if (bucket) bucket.count += 1;
  }
  return buckets;
}
