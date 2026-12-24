// 下拉选择用的数据来源：按名称或编号搜索客户、授权模板和授权。读取失败（例如
// 没有查看权限）时返回 undefined，表单退回手填编号。
// Option sources for searchable selects; undefined falls back to typing.
import { PaginationQuery } from '#/transport/rest/pagination';

import { fetchResource } from './resources';

export type Option = { label: string; value: string };
type Row = {
  customerId?: string;
  enabled?: boolean;
  id?: string;
  name?: string;
};

const isNumber = (text: string) => /^[1-9]\d*$/.test(text);

async function rows(
  resource: string,
  formValues: Record<string, unknown>,
): Promise<Row[]> {
  const result = await fetchResource(
    resource,
    new PaginationQuery({
      formValues,
      orderBy: ['-id'],
      paging: { page: 1, pageSize: 50 },
    }),
  );
  return (result.items ?? []) as Row[];
}

// 关键词是数字时同时按编号查一次，这样既能输编号，也能找回已选项的名称。
async function byNameOrId(
  resource: string,
  keyword: string,
  scope: Record<string, unknown> = {},
) {
  const text = keyword.trim();
  const [exact, named] = await Promise.all([
    isNumber(text) ? rows(resource, { id: text }) : [],
    rows(resource, { ...scope, name: text || undefined }),
  ]);
  const found = new Map<string, Row>();
  for (const row of [...exact, ...named]) {
    if (row.id) found.set(String(row.id), row);
  }
  return [...found.values()];
}
const named = (row: Row): Option => ({
  label: `${row.name ?? ''} (#${row.id})`,
  value: String(row.id),
});

const toOptions = (list: Row[]) => list.map((row) => named(row));

async function read(load: () => Promise<Option[]>) {
  try {
    return await load();
  } catch (error) {
    console.warn('[SellerOptions]', error);
    return undefined;
  }
}

export function fetchCustomerOptions(keyword = '') {
  return read(async () => toOptions(await byNameOrId('customers', keyword)));
}

/** 只列启用中的模板；按编号仍能找到已停用的。 */
export function fetchTemplateOptions(keyword = '') {
  return read(async () =>
    toOptions(await byNameOrId('templates', keyword, { enabled: true })),
  );
}

async function customerNames(ids: string[]) {
  if (ids.length === 0) return new Map<string, string>();
  try {
    const list = await rows('customers', { id__in: ids });
    return new Map(list.map((row) => [String(row.id), row.name ?? '']));
  } catch (error) {
    // 没有客户查看权限时只显示编号。
    console.warn('[SellerOptions]', error);
    return new Map<string, string>();
  }
}

/** 授权没有名称：按授权编号或客户名查找，显示「#编号 · 客户名」。 */
export function fetchLicenseOptions(keyword = '') {
  return read(async () => {
    const text = keyword.trim();
    let list: Row[];
    if (text) {
      const exact = isNumber(text) ? await rows('licenses', { id: text }) : [];
      const customers = isNumber(text)
        ? []
        : await rows('customers', { name: text });
      const owned =
        customers.length === 0
          ? []
          : await rows('licenses', {
              customerId__in: customers.map((row) => String(row.id)),
            });
      list = [...exact, ...owned];
    } else {
      list = await rows('licenses', {});
    }
    const names = await customerNames(
      [...new Set(list.map((row) => String(row.customerId ?? '')))].filter(
        Boolean,
      ),
    );
    return list.map((row) => ({
      label: [`#${row.id}`, names.get(String(row.customerId))]
        .filter(Boolean)
        .join(' · '),
      value: String(row.id),
    }));
  });
}
