// 下拉选择用的数据来源：按名称或编号搜索。读取失败（例如没有查看权限）时
// 返回 undefined，表单退回手填编号。
// Option sources for searchable selects; undefined falls back to typing.
import {
  fetchCdnAreas,
  fetchCdnCustomers,
  fetchCdnGroups,
  fetchCdnNodes,
  fetchCdnSites,
  fetchFinanceOrders,
  fetchListUsers,
  fetchMarketingCatalog,
  fetchPackagePlans,
  fetchUserPackages,
} from '#/api';
import { PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

export type Option = { label: string; value: string };

const isNumber = (text: string) => /^[1-9]\d*$/.test(text);
const option = (name: unknown, id: unknown): Option => ({
  label: `${name ?? ''} (#${id})`,
  value: String(id),
});

// 关键词是数字时同时按编号查一次，这样既能输编号，也能找回已选项的名称。
async function search<T>(
  keyword: string,
  run: (filter: Record<string, unknown>) => Promise<T[]>,
  byName: string,
  byId: string,
  toOption: (row: T) => Option | undefined,
  scope: Record<string, unknown> = {},
): Promise<Option[] | undefined> {
  const text = keyword.trim();
  try {
    const [exact, named] = await Promise.all([
      isNumber(text) ? run({ ...scope, [byId]: text }) : [],
      run({ ...scope, [byName]: text || undefined }),
    ]);
    const found = new Map<string, Option>();
    for (const row of [...exact, ...named]) {
      const item = toOption(row);
      if (item) found.set(item.value, item);
    }
    return [...found.values()];
  } catch (error) {
    console.error(safeCdnRequestError(error));
    return undefined;
  }
}
async function itemsOf<T>(request: Promise<{ items?: T[] }>) {
  const result = await request;
  return result.items ?? [];
}
const page = (formValues: Record<string, unknown>, orderBy = ['-id']) =>
  new PaginationQuery({
    formValues,
    orderBy,
    paging: { page: 1, pageSize: 50 },
  });

/** 客户：值是用户编号。 */
export function fetchOwnerOptions(keyword = '') {
  return search(
    keyword,
    (filter) => itemsOf(fetchCdnCustomers(page(filter, ['-user_id']))),
    'username',
    'userId',
    (row) =>
      row.userId ? option(row.username || row.email, row.userId) : undefined,
  );
}

/** 某个客户名下的套餐；还没选客户时为空。 */
export async function fetchPackageOptions(
  userId: string,
  keyword = '',
): Promise<Option[] | undefined> {
  if (!isNumber(userId)) return [];
  return fetchUserPackageOptions(keyword, userId);
}

/** 已购套餐；不给客户时在全部客户里找。 */
export function fetchUserPackageOptions(keyword = '', userId?: string) {
  return search(
    keyword,
    async (filter) => {
      const items = await itemsOf(fetchUserPackages(page(filter)));
      return items.flatMap((item) => (item.package ? [item.package] : []));
    },
    'name',
    'id',
    (row) => (row.id ? option(row.name, row.id) : undefined),
    userId ? { userId } : {},
  );
}

export function fetchSiteOptions(keyword = '') {
  return search(
    keyword,
    (filter) => itemsOf(fetchCdnSites(page(filter))),
    'domain',
    'id',
    (row) => (row.id ? option(row.domains?.[0], row.id) : undefined),
  );
}

export function fetchNodeOptions(keyword = '') {
  return search(
    keyword,
    (filter) => itemsOf(fetchCdnNodes(page(filter))),
    'name',
    'id',
    (row) =>
      row.id ? option(`${row.name} · ${row.mainIp ?? ''}`, row.id) : undefined,
  );
}

export function fetchAreaOptions(keyword = '') {
  return search(
    keyword,
    (filter) => itemsOf(fetchCdnAreas(page(filter))),
    'name',
    'id',
    (row) => (row.id ? option(row.name, row.id) : undefined),
  );
}

export function fetchUserGroupOptions(keyword = '') {
  return search(
    keyword,
    (filter) => itemsOf(fetchCdnGroups(page(filter))),
    'name',
    'id',
    (row) => (row.id ? option(row.name, row.id) : undefined),
  );
}

export function fetchPlanOptions(keyword = '') {
  return search(
    keyword,
    (filter) => itemsOf(fetchPackagePlans(page(filter))),
    'name',
    'id',
    (row) => (row.id ? option(row.name, row.id) : undefined),
  );
}

export function fetchCouponOptions(keyword = '') {
  return search(
    keyword,
    async (filter): Promise<{ id?: string; name?: string }[]> => {
      const result = await fetchMarketingCatalog('coupons', page(filter));
      return result.items ?? [];
    },
    'name',
    'id',
    (row) => (row.id ? option(row.name, row.id) : undefined),
  );
}

/** 系统账号（含管理员），审计和登录策略里用。 */
export function fetchSystemUserOptions(keyword = '') {
  return search(
    keyword,
    (filter) => itemsOf(fetchListUsers(page(filter))),
    'username',
    'id',
    (row) => (row.id ? option(row.username, row.id) : undefined),
  );
}

export function fetchOrderOptions(keyword = '') {
  return search(
    keyword,
    async (filter) => {
      const items = await itemsOf(fetchFinanceOrders(page(filter)));
      return items.flatMap((item) => (item.order ? [item.order] : []));
    },
    'orderNo',
    'id',
    (row) => (row.id ? option(row.orderNo, row.id) : undefined),
  );
}
