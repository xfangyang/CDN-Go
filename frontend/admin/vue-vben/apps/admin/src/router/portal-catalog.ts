import type { RouteRecordRaw } from 'vue-router';
// M2-07: backend menu payloads select reviewed local routes, never supply executable components.
export function adminPortalRoutes(
  routes: RouteRecordRaw[],
  codes: string[],
  selected?: Set<string>,
): RouteRecordRaw[] {
  return routes.flatMap((route) => {
    const authority = route.meta?.authority;
    const ownAccess =
      !Array.isArray(authority) ||
      authority.length === 0 ||
      authority.some(
        (code) => typeof code === 'string' && codes.includes(code),
      );
    const children = route.children
      ? adminPortalRoutes(route.children, codes, selected)
      : undefined;
    if (!ownAccess || (route.children && children?.length === 0)) return [];
    if (
      !route.children &&
      selected &&
      !selected.has(String(route.name)) &&
      !route.meta?.hideInMenu
    )
      return [];
    let redirect = route.redirect;
    if (children?.length && typeof redirect === 'string') {
      const paths = children.map((child) =>
        child.path.startsWith('/')
          ? child.path
          : `${route.path.replace(/\/$/, '')}/${child.path}`,
      );
      if (!paths.includes(redirect)) redirect = paths[0];
    }
    return [
      {
        ...route,
        redirect,
        ...(children ? { children } : {}),
      } as RouteRecordRaw,
    ];
  });
}
export function backendMenuNames(
  items: { children?: unknown; name?: unknown }[],
): Set<string> {
  const names = new Set<string>();
  for (const item of items) {
    if (typeof item.name === 'string') names.add(item.name);
    if (Array.isArray(item.children))
      for (const name of backendMenuNames(item.children)) names.add(name);
  }
  return names;
}
