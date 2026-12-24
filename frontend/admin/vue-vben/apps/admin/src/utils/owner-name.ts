import { fetchCdnCustomers, fetchUserPackages } from '#/api';
import { PaginationQuery } from '#/transport/rest';
import { safeCdnRequestError } from '#/utils/request-error';

type Owned = { ownerName?: string; userId?: number | string };

// 这些列表只带客户编号，按当前页补上账号名；查不到或没有权限时仍显示编号。
// Lists only carry the customer number; the account name is added per page.
export async function withOwnerNames<T extends { items?: Owned[] }>(
  result: T,
): Promise<T> {
  const ids = [
    ...new Set((result.items ?? []).map((item) => String(item.userId ?? ''))),
  ].filter((id) => Number(id) > 0);
  if (ids.length === 0) return result;
  try {
    const customers = await fetchCdnCustomers(
      new PaginationQuery({
        paging: { page: 1, pageSize: ids.length },
        formValues: { userId__in: ids },
      }),
    );
    const names = new Map(
      (customers.items ?? []).map((item) => [
        String(item.userId),
        item.username,
      ]),
    );
    return {
      ...result,
      items: result.items?.map((item) => ({
        ...item,
        ownerName: names.get(String(item.userId ?? '')),
      })),
    };
  } catch (error) {
    console.error(safeCdnRequestError(error));
    return result;
  }
}

type Packaged = { packageName?: string; userPackageId?: number | string };

// 同样按当前页补上套餐名。 / Package names are added per page in the same way.
export async function withPackageNames<T extends { items?: Packaged[] }>(
  result: T,
): Promise<T> {
  const ids = [
    ...new Set(
      (result.items ?? []).map((item) => String(item.userPackageId ?? '')),
    ),
  ].filter((id) => Number(id) > 0);
  if (ids.length === 0) return result;
  try {
    const packages = await fetchUserPackages(
      new PaginationQuery({
        paging: { page: 1, pageSize: ids.length },
        formValues: { id__in: ids },
        // 默认按 created_at 排序，这个列表接口不接受。 / The default sort is refused here.
        orderBy: ['-id'],
      }),
    );
    const names = new Map(
      (packages.items ?? []).map((item) => [
        String(item.package?.id),
        item.package?.name,
      ]),
    );
    return {
      ...result,
      items: result.items?.map((item) => ({
        ...item,
        packageName: names.get(String(item.userPackageId ?? '')),
      })),
    };
  } catch (error) {
    console.error(safeCdnRequestError(error));
    return result;
  }
}

/** vxe column formatter: account name with the number behind it. */
export function ownerColumn({
  cellValue,
  row,
}: {
  cellValue: unknown;
  row: Owned;
}) {
  const id = String(cellValue ?? '');
  return row.ownerName ? `${row.ownerName} (#${id})` : id;
}
