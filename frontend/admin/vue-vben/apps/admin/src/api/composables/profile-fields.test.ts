import { expect, it } from 'vitest';

import { profileEditableValues } from './profile-fields';

it('m2-03 / R-AUTH-09 excludes authorization and account state from self-service', () => {
  expect(
    profileEditableValues({
      nickname: 'test-only',
      email: 'test-only@example.invalid',
      roleIds: [1],
      roles: ['super_admin'],
      userType: 'ADMIN',
      status: 'NORMAL',
      tenantId: 0,
      id: 999,
    }),
  ).toEqual({ nickname: 'test-only', email: 'test-only@example.invalid' });
});
