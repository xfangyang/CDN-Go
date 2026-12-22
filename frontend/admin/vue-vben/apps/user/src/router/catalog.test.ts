import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { expect, it } from 'vitest';

import { userMenus, userPageCatalog, userPageMeta } from './catalog';

it('m2-07 R-AUTH-08 accepts only exact registered user portal pages and permission points', () => {
  const items = userPageCatalog.map((item) => ({ ...item }));
  expect(userMenus(items, 'user')).toHaveLength(26);
  expect(userMenus(items, 'admin')).toEqual([]);
  expect(
    userMenus(
      [
        {
          key: 'profile',
          path: '/admin/users',
          permission: 'cdn:account:view',
        },
      ],
      'user',
    ),
  ).toEqual([]);
  expect(
    userMenus(
      [
        {
          key: 'profile',
          path: '/account/profile',
          permission: 'sys:platform_admin',
        },
      ],
      'user',
    ),
  ).toEqual([]);
  expect(
    userMenus(
      [
        {
          key: 'profile',
          path: '/account/profile',
          permission: 'cdn:account:*',
        },
      ],
      'user',
    ),
  ).toEqual([]);
  expect(userPageMeta('messages')).toMatchObject({
    requiresAuth: true,
    portal: 'user',
    permission: 'cdn:my-message:view',
  });
  expect(() => userPageMeta('sites')).toThrow('UNKNOWN_USER_PAGE');
});

it('m5-09 lists package usage for the exact own-package read grant', () => {
  const usage = {
    key: 'package-usage',
    path: '/packages/usage',
    permission: 'cdn:my-user-package:view',
  };
  expect(userMenus([usage], 'user')).toEqual([
    { ...usage, group: 'package', title: 'packageUsage.usageTitle' },
  ]);
  expect(
    userMenus([{ ...usage, permission: 'cdn:user-package:view' }], 'user'),
  ).toEqual([]);
  expect(userPageMeta('package-usage')).toEqual({
    permission: usage.permission,
    portal: 'user',
    requiresAuth: true,
    title: 'packageUsage.usageTitle',
  });
});

it('m6-08 lists the purge/preload page for its own view grant', () => {
  expect(userPageMeta('my-cache-tasks')).toMatchObject({
    permission: 'cdn:my-cache-task:view',
  });
});

it('m7-07 lists the block log page for its own view grant', () => {
  expect(userPageMeta('my-bans')).toMatchObject({
    permission: 'cdn:my-ban:view',
  });
});

it('m6-slice S7 lists site and certificate pages for their own view grants', () => {
  expect(userPageMeta('my-sites')).toMatchObject({
    permission: 'cdn:my-site:view',
  });
  expect(userPageMeta('my-certificates')).toMatchObject({
    permission: 'cdn:my-certificate:view',
  });
  expect(
    userMenus(
      [{ key: 'my-sites', path: '/sites', permission: 'cdn:my-site:manage' }],
      'user',
    ),
  ).toEqual([]);
});

it('m6-06 lists the DNS API page under the certificate view grant', () => {
  expect(userPageMeta('my-dns-apis')).toMatchObject({
    permission: 'cdn:my-certificate:view',
    title: 'dnsApi.title',
  });
});

it('m7-09 lists the WAF rule library page for its own view grant', () => {
  expect(userPageMeta('my-waf')).toMatchObject({
    permission: 'cdn:my-waf:view',
  });
});

// Section C: the user menu is grouped; each page sits in exactly one known group.
it('groups every user page into a known menu group', async () => {
  const { userMenuGroups, userPageCatalog } = await import('./catalog');
  for (const page of userPageCatalog)
    expect(userMenuGroups as readonly string[]).toContain(page.group);
  for (const group of userMenuGroups)
    expect(userPageCatalog.some((page) => page.group === group)).toBe(true);
});

// A catalog entry without a registered route shows up in the menu and opens "page not found".
it('registers every route module in the router', () => {
  const here = dirname(fileURLToPath(import.meta.url));
  const router = readFileSync(join(here, 'index.ts'), 'utf8');
  for (const file of readdirSync(join(here, 'routes/modules'))) {
    const name = file.replace(/\.ts$/, '');
    const imported = new RegExp(
      `import (\\w+) from '\\./routes/modules/${name}';`,
    ).exec(router);
    expect(imported, file).not.toBeNull();
    expect(router, file).toContain(`...${imported?.[1]},`);
  }
});
