const editableFields = [
  'name',
  'code',
  'sortOrder',
  'status',
  'description',
  'permissions',
];

/** R-AUTH-09: hidden tenant/data-scope/field permissions never enter role edits. */
export function roleFormValues(
  values: Record<string, unknown>,
  fixed = false,
): Record<string, unknown> {
  return Object.fromEntries(
    editableFields
      .filter(
        (field) =>
          !fixed || ['description', 'name', 'sortOrder'].includes(field),
      )
      .filter((field) => Object.hasOwn(values, field))
      .map((field) => [field, values[field]]),
  );
}

/** M2-03 / U-027: only these five codes have the fixed CDN matrix. */
export function isFixedRole(code?: string): boolean {
  return [
    'cdn_customer',
    'cdn_finance',
    'cdn_operator',
    'cdn_viewer',
    'super_admin',
  ].includes(code ?? '');
}

export function isInternalRole(code?: string): boolean {
  return code === 'platform:admin' || (code?.startsWith('template:') ?? false);
}

export function changedRoleValues(
  values: Record<string, unknown>,
  original: Record<string, unknown>,
) {
  return Object.fromEntries(
    Object.entries(values).filter(([key, value]) => {
      const previous = original[key];
      if (
        key === 'permissions' &&
        Array.isArray(value) &&
        Array.isArray(previous)
      ) {
        const sorted = (items: unknown[]) =>
          [...items].sort((a, b) => Number(a) - Number(b));
        return (
          JSON.stringify(sorted(value)) !== JSON.stringify(sorted(previous))
        );
      }
      return JSON.stringify(value) !== JSON.stringify(previous);
    }),
  );
}
