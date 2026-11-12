export function normalizeTargetUsedBytes(value: unknown) {
  if (typeof value !== 'string') return;
  const digits = value.trim();
  if (!/^\d+$/.test(digits)) return;
  const bytes = digits.replace(/^0+/, '') || '0';
  if (bytes.length > 19 || BigInt(bytes) > 9_223_372_036_854_775_807n) return;
  return bytes;
}

export function normalizeUsageReason(value: unknown) {
  if (typeof value !== 'string') return;
  // Use the same Unicode whitespace as the server's strings.TrimSpace.
  const reason = value
    .replace(/^\p{White_Space}+/u, '')
    .replace(/(\P{White_Space})\p{White_Space}+$/u, '$1');
  if (!reason || [...reason].length > 512) return;
  return reason;
}
