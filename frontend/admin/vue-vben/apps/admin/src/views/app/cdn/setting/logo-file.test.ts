import { describe, expect, it } from 'vitest';

import { MAX_LOGO_BYTES, readLogo } from './logo-file';

describe('m7 logo upload', () => {
  it('reads a small raster image', async () => {
    const file = new File(['x'], 'logo.png', { type: 'image/png' });
    await expect(readLogo(file)).resolves.toBe('data:image/png;base64,eA==');
  });

  it('refuses SVG and oversized files', async () => {
    const svg = new File(['x'], 'logo.svg', { type: 'image/svg+xml' });
    const big = new File([new Uint8Array(MAX_LOGO_BYTES + 1)], 'logo.png', {
      type: 'image/png',
    });
    await expect(readLogo(svg)).rejects.toThrow();
    await expect(readLogo(big)).rejects.toThrow();
  });
});
