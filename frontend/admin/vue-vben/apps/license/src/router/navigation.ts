// M1-08: route metadata and visible navigation share one UI definition.
// Server-side permissions remain authoritative for every request.
export const sellerPages = [
  { path: 'overview', module: 'overview' },
  { path: 'customers', module: 'customer' },
  { path: 'templates', module: 'template' },
  { path: 'licenses', module: 'license' },
  { path: 'check-events', module: 'check_event' },
  { path: 'change-logs', module: 'change_log' },
  { path: 'permissions', module: 'permission' },
  { path: 'store-settings', module: 'store_setting' },
  { path: 'payment-wallets', module: 'payment_wallet' },
  { path: 'store-packages', module: 'store_package' },
  { path: 'store-accounts', module: 'store_account' },
  { path: 'orders', module: 'order' },
  { path: 'releases', module: 'release' },
];
export const storePages = [
  'orders',
  'licenses',
  'purchase',
  'downloads',
  'security',
];
export type Identity = 'seller' | 'store';

// Only known local pages are return targets. Never forward credentials, arbitrary
// query strings, another portal, an external URL or a nested login redirect.
export function afterLoginPath(identity: Identity, value: unknown) {
  const prefix = identity === 'seller' ? '/seller/' : '/account/';
  const fallback = `${prefix}${identity === 'seller' ? 'overview' : 'orders'}`;
  if (typeof value !== 'string' || !value.startsWith(prefix)) return fallback;
  const target = new URL(value, 'https://return.invalid');
  const pages =
    identity === 'seller' ? sellerPages.map((p) => p.path) : storePages;
  if (!pages.some((p) => target.pathname === `${prefix}${p}`)) return fallback;
  const license = target.searchParams.get('license');
  return target.pathname === '/account/purchase' &&
    license &&
    /^[1-9]\d*$/.test(license)
    ? `${target.pathname}?license=${license}`
    : target.pathname;
}
