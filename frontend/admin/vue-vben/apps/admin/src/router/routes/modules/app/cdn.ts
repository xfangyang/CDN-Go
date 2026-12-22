import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

// 所有业务页面的 URL 仍保持 /cdn/...；只在左侧菜单里按业务分组，避免全部堆在一个目录下。
const pages: RouteRecordRaw[] = [
  {
    path: 'statistics/realtime',
    name: 'CdnStatisticsRealtime',
    component: () => import('#/views/app/cdn/statistics/realtime.vue'),
    meta: {
      title: $t('statistics.realtime'),
      icon: 'lucide:activity',
      authority: ['cdn:statistics:view'],
    },
  },
  {
    path: 'statistics/ranking',
    name: 'CdnStatisticsRanking',
    component: () => import('#/views/app/cdn/statistics/ranking.vue'),
    meta: {
      title: $t('statistics.ranking'),
      icon: 'lucide:chart-bar',
      authority: ['cdn:statistics:view'],
    },
  },
  {
    path: 'statistics/ports',
    name: 'CdnStatisticsPorts',
    component: () => import('#/views/app/cdn/statistics/ports.vue'),
    meta: {
      title: $t('statistics.ports'),
      icon: 'lucide:chart-line',
      authority: ['cdn:statistics:view'],
    },
  },
  {
    path: 'statistics/port-ranking',
    name: 'CdnStatisticsPortRanking',
    component: () => import('#/views/app/cdn/statistics/port-ranking.vue'),
    meta: {
      title: $t('statistics.portRanking'),
      icon: 'lucide:list-ordered',
      authority: ['cdn:statistics:view'],
    },
  },
  {
    path: 'statistics/access-logs',
    name: 'CdnStatisticsAccessLogs',
    component: () => import('#/views/app/cdn/statistics/access-logs.vue'),
    meta: {
      title: $t('statistics.accessLogs'),
      icon: 'lucide:file-text',
      authority: ['cdn:access-log:view'],
    },
  },
  {
    path: 'statistics/waf-logs',
    name: 'CdnStatisticsWafLogs',
    component: () => import('#/views/app/cdn/statistics/waf-logs.vue'),
    meta: {
      title: $t('statistics.wafLogs'),
      icon: 'lucide:shield-alert',
      authority: ['cdn:access-log:view'],
    },
  },
  {
    path: 'statistics/port-logs',
    name: 'CdnStatisticsPortLogs',
    component: () => import('#/views/app/cdn/statistics/port-logs.vue'),
    meta: {
      title: $t('statistics.portLogs'),
      icon: 'lucide:scroll-text',
      authority: ['cdn:access-log:view'],
    },
  },
  {
    path: 'packages',
    name: 'CdnPackageCatalog',
    component: () => import('#/views/app/cdn/package/index.vue'),
    meta: {
      title: $t('packages.title'),
      icon: 'lucide:package',
      authority: ['cdn:package:view'],
    },
  },
  {
    path: 'user-packages',
    name: 'CdnUserPackages',
    component: () => import('#/views/app/cdn/user-package/index.vue'),
    meta: {
      title: $t('soldPackages.title'),
      icon: 'lucide:package-check',
      authority: ['cdn:user-package:view'],
    },
  },
  {
    path: 'package-monitor',
    name: 'CdnPackageMonitor',
    component: () => import('#/views/app/cdn/package-monitor/index.vue'),
    meta: {
      title: $t('packageUsage.monitorTitle'),
      icon: 'lucide:activity',
      authority: ['cdn:user-package:view'],
    },
  },
  {
    path: 'package-usage',
    name: 'CdnPackageUsage',
    component: () => import('#/views/app/cdn/package-usage/index.vue'),
    meta: {
      title: $t('packageUsage.usageTitle'),
      icon: 'lucide:chart-no-axes-combined',
      authority: ['cdn:user-package:view'],
    },
  },
  {
    path: 'upgrade-packs',
    name: 'CdnUpgradePacks',
    component: () => import('#/views/app/cdn/upgrade-pack/index.vue'),
    meta: {
      title: $t('upgradePack.title'),
      icon: 'lucide:package-plus',
      authority: ['cdn:package:view'],
    },
  },
  {
    path: 'traffic-packs',
    name: 'CdnTrafficPacks',
    component: () => import('#/views/app/cdn/traffic-pack/index.vue'),
    meta: {
      title: $t('trafficPack.title'),
      icon: 'lucide:network',
      authority: ['cdn:package:view'],
    },
  },
  {
    path: 'marketing',
    name: 'CdnPackageMarketing',
    component: () => import('#/views/app/cdn/marketing/index.vue'),
    meta: {
      title: $t('marketing.title'),
      icon: 'lucide:ticket-percent',
      authority: ['cdn:package:view'],
    },
  },
  {
    path: 'finance',
    name: 'CdnFinance',
    component: () => import('#/views/app/cdn/finance/index.vue'),
    meta: {
      title: $t('finance.title'),
      icon: 'lucide:wallet',
      authority: ['cdn:finance:view'],
    },
  },
  {
    path: 'l2',
    name: 'CdnL2',
    component: () => import('#/views/app/cdn/l2/index.vue'),
    meta: {
      title: $t('l2.title'),
      icon: 'lucide:layers',
      authority: ['cdn:l2:view'],
    },
  },
  {
    path: 'monitor/points',
    name: 'CdnMonitorPoints',
    component: () => import('#/views/app/cdn/monitor/points/index.vue'),
    meta: {
      title: $t('monitor.points'),
      icon: 'lucide:radio-tower',
      authority: ['cdn:monitor:view'],
    },
  },
  {
    path: 'monitor/groups',
    name: 'CdnMonitorGroups',
    component: () => import('#/views/app/cdn/monitor/groups/index.vue'),
    meta: {
      title: $t('monitor.groups'),
      icon: 'lucide:group',
      authority: ['cdn:monitor:view'],
    },
  },
  {
    path: 'monitor/policies',
    name: 'CdnMonitorPolicies',
    component: () => import('#/views/app/cdn/monitor/policies/index.vue'),
    meta: {
      title: $t('monitor.policies'),
      icon: 'lucide:list-checks',
      authority: ['cdn:monitor:view'],
    },
  },
  {
    path: 'monitor/targets',
    name: 'CdnMonitorTargets',
    component: () => import('#/views/app/cdn/monitor/targets/index.vue'),
    meta: {
      title: $t('monitor.targets'),
      icon: 'lucide:activity',
      authority: ['cdn:monitor:view'],
    },
  },
  {
    path: 'monitor/switch-logs',
    name: 'CdnMonitorSwitchLogs',
    component: () => import('#/views/app/cdn/monitor/switch-logs/index.vue'),
    meta: {
      title: $t('monitor.switchLogs'),
      icon: 'lucide:history',
      authority: ['cdn:monitor:view'],
    },
  },
  {
    path: 'monitor/settings',
    name: 'CdnMonitorSettings',
    component: () => import('#/views/app/cdn/monitor/settings/index.vue'),
    meta: {
      title: $t('monitor.settings'),
      icon: 'lucide:settings',
      authority: ['cdn:monitor:view'],
    },
  },
  {
    path: 'monitor/bandwidth',
    name: 'CdnMonitorBandwidth',
    component: () => import('#/views/app/cdn/monitor/bandwidth/index.vue'),
    meta: {
      title: $t('monitor.bandwidth'),
      icon: 'lucide:gauge',
      authority: ['cdn:monitor:view'],
    },
  },
  {
    path: 'line-groups',
    name: 'CdnLineGroups',
    component: () => import('#/views/app/cdn/line-group/index.vue'),
    meta: {
      title: $t('lines.title'),
      icon: 'lucide:network',
      authority: ['cdn:line:view'],
    },
  },
  {
    path: 'dns/accounts',
    name: 'CdnDNSAccounts',
    component: () => import('#/views/app/cdn/dns/account/index.vue'),
    meta: {
      title: $t('dns.accounts'),
      icon: 'lucide:globe',
      authority: ['cdn:dns:view'],
    },
  },
  {
    path: 'dns/root-domains',
    name: 'CdnRootDomains',
    component: () => import('#/views/app/cdn/dns/root-domain/index.vue'),
    meta: {
      title: $t('dns.roots'),
      icon: 'lucide:globe',
      authority: ['cdn:dns:view'],
    },
  },
  {
    path: 'dns/reconcile',
    name: 'CdnDNSReconcile',
    component: () => import('#/views/app/cdn/dns/reconcile/index.vue'),
    meta: {
      title: $t('dns.reconcile.title'),
      icon: 'lucide:list-checks',
      authority: ['cdn:dns:view'],
    },
  },
  {
    path: 'dns/errors',
    name: 'CdnDNSErrors',
    component: () => import('#/views/app/cdn/dns/error/index.vue'),
    meta: {
      title: $t('dns.errors.title'),
      icon: 'lucide:circle-alert',
      authority: ['cdn:dns:view'],
    },
  },
  {
    path: 'dns/records',
    name: 'CdnDNSRecords',
    component: () => import('#/views/app/cdn/dns/task/index.vue'),
    meta: {
      title: $t('dns.records'),
      icon: 'lucide:globe',
      authority: ['cdn:dns:view'],
    },
  },

  {
    path: 'config/nginx',
    name: 'CdnConfigNginx',
    component: () => import('#/views/app/cdn/config/nginx/index.vue'),
    meta: {
      title: $t('scoped.nginx'),
      icon: 'lucide:settings',
      authority: ['cdn:config:view'],
    },
  },
  {
    path: 'config/firewall',
    name: 'CdnConfigFirewall',
    component: () => import('#/views/app/cdn/config/firewall/index.vue'),
    meta: {
      title: $t('scoped.firewall'),
      icon: 'lucide:shield',
      authority: ['cdn:config:view'],
    },
  },
  {
    path: 'config/waf',
    name: 'CdnConfigWaf',
    component: () => import('#/views/app/cdn/config/waf/index.vue'),
    meta: {
      title: $t('scoped.waf'),
      icon: 'lucide:shield-check',
      authority: ['cdn:config:view'],
    },
  },
  {
    path: 'config/error-pages',
    name: 'CdnConfigErrorPages',
    component: () => import('#/views/app/cdn/config/error-pages/index.vue'),
    meta: {
      title: $t('scoped.errorPages'),
      icon: 'lucide:settings',
      authority: ['cdn:config:view'],
    },
  },
  {
    path: 'config/resource-limits',
    name: 'CdnConfigResourceLimits',
    component: () => import('#/views/app/cdn/config/resource-limits/index.vue'),
    meta: {
      title: $t('scoped.resourceLimits'),
      icon: 'lucide:settings',
      authority: ['cdn:config:view'],
    },
  },
  {
    path: 'sites',
    name: 'CdnSites',
    component: () => import('#/views/app/cdn/site/index.vue'),
    meta: {
      title: $t('site.title'),
      icon: 'lucide:globe',
      authority: ['cdn:site:view'],
    },
  },
  {
    path: 'streams',
    name: 'CdnStreams',
    component: () => import('#/views/app/cdn/stream/index.vue'),
    meta: {
      title: $t('stream.title'),
      icon: 'lucide:network',
      authority: ['cdn:stream:view'],
    },
  },
  {
    path: 'cc',
    name: 'CdnCc',
    component: () => import('#/views/app/cdn/cc/index.vue'),
    meta: {
      title: $t('cc.title'),
      icon: 'lucide:shield-alert',
      authority: ['cdn:cc:view'],
    },
  },
  {
    path: 'waf',
    name: 'CdnWaf',
    component: () => import('#/views/app/cdn/waf/index.vue'),
    meta: {
      title: $t('waf.title'),
      icon: 'lucide:shield-ban',
      authority: ['cdn:waf:view'],
    },
  },
  {
    path: 'acl',
    name: 'CdnAcl',
    component: () => import('#/views/app/cdn/acl/index.vue'),
    meta: {
      title: $t('acl.title'),
      icon: 'lucide:shield-check',
      authority: ['cdn:acl:view'],
    },
  },
  {
    path: 'certificates',
    name: 'CdnCertificates',
    component: () => import('#/views/app/cdn/certificate/index.vue'),
    meta: {
      title: $t('site.certificates'),
      icon: 'lucide:shield-check',
      authority: ['cdn:certificate:view'],
    },
  },
  {
    path: 'cache-tasks',
    name: 'CdnCacheTasks',
    component: () => import('#/views/app/cdn/cache-task/index.vue'),
    meta: {
      title: $t('cache.title'),
      icon: 'lucide:refresh-cw',
      authority: ['cdn:cache-task:view'],
    },
  },
  {
    path: 'bans',
    name: 'CdnBans',
    component: () => import('#/views/app/cdn/ban/index.vue'),
    meta: {
      title: $t('ban.title'),
      icon: 'lucide:shield-ban',
      authority: ['cdn:ban:view'],
    },
  },
  {
    path: 'areas',
    name: 'CdnAreas',
    component: () => import('#/views/app/cdn/area/index.vue'),
    meta: {
      title: $t('nodes.areas'),
      icon: 'lucide:map',
      authority: ['cdn:area:view'],
    },
  },
  {
    path: 'node-monitor',
    name: 'CdnNodeMonitor',
    component: () => import('#/views/app/cdn/node-monitor/index.vue'),
    meta: {
      title: $t('nodeMonitor.title'),
      icon: 'lucide:activity',
      authority: ['cdn:node:view'],
    },
  },
  {
    path: 'nodes',
    name: 'CdnNodes',
    component: () => import('#/views/app/cdn/node/index.vue'),
    meta: {
      title: $t('nodes.nodes'),
      icon: 'lucide:server',
      authority: ['cdn:node:view'],
    },
  },
  {
    path: 'license',
    name: 'CdnLicense',
    component: () => import('#/views/app/cdn/license/index.vue'),
    meta: {
      title: $t('license.title'),
      icon: 'lucide:key-round',
      authority: ['cdn:license:view'],
    },
  },
  {
    path: 'tasks',
    name: 'CdnSystemTasks',
    component: () => import('#/views/app/cdn/task/index.vue'),
    meta: {
      title: $t('tasks.title'),
      icon: 'lucide:list-checks',
      authority: ['cdn:task:view'],
    },
  },
  {
    path: 'settings',
    name: 'CdnSettings',
    component: () => import('#/views/app/cdn/setting/index.vue'),
    meta: {
      title: $t('system.settings'),
      icon: 'lucide:settings',
      authority: ['cdn:settings:manage'],
    },
  },
  {
    path: 'announcements',
    name: 'CdnAnnouncements',
    component: () => import('#/views/app/cdn/announcement/index.vue'),
    meta: {
      title: $t('system.announcements'),
      icon: 'lucide:megaphone',
      authority: ['cdn:announcement:view'],
    },
  },
  {
    path: 'messages',
    name: 'CdnMessages',
    component: () => import('#/views/app/cdn/message/index.vue'),
    meta: {
      title: $t('system.messages'),
      icon: 'lucide:mail',
      authority: ['cdn:message:view'],
    },
  },
  {
    path: 'notifications',
    name: 'CdnNotifications',
    component: () => import('#/views/app/cdn/notification/index.vue'),
    meta: {
      title: $t('system.notifications'),
      icon: 'lucide:send',
      authority: ['cdn:notification:view'],
    },
  },
  {
    path: 'customers',
    name: 'CdnCustomers',
    component: () => import('#/views/app/cdn/customer/index.vue'),
    meta: {
      title: $t('cdn.customers'),
      icon: 'lucide:users',
      authority: ['sys:platform_admin', 'cdn:customer:view'],
    },
  },
  {
    path: 'user-groups',
    name: 'CdnUserGroups',
    component: () => import('#/views/app/cdn/user_group/index.vue'),
    meta: {
      title: $t('cdn.groups'),
      icon: 'lucide:group',
      authority: ['sys:platform_admin', 'cdn:user-group:view'],
    },
  },
  {
    path: 'registration-settings',
    name: 'CdnRegistrationSettings',
    component: () =>
      import('#/views/app/cdn/customer/registration-settings.vue'),
    meta: {
      title: $t('cdn.settings'),
      icon: 'lucide:settings',
      authority: ['sys:platform_admin', 'super_admin'],
    },
  },
];

