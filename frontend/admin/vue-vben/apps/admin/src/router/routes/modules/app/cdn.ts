import type { RouteRecordRaw } from 'vue-router';

import { BasicLayout } from '#/layouts';
import { $t } from '#/locales';

const routes: RouteRecordRaw[] = [
  {
    path: '/cdn',
    name: 'CdnSystem',
    component: BasicLayout,
    redirect: '/cdn/customers',
    meta: {
      order: 2015,
      icon: 'lucide:users',
      title: $t('cdn.title'),
      authority: [
        'sys:platform_admin',
        'cdn:customer:view',
        'cdn:area:view',
        'cdn:site:view',
        'cdn:certificate:view',
        'cdn:cache-task:view',
        'cdn:ban:view',
        'cdn:dns:view',
        'cdn:line:view',
        'cdn:l2:view',
        'cdn:package:view',
        'cdn:user-package:view',
        'cdn:finance:view',
        'cdn:node:view',
        'cdn:monitor:view',
        'cdn:user-group:view',
        'cdn:settings:manage',
        'cdn:config:view',
        'cdn:announcement:view',
        'cdn:message:view',
        'cdn:notification:view',
        'cdn:task:view',
        'cdn:license:view',
      ],
    },
    children: [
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
        component: () =>
          import('#/views/app/cdn/monitor/switch-logs/index.vue'),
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
        component: () =>
          import('#/views/app/cdn/config/resource-limits/index.vue'),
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
    ],
  },
];
export default routes;
