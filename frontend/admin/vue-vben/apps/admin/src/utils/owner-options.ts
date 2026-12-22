import { fetchCdnCustomers, fetchUserPackages } from '#/api';
import { PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

export type Option = { label: string; value: string };

// 表单里按账号名选用户、按套餐名选套餐。读取失败（例如没有查看权限）时返回
// undefined，表单退回手填编号。
// Forms pick owners and packages by name; undefined falls back to typing the number.
export async function fetchOwnerOptions(
  keyword = '',
): Promise<Option[] | undefined> {
  try {
    const result = await fetchCdnCustomers(
      new PaginationQuery({
        formValues: { username: keyword.trim() || undefined },
        orderBy: ['-id'],
        paging: { page: 1, pageSize: 50 },
      }),
    );
    return (result.items ?? []).map((item) => ({
      label: `${item.username} (#${item.userId})`,
      value: String(item.userId ?? ''),
    }));
  } catch (error) {
    console.error(safeCdnRequestError(error));
    return undefined;
  }
}

export async function fetchPackageOptions(
  userId: string,
): Promise<Option[] | undefined> {
  if (!/^[1-9]\d*$/.test(userId)) return [];
  try {
    const result = await fetchUserPackages(
      new PaginationQuery({
        formValues: { userId },
        orderBy: ['-id'],
        paging: { page: 1, pageSize: 100 },
      }),
    );
    return (result.items ?? []).flatMap((item) =>
      item.package?.id
        ? [
            {
              label: `${item.package.name} (#${item.package.id})`,
              value: String(item.package.id),
            },
          ]
        : [],
    );
  } catch (error) {
    console.error(safeCdnRequestError(error));
    return undefined;
  }
}
