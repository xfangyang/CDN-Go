import type { RouteRecordRaw } from 'vue-router';

// M2-07 / R-AUTH-08: only reviewed local user routes can become menu entries.
export const userPageCatalog = [
  {
    key: 'overview',
    path: '/',
    permission: 'cdn:portal:view',
    title: 'overview.title',
  },
  {
    key: 'announcements',
    path: '/announcements',
    permission: 'cdn:my-announcement:view',
    title: 'system.announcements',
  },
  {
    key: 'messages',
    path: '/messages',
    permission: 'cdn:my-message:view',
    title: 'system.messages',
  },
  {
    key: 'profile',
    path: '/account/profile',
    permission: 'cdn:account:view',
    title: 'registration.profile',
  },
  {
    key: 'security',
    path: '/account/security',
    permission: 'cdn:account:security',
    title: 'account.security',
  },
  {
    key: 'subscriptions',
    path: '/account/subscriptions',
    permission: 'cdn:my-subscription:view',
    title: 'system.subscriptions',
  },
  {
    key: 'logs',
    path: '/account/logs',
    permission: 'cdn:my-log:view',
    title: 'logs.title',
  },
] as const;
export function userMenus(
  items: { key?: string; path?: string; permission?: string }[],
  portal?: string,
) {
  if (portal !== 'user') return [];
  return userPageCatalog.filter((page) =>
    items.some(
      (item) =>
        item.key === page.key &&
        item.path === page.path &&
        item.permission === page.permission,
    ),
  );
}
export function userPageMeta(key: string): RouteRecordRaw['meta'] {
  const item = userPageCatalog.find((page) => page.key === key);
  if (!item) throw new Error('UNKNOWN_USER_PAGE');
  return {
    requiresAuth: true,
    portal: 'user',
    permission: item.permission,
    title: item.title,
  };
}
