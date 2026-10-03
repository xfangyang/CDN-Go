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
): Record<string, unknown> {
  return Object.fromEntries(
    editableFields
      .filter((field) => Object.hasOwn(values, field))
      .map((field) => [field, values[field]]),
  );
}
