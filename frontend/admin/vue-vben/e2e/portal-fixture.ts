import type { Page } from '@playwright/test';
// M2-07 replaces the deleted presentation adapter with controlled real API contracts.
// These handlers exist only in tests. Tokens are visibly fake and never logged.
export async function controlledUserPortal(page: Page) {
  const account = {
    id: 1,
    nickname: '',
    roles: ['cdn_customer'],
    username: 'test-only-M207-user',
    userType: 'CUSTOMER',
  };
  await page.route('**/api/user/v1/refresh-token', (route) =>
    route.fulfill({
      json: { access_token: 'test-only-controlled-user-session' },
    }),
  );
  await page.route('**/api/user/v1/license-mode', (route) =>
    route.fulfill({ json: { mode: 'LICENSE_RUN_MODE_FULL', writable: true } }),
  );
  await page.route('**/api/user/v1/portal/navigation', (route) =>
    route.fulfill({
      json: {
        account,
        portal: 'user',
        items: [{ key: 'overview', path: '/', permission: 'cdn:portal:view' }],
      },
    }),
  );
  // M8-06: the overview's cards read their own figures; answer them so the fake
  // session is not treated as expired.
  await page.route('**/api/user/v1/overview/**', (route) =>
    route.fulfill({ json: {} }),
  );
  return { account, announcements: '0', messages: '0', unreadMessages: '0' };
}
