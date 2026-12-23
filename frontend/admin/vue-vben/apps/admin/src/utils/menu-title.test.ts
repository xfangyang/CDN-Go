// 权限分组显示菜单标题，未知名称保持原样。
import { describe, expect, it, vi } from 'vitest';

import { loadMenuTitles, menuTitle, withMenuTitles } from './menu-title';

vi.mock('#/locales', () => ({
  $t: (key: string, args?: { action: string; resource: string }) =>
    args
      ? `${args.action}${args.resource}`
      : ({
          'menu.opm.moduleName': '组织人员',
          'page.permissionCode.action.edit': '编辑',
          'page.permissionCode.resource.org-unit': '组织架构',
        }[key] ?? key),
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

  it('names points that were generated from an API code', () => {
    expect(menuTitle('OrgUnitEdit', 'org-unit:edit')).toBe('编辑组织架构');
    // 人工起的名称保持原样。 / Hand-written names stay.
    expect(menuTitle('修改部门', 'org-unit:edit')).toBe('修改部门');
    expect(menuTitle('ThingEdit', 'thing:edit')).toBe('ThingEdit');
  });
});
