// 同步权限时，权限分组和部分权限点直接用菜单的内部名称（英文）。显示时换成
// 菜单标题；只改显示，不改库里的数据，人工起的名称保持原样。
// Synced permission groups carry the menu's internal name; show its title instead.
import { fetchListMenus, PaginationQuery } from '#/api';
import { $t } from '#/locales';

type MenuLike = {
  children?: MenuLike[];
  meta?: { title?: string };
  name?: string;
};

export function menuTitleMap(menus: MenuLike[]): Record<string, string> {
  const titles: Record<string, string> = {};
  const walk = (items: MenuLike[]) => {
    for (const item of items) {
      const key = item.meta?.title;
      if (item.name && key) {
        const title = $t(key);
        if (title !== key) titles[item.name] = title;
      }
      walk(item.children ?? []);
    }
  };
  walk(menus);
  return titles;
}

let titles: Record<string, string> = {};

/** 读取失败（例如没有菜单查看权限）时保持原名。 / Keeps the raw names on failure. */
export async function loadMenuTitles() {
  try {
    const result = await fetchListMenus(
      new PaginationQuery({ orderBy: ['id'] }),
    );
    titles = menuTitleMap((result.items ?? []) as MenuLike[]);
  } catch (error) {
    console.error('[MenuTitles]', error);
  }
}

export const menuTitle = (name?: null | string) =>
  name ? (titles[name] ?? name) : '';

type Named = { children?: Named[]; name?: string };

/** 返回改过显示名称的副本。 / Copies with display names. */
export function withMenuTitles<T extends Named>(items: T[]): T[] {
  return items.map((item) => ({
    ...item,
    name: menuTitle(item.name),
    ...(item.children ? { children: withMenuTitles(item.children) } : {}),
  }));
}
