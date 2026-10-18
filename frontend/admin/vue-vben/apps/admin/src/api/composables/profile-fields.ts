/** M2-03 / R-AUTH-09: the general account DTO must never leak into self-service updates. */
export function profileEditableValues(values: Record<string, unknown>) {
  const fields = new Set([
    'address',
    'description',
    'email',
    'gender',
    'mobile',
    'nickname',
    'realname',
    'region',
    'telephone',
  ]);
  return Object.fromEntries(
    Object.entries(values).filter(([key]) => fields.has(key)),
  );
}
