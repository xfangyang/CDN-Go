/**
 * 同一站点的所有标签页轮流执行 task。刷新令牌用一次就作废，两个页面同时续期会把
 * 其中一个踢回登录页。没有 Web Locks（非 HTTPS、旧浏览器）时直接执行。
 *
 * Runs task while holding a lock shared by every tab of this origin: refresh
 * tokens are single use, so two pages renewing at once signs one of them out.
 */
export function withTabLock<T>(
  name: string,
  task: () => Promise<T>,
): Promise<T> {
  const locks = globalThis.navigator?.locks;
  return locks ? (locks.request(name, task) as Promise<T>) : task();
}
