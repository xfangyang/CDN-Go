import { expect, it } from 'vitest';

import { adminPermissionHome } from './permission-home';

it('m2-03 sends a finance or minimal custom role to its permitted self-service page', () => {
  expect(adminPermissionHome(['me:view', 'sys:access_backend'])).toBe(
    '/profile',
  );
  expect(adminPermissionHome(['dashboard:view'])).toBe('/analytics');
  expect(adminPermissionHome(['sys:platform_admin'])).toBe('/profile');
});
