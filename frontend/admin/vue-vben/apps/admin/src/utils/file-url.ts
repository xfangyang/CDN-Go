/** Resolve signed file paths against the API origin when Vite runs separately. */
export function resolveFileUrl(
  value: string,
  apiBaseUrl: string = import.meta.env.VITE_GLOB_API_URL,
): string {
  const base = new URL(apiBaseUrl || '/', window.location.origin);
  return new URL(value, base).href;
}
