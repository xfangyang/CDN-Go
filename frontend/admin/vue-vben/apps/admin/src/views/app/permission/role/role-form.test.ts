import { describe, expect, it } from 'vitest';

import { roleFormValues } from './role-form';

describe('role editing (R-AUTH-09)', () => {
  it('preserves editable role fields without submitting inactive controls', () => {
    const editable = {
      code: 'cdn:test:viewer',
      description: 'A test role',
      name: 'Test viewer',
      permissions: [1, 2],
      sortOrder: 3,
      status: 'ON',
    };
    expect(
      roleFormValues({
        ...editable,
        dataScope: 'SELECTED_UNITS',
        fieldPermissions: [{ hiddenFields: ['email'], resource: 'User' }],
        id: 12,
        orgUnits: [4],
        tenantId: 0,
        tenantName: 'inactive',
        userHiddenFields: ['email'],
      }),
    ).toEqual(editable);
  });

  it('keeps clearing permissions explicit and does not invent missing values', () => {
    expect(roleFormValues({ name: 'Test viewer', permissions: [] })).toEqual({
      name: 'Test viewer',
      permissions: [],
    });
    expect(roleFormValues({})).toEqual({});
  });
});