interface MenuGroup {
  icon: string;
  name: string;
  order: number;
  paths: string[];
  title: string;
}
const groups: MenuGroup[] = [
  {
    name: 'CdnGroupStatistics',
    order: 2009,
    icon: 'lucide:chart-pie',
    title: $t('cdn.menu.statistics'),
    paths: [
      'statistics/realtime',
      'statistics/ranking',
      'statistics/ports',
      'statistics/port-ranking',
      'statistics/access-logs',
      'statistics/waf-logs',
      'statistics/port-logs',
      'bans',
    ],
  },
  {
    name: 'CdnGroupCustomers',
    order: 2010,
    icon: 'lucide:users',
    title: $t('cdn.menu.customers'),
    paths: ['customers', 'user-groups', 'registration-settings'],
  },
  {
    name: 'CdnGroupPackages',
    order: 2011,
    icon: 'lucide:package',
    title: $t('cdn.menu.packages'),
    paths: [
      'packages',
      'user-packages',
      'upgrade-packs',
      'traffic-packs',
      'marketing',
      'finance',
      'package-usage',
      'package-monitor',
    ],
  },
  {
    name: 'CdnGroupSites',
    order: 2012,
    icon: 'lucide:globe',
    title: $t('cdn.menu.sites'),
    paths: [
      'sites',
      'streams',
      'certificates',
      'cache-tasks',
      'config/nginx',
      'config/error-pages',
      'config/resource-limits',
    ],
  },
  {
    name: 'CdnGroupSecurity',
    order: 2013,
    icon: 'lucide:shield-check',
    title: $t('cdn.menu.security'),
    paths: ['cc', 'waf', 'acl', 'config/firewall', 'config/waf'],
  },
  {
    name: 'CdnGroupDns',
    order: 2014,
    icon: 'lucide:network',
    title: $t('cdn.menu.dns'),
    paths: [
      'line-groups',
      'dns/accounts',
      'dns/root-domains',
      'dns/records',
      'dns/reconcile',
      'dns/errors',
    ],
  },
  {
    name: 'CdnGroupNodes',
    order: 2015,
    icon: 'lucide:server',
    title: $t('cdn.menu.nodes'),
    paths: [
      'areas',
      'nodes',
      'node-monitor',
      'l2',
      'monitor/points',
      'monitor/groups',
      'monitor/policies',
      'monitor/targets',
      'monitor/switch-logs',
      'monitor/bandwidth',
      'monitor/settings',
    ],
  },
  {
    name: 'CdnGroupOps',
    order: 2016,
    icon: 'lucide:settings-2',
    title: $t('cdn.menu.ops'),
    paths: [
      'license',
      'tasks',
      'settings',
      'announcements',
      'messages',
      'notifications',
    ],
  },
];

