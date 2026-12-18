import { describe, expect, it } from 'vitest';

import routes, {
  cdnMenuGroups,
  cdnPages,
  groupCdnPages,
} from './routes/modules/app/cdn';

// Section C: the admin menu is grouped by business, every page keeps its /cdn/... address.
describe('section C admin menu groups', () => {
  it('puts every CDN page in exactly one group and keeps the old URL', () => {
    const flat = routes.flatMap((group) => group.children ?? []);
    expect(flat.map((page) => page.path).sort()).toEqual(
      cdnPages.map((page) => `/cdn/${page.path}`).sort(),
    );
    expect(routes.length).toBe(cdnMenuGroups.length);
    expect(new Set(routes.map((group) => group.name)).size).toBe(routes.length);
  });

  it('refuses a page without a group or in two groups', () => {
    const page = { path: 'extra', name: 'Extra', meta: {} } as never;
    expect(() => groupCdnPages([...cdnPages, page], cdnMenuGroups)).toThrow(
      /without a menu group/,
    );
    expect(() =>
      groupCdnPages(cdnPages, [
        ...cdnMenuGroups,
        {
          ...(cdnMenuGroups[0] as (typeof cdnMenuGroups)[number]),
          name: 'Dup',
        },
      ]),
    ).toThrow(/two menu groups/);
  });

  it('a group is visible only with a permission of one of its pages', () => {
    for (const group of routes) {
      const authority = group.meta?.authority as string[];
      expect(authority).toContain('sys:platform_admin');
      for (const child of group.children ?? [])
        for (const code of (child.meta?.authority as string[]) ?? [])
          expect(authority).toContain(code);
    }
  });
});
