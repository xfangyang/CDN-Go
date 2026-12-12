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
    path: 'certificates',
    name: 'UserCertificates',
    meta: userPageMeta('my-certificates'),
    component: () => import('#/views/certificates/index.vue'),
  },
] satisfies RouteRecordRaw[];
