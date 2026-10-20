import { expect, it } from 'vitest';

import { userMenus, userPageCatalog, userPageMeta } from './catalog';

it('m2-07 R-AUTH-08 accepts only exact registered user portal pages and permission points', () => {
  const items = userPageCatalog.map((item) => ({ ...item }));
  expect(userMenus(items, 'user')).toHaveLength(7);
  expect(userMenus(items, 'admin')).toEqual([]);
  expect(
    userMenus(
      [
        {
          key: 'profile',
          path: '/admin/users',
          permission: 'cdn:account:view',
        },
      ],
      'user',
    ),
  ).toEqual([]);
  expect(
    userMenus(
      [
        {
          key: 'profile',
          path: '/account/profile',
          permission: 'sys:platform_admin',
        },
      ],
      'user',
    ),
  ).toEqual([]);
  expect(
    userMenus(
      [
        {
          key: 'profile',
          path: '/account/profile',
          permission: 'cdn:account:*',
        },
      ],
      'user',
    ),
  ).toEqual([]);
  expect(userPageMeta('messages')).toMatchObject({
    requiresAuth: true,
    portal: 'user',
    permission: 'cdn:my-message:view',
  });
  expect(() => userPageMeta('sites')).toThrow('UNKNOWN_USER_PAGE');
});
