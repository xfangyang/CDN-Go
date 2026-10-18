// Reuse GoWind's password transport encoding; HTTPS still provides transport security.
export async function encryptPassword(password: string): Promise<string> {
  const raw = new TextEncoder().encode(import.meta.env.VITE_AES_KEY || '');
  if (raw.length !== 16) throw new Error('VITE_AES_KEY must contain 16 bytes');
  const key = await crypto.subtle.importKey('raw', raw, 'AES-CBC', false, [
    'encrypt',
  ]);
  const encoded = await crypto.subtle.encrypt(
    { name: 'AES-CBC', iv: raw },
    key,
    new TextEncoder().encode(password),
  );
  return btoa(String.fromCodePoint(...new Uint8Array(encoded)));
}
