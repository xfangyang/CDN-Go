// 用户端不按归属筛选：和管理端共用的页面里，这些下拉只在管理端渲染。
// Shared pages only render these selects on the administrator portal.
type Option = { label: string; value: string };
const none = async (): Promise<Option[] | undefined> => undefined;

export const fetchAreaOptions = none;
export const fetchOwnerOptions = none;
export const fetchPackageOptions: (
  userId: string,
  keyword?: string,
) => Promise<Option[] | undefined> = none;