function authorityOf(route: RouteRecordRaw): string[] {
  const value = route.meta?.authority;
  return Array.isArray(value) ? (value as string[]) : [];
}

// 分组只负责菜单展示：子页面路径写成绝对路径，原有链接和书签继续有效。
export function groupCdnPages(
  all: RouteRecordRaw[],
  menuGroups: MenuGroup[],
): RouteRecordRaw[] {
  const used = new Set<string>();
  const result = menuGroups.map((group) => {
    const children = group.paths.map((path) => {
      const page = all.find((item) => item.path === path);
      if (!page)
        throw new Error(`CDN menu group refers to missing page ${path}`);
      if (used.has(path))
        throw new Error(`CDN page ${path} is in two menu groups`);
      used.add(path);
      return { ...page, path: `/cdn/${path}` } as RouteRecordRaw;
    });
    const authority = [
      'sys:platform_admin',
      ...new Set(children.flatMap((child) => authorityOf(child))),
    ];
    return {
      path: `/cdn-group/${group.name.replace('CdnGroup', '').toLowerCase()}`,
      name: group.name,
      component: BasicLayout,
      redirect: children[0]?.path,
      meta: {
        order: group.order,
        icon: group.icon,
        title: group.title,
        authority,
      },
      children,
    } as RouteRecordRaw;
  });
  const missing = all.filter((item) => !used.has(item.path));
  if (missing.length > 0)
    throw new Error(
      `CDN pages without a menu group: ${missing.map((item) => item.path).join(', ')}`,
    );
  return result;
}

const routes = groupCdnPages(pages, groups);
export { groups as cdnMenuGroups, pages as cdnPages };
export default routes;
