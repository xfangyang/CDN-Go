/**
 * 续期会立即作废旧的访问令牌，所以一个页面换到新令牌后要告诉同一站点的其他页面。
 * 只走 BroadcastChannel，不落盘。
 *
 * Renewing revokes the previous access token at once, so the tab that renewed
 * hands the new one to the other tabs of this origin. In memory only.
 */
export function createTokenSync<T>(name: string, onToken: (value: T) => void) {
  const channel =
    typeof BroadcastChannel === 'function' ? new BroadcastChannel(name) : null;
  channel?.addEventListener('message', (event) => onToken(event.data as T));
  return {
    close: () => channel?.close(),
    publish: (value: T) => channel?.postMessage(value),
  };
}
