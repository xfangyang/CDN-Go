const reloadedAt = 'cdn:stale-assets-reload';

/**
 * 升级后仍开着的旧页面找不到旧版本的分包文件，点菜单没有反应：刷新一次拿新版本。
 * 一分钟内不重复刷新，文件真的缺失时不会死循环。
 *
 * A page left open across an upgrade cannot load the old chunks: reload once to
 * get the new build, and not again within a minute if the file really is gone.
 */
export function reloadOnStaleAssets(reload = () => location.reload()): void {
  window.addEventListener('vite:preloadError', (event) => {
    const last = Number(sessionStorage.getItem(reloadedAt) || 0);
    if (Date.now() - last < 60_000) return;
    sessionStorage.setItem(reloadedAt, String(Date.now()));
    event.preventDefault();
    reload();
  });
}
