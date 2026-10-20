import { expect, it } from 'vitest';

import { adminPermissionHome } from './permission-home';

it('m2-03 sends a finance or minimal custom role to its permitted self-service page', () => {
  expect(adminPermissionHome(['me:view', 'sys:access_backend'])).toBe(
    '/profile',
  );
  // M2-07: retained GoWind APIs alone do not grant the new CDN overview.
  expect(adminPermissionHome(['dashboard:view'])).toBe('/profile');
  expect(adminPermissionHome(['sys:platform_admin'])).toBe('/profile');
  expect(adminPermissionHome(['cdn:overview:view'])).toBe('/analytics');
});
