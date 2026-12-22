// 会话令牌存 localStorage：关掉标签页或应用后，在服务端一小时有效期内不用重新登录。
// Session tokens live in localStorage so closing the tab or app keeps the sign-in
// for as long as the server session lasts.
export function readSessionToken(key: string): string {
  return localStorage.getItem(key) || '';
}

export function writeSessionToken(key: string, token: string): void {
  localStorage.setItem(key, token);
}

// 只删本页持有的那一份：别的标签页重新登录写入的新令牌，不能被本页的旧会话清掉。
export function dropSessionToken(key: string, held: string): void {
  if (localStorage.getItem(key) === held) localStorage.removeItem(key);
}
