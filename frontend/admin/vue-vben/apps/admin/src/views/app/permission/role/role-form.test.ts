import { describe, expect, it } from 'vitest';

import {
  changedRoleValues,
  isFixedRole,
  isInternalRole,
  roleFormValues,
} from './role-form';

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

  it('m2-03 / U-027 keeps the five built-in policies read-only in submissions', () => {
    for (const code of [
      'super_admin',
      'cdn_operator',
      'cdn_finance',
      'cdn_viewer',
      'cdn_customer',
    ]) {
      expect(isFixedRole(code)).toBe(true);
      expect(
        roleFormValues(
          {
            code,
            name: 'test-only-label',
            permissions: [],
            status: 'OFF',
            sortOrder: 2,
            description: 'test-only',
          },
          true,
        ),
      ).toEqual({
        name: 'test-only-label',
        sortOrder: 2,
        description: 'test-only',
      });
    }
    expect(isFixedRole('custom:cdn_viewer')).toBe(false);
    expect(isFixedRole()).toBe(false);
    expect(isInternalRole('platform:admin')).toBe(true);
    expect(isInternalRole('template:tenant:manager')).toBe(true);
    expect(isInternalRole('custom')).toBe(false);
    expect(
      changedRoleValues(
        { name: 'new', permissions: [12] },
        { name: 'old', permissions: [12] },
      ),
    ).toEqual({ name: 'new' });
    expect(
      changedRoleValues({ permissions: [12, 8] }, { permissions: [8, 12] }),
    ).toEqual({});
  });
});
