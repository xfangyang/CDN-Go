import type { RouteRecordRaw } from 'vue-router';

import { expect, it } from 'vitest';

import { adminPortalRoutes, backendMenuNames } from './portal-catalog';

it('m2-07 R-AUTH-09 generates only reviewed admin pages with exact permission points', () => {
  const routes: RouteRecordRaw[] = [
    {
      name: 'Cdn',
      path: '/cdn',
      redirect: '/cdn/settings',
      meta: {
        title: 'CDN',
        authority: ['cdn:task:view', 'cdn:settings:manage'],
      },
      children: [
        {
          name: 'Tasks',
          path: 'tasks',
          meta: { title: 'tasks', authority: ['cdn:task:view'] },
          component: {},
        },
        {
          name: 'Settings',
          path: 'settings',
          meta: { title: 'settings', authority: ['cdn:settings:manage'] },
          component: {},
        },
      ],
    },
  ];
  expect(
    adminPortalRoutes(routes, ['cdn:task:view'])[0]?.children?.map(
      (route) => route.name,
    ),
  ).toEqual(['Tasks']);
  expect(adminPortalRoutes(routes, ['cdn:task:view'])[0]?.redirect).toBe(
    '/cdn/tasks',
  );
  expect(adminPortalRoutes(routes, ['cdn:task:*'])).toEqual([]);
  const names = backendMenuNames([
    {
      name: 'InjectedAdmin',
      children: [{ name: 'Tasks', component: 'unreviewed' }],
    },
  ]);
  const selected = adminPortalRoutes(routes, ['cdn:task:view'], names);
  expect(selected[0]?.children?.[0]?.name).toBe('Tasks');
  expect(selected[0]?.children?.[0]?.component).toEqual({});
});
