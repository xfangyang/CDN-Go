import type { RouteRecordRaw } from 'vue-router';

import { createMemoryHistory, createRouter } from 'vue-router';

import { generateMenus } from '@vben/utils';

import { describe, expect, it, vi } from 'vitest';

import routes from './routes/modules/dashboard';

vi.mock('#/layouts', () => ({ BasicLayout: {} }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));

describe('overview menu (M7)', () => {
  it('is a single top-level item that opens the overview page', async () => {
    const list = routes as RouteRecordRaw[];
    const router = createRouter({
      history: createMemoryHistory(),
      routes: list,
    });
    const menus = await generateMenus(list, router);
    expect(menus).toHaveLength(1);
    expect(menus[0]?.path).toBe('/analytics');
    expect(menus[0]?.children).toEqual([]);
  });
});
