import type { RouteRecordRaw } from 'vue-router';

import { userPageMeta } from '../../catalog';

// M6-slice S7: the customer's websites and certificates.
export default [
  {
    path: 'sites',
    name: 'UserSites',
    meta: userPageMeta('my-sites'),
    component: () => import('#/views/sites/index.vue'),
  },
  {
    path: 'streams',
    name: 'UserStreams',
    meta: userPageMeta('my-streams'),
    component: () => import('#/views/streams/index.vue'),
  },
  {
    path: 'cc',
    name: 'UserCc',
    meta: userPageMeta('my-cc'),
    component: () => import('#/views/cc/index.vue'),
  },
  {
    path: 'waf',
    name: 'UserWaf',
    meta: userPageMeta('my-waf'),
    component: () => import('#/views/waf/index.vue'),
  },
  {
    path: 'acl',
    name: 'UserAcl',
    meta: userPageMeta('my-acl'),
    component: () => import('#/views/acl/index.vue'),
  },
  {
    path: 'certificates',
    name: 'UserCertificates',
    meta: userPageMeta('my-certificates'),
    component: () => import('#/views/certificates/index.vue'),
  },
  {
    path: 'dns-apis',
    name: 'UserDNSAPIs',
    meta: userPageMeta('my-dns-apis'),
    component: () => import('#/views/dns-apis/index.vue'),
  },
  {
    path: 'cache-tasks',
    name: 'UserCacheTasks',
    meta: userPageMeta('my-cache-tasks'),
    component: () => import('#/views/cache-tasks/index.vue'),
  },
  {
    path: 'bans',
    name: 'UserBans',
    meta: userPageMeta('my-bans'),
    component: () => import('#/views/bans/index.vue'),
  },
] satisfies RouteRecordRaw[];
