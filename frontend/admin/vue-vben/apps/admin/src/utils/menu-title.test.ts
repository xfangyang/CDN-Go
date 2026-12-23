// 权限分组显示菜单标题，未知名称保持原样。
import { describe, expect, it, vi } from 'vitest';

import { loadMenuTitles, menuTitle, withMenuTitles } from './menu-title';

vi.mock('#/locales', () => ({
  $t: (key: string) => (key === 'menu.opm.moduleName' ? '组织人员' : key),
}));
vi.mock('#/api', () => ({
  PaginationQuery: vi.fn(),
  fetchListMenus: vi.fn().mockResolvedValue({
    items: [
      {
        meta: { title: 'menu.opm.moduleName' },
        name: 'OrganizationalPersonnelManagement',
      },
      { meta: { title: 'menu.not.translated' }, name: 'Unknown' },
    ],
  }),
}));

describe('menu titles for permission names', () => {
  it('shows the menu title and keeps other names', async () => {
    await loadMenuTitles();
    expect(menuTitle('OrganizationalPersonnelManagement')).toBe('组织人员');
    expect(menuTitle('Unknown')).toBe('Unknown');
    expect(menuTitle('自定义分组')).toBe('自定义分组');
    const source = [
      { children: [{ name: 'OrganizationalPersonnelManagement' }], name: '甲' },
    ];
    expect(withMenuTitles(source)[0]?.children?.[0]?.name).toBe('组织人员');
    // 原数据不改。 / The source rows stay untouched.
    expect(source[0]?.children[0]?.name).toBe(
      'OrganizationalPersonnelManagement',
    );
  });
});
