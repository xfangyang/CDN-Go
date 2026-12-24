// 与后端上限对应：data URL 不超过 200000 字符。/ Matches the server's data URL limit.
export const MAX_LOGO_BYTES = 140 * 1024;
const LOGO_TYPES = new Set(['image/jpeg', 'image/png', 'image/webp']);

export function readLogo(file: File): Promise<string> {
  if (!LOGO_TYPES.has(file.type) || file.size > MAX_LOGO_BYTES) {
    return Promise.reject(new Error('unsupported logo file'));
  }
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.addEventListener('load', () => resolve(String(reader.result)));
    reader.addEventListener('error', () => reject(reader.error));
    reader.readAsDataURL(file);
  });
}
