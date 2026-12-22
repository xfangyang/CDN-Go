import type { RouteRecordRaw } from 'vue-router';

// M2-07 / R-AUTH-08: only reviewed local user routes can become menu entries.
export const userPageCatalog = [
  {
    key: 'overview',
    group: 'home',
    path: '/',
    permission: 'cdn:portal:view',
    title: 'overview.title',
  },
  {
    key: 'statistics-realtime',
    group: 'statistics',
    path: '/statistics/realtime',
    permission: 'cdn:my-statistics:view',
    title: 'statistics.realtime',
  },
  {
    key: 'statistics-ranking',
    group: 'statistics',
    path: '/statistics/ranking',
    permission: 'cdn:my-statistics:view',
    title: 'statistics.ranking',
  },
  {
    key: 'statistics-ports',
    group: 'statistics',
    path: '/statistics/ports',
    permission: 'cdn:my-statistics:view',
    title: 'statistics.ports',
  },
  {
    key: 'statistics-port-ranking',
    group: 'statistics',
    path: '/statistics/port-ranking',
    permission: 'cdn:my-statistics:view',
    title: 'statistics.portRanking',
  },
  {
    key: 'statistics-access-logs',
    group: 'statistics',
    path: '/statistics/access-logs',
    permission: 'cdn:my-access-log:view',
    title: 'statistics.accessLogs',
  },
  {
    key: 'statistics-waf-logs',
    group: 'statistics',
    path: '/statistics/waf-logs',
    permission: 'cdn:my-access-log:view',
    title: 'statistics.wafLogs',
  },
  {
    key: 'statistics-port-logs',
    group: 'statistics',
    path: '/statistics/port-logs',
    permission: 'cdn:my-access-log:view',
    title: 'statistics.portLogs',
  },
  {
    key: 'announcements',
    group: 'notice',
    path: '/announcements',
    permission: 'cdn:my-announcement:view',
    title: 'system.announcements',
  },
  {
    key: 'messages',
    group: 'notice',
    path: '/messages',
    permission: 'cdn:my-message:view',
    title: 'system.messages',
  },
  {
    key: 'my-packages',
    group: 'package',
    path: '/packages/mine',
    permission: 'cdn:my-user-package:view',
    title: 'packages.mineTitle',
  },
  {
    key: 'buy-packages',
    group: 'package',
    path: '/packages/buy',
    permission: 'cdn:my-package-catalog:view',
    title: 'packages.buyTitle',
  },
  {
    key: 'traffic-packs',
    group: 'package',
    path: '/packages/traffic',
    permission: 'cdn:my-user-package:view',
    title: 'packages.trafficTitle',
  },
  {
    key: 'package-usage',
    group: 'package',
    path: '/packages/usage',
    permission: 'cdn:my-user-package:view',
    title: 'packageUsage.usageTitle',
  },
  {
    key: 'my-sites',
    group: 'site',
    path: '/sites',
    permission: 'cdn:my-site:view',
    title: 'site.title',
  },
  {
    key: 'my-streams',
    group: 'site',
    path: '/streams',
    permission: 'cdn:my-stream:view',
    title: 'stream.title',
  },
  {
    key: 'my-cc',
    group: 'protect',
    path: '/cc',
    permission: 'cdn:my-cc:view',
    title: 'cc.title',
  },
  {
    key: 'my-acl',
    group: 'protect',
    path: '/acl',
    permission: 'cdn:my-acl:view',
    title: 'acl.title',
  },
  {
    key: 'my-waf',
    group: 'protect',
    path: '/waf',
    permission: 'cdn:my-waf:view',
    title: 'waf.title',
  },
  {
    key: 'my-certificates',
    group: 'site',
    path: '/certificates',
    permission: 'cdn:my-certificate:view',
    title: 'site.certificates',
  },
  {
    key: 'my-dns-apis',
    group: 'site',
    path: '/dns-apis',
    permission: 'cdn:my-certificate:view',
    title: 'dnsApi.title',
  },
  {
    key: 'my-cache-tasks',
    group: 'site',
    path: '/cache-tasks',
    permission: 'cdn:my-cache-task:view',
    title: 'cache.title',
  },
  {
    key: 'my-bans',
    group: 'statistics',
    path: '/bans',
    permission: 'cdn:my-ban:view',
    title: 'ban.title',
  },
  {
    key: 'recharge',
    group: 'finance',
    path: '/finance/recharge',
    permission: 'cdn:my-finance:view',
    title: 'finance.rechargeTitle',
  },
  {
    key: 'orders',
    group: 'finance',
    path: '/finance/orders',
    permission: 'cdn:my-finance:view',
    title: 'finance.ordersTitle',
  },
  {
    key: 'profile',
    group: 'account',
    path: '/account/profile',
    permission: 'cdn:account:view',
    title: 'registration.profile',
  },
  {
    key: 'security',
    group: 'account',
    path: '/account/security',
    permission: 'cdn:account:security',
    title: 'account.security',
  },
  {
    key: 'subscriptions',
    group: 'account',
    path: '/account/subscriptions',
    permission: 'cdn:my-subscription:view',
    title: 'system.subscriptions',
  },
  {
    key: 'logs',
    group: 'account',
    path: '/account/logs',
    permission: 'cdn:my-log:view',
    title: 'logs.title',
  },
] as const;
// 左侧导航的分组顺序：先常用业务，再账户相关。
export const userMenuGroups = [
  'home',
  'statistics',
  'site',
  'protect',
  'package',
  'finance',
  'notice',
  'account',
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
