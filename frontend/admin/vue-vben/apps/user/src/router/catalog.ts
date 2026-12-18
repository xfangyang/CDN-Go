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
    key: 'my-packages',
    path: '/packages/mine',
    permission: 'cdn:my-user-package:view',
    title: 'packages.mineTitle',
  },
  {
    key: 'buy-packages',
    path: '/packages/buy',
    permission: 'cdn:my-package-catalog:view',
    title: 'packages.buyTitle',
  },
  {
    key: 'traffic-packs',
    path: '/packages/traffic',
    permission: 'cdn:my-user-package:view',
    title: 'packages.trafficTitle',
  },
  {
    key: 'package-usage',
    path: '/packages/usage',
    permission: 'cdn:my-user-package:view',
    title: 'packageUsage.usageTitle',
  },
  {
    key: 'my-sites',
    path: '/sites',
    permission: 'cdn:my-site:view',
    title: 'site.title',
  },
  {
    key: 'my-streams',
    path: '/streams',
    permission: 'cdn:my-stream:view',
    title: 'stream.title',
  },
  {
    key: 'my-cc',
    path: '/cc',
    permission: 'cdn:my-cc:view',
    title: 'cc.title',
  },
  {
    key: 'my-acl',
    path: '/acl',
    permission: 'cdn:my-acl:view',
    title: 'acl.title',
  },
  {
    key: 'my-waf',
    path: '/waf',
    permission: 'cdn:my-waf:view',
    title: 'waf.title',
  },
  {
    key: 'my-certificates',
    path: '/certificates',
    permission: 'cdn:my-certificate:view',
    title: 'site.certificates',
  },
  {
    key: 'my-dns-apis',
    path: '/dns-apis',
    permission: 'cdn:my-certificate:view',
    title: 'dnsApi.title',
  },
  {
    key: 'my-cache-tasks',
    path: '/cache-tasks',
    permission: 'cdn:my-cache-task:view',
    title: 'cache.title',
  },
  {
    key: 'my-bans',
    path: '/bans',
    permission: 'cdn:my-ban:view',
    title: 'ban.title',
  },
  {
    key: 'recharge',
    path: '/finance/recharge',
    permission: 'cdn:my-finance:view',
    title: 'finance.rechargeTitle',
  },
  {
    key: 'orders',
    path: '/finance/orders',
    permission: 'cdn:my-finance:view',
    title: 'finance.ordersTitle',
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
