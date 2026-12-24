import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useSellerAuth } from '#/stores/seller-auth';
import { useStoreAuth } from '#/stores/store-auth';

import {
  exchangeDownloadToken,
  fetchReleaseFile,
  installCommand,
  uploadRelease,
} from './releases';

describe('m1-07 release transport and install command', () => {
  beforeEach(() => {
    localStorage.clear();
    setActivePinia(createPinia());
    vi.stubGlobal('fetch', vi.fn());
  });
  afterEach(() => vi.unstubAllGlobals());
  it.each([401, 503])(
    'm1-08 upload HTTP %s clears only a matching expired seller session',
    async (status) => {
      const seller = useSellerAuth();
      seller.setToken('TEST ONLY upload session');
      useStoreAuth().setToken('TEST ONLY independent store');
      vi.mocked(fetch).mockResolvedValue(
        new Response('{"reason":"TEST_ONLY_UPLOAD_FAILURE"}', { status }),
      );
      await expect(uploadRelease('TEST ONLY manifest', [])).rejects.toThrow(
        'TEST_ONLY_UPLOAD_FAILURE',
      );
      expect(!!seller.token).toBe(status !== 401);
      expect(!!useStoreAuth().token).toBe(true);
    },
  );
  it('uploads FormData with seller header and leaves content type to the browser', async () => {
    useSellerAuth().token = 'TEST-ONLY-SELLER-SESSION';
    vi.mocked(fetch).mockResolvedValue(
      new Response(JSON.stringify({ id: '9007199254740993' }), { status: 200 }),
    );
    const result = await uploadRelease('TEST ONLY signed manifest', [
      new File(['TEST ONLY'], 'test-only.tar.gz'),
    ]);
    expect(result.id).toBe('9007199254740993');
    const options = vi.mocked(fetch).mock.calls[0]?.[1];
    expect(options?.body).toBeInstanceOf(FormData);
    expect(options?.headers).toEqual({
      Authorization: 'Bearer TEST-ONLY-SELLER-SESSION',
    });
    expect(options?.credentials).toBe('omit');
  });
  it('exchanges through POST and never attaches a regular session to file downloads', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(
      new Response(JSON.stringify({ token: 'TEST-ONLY-DOWNLOAD' }), {
        status: 200,
      }),
    );
    await exchangeDownloadToken('1', 'TESTONLYM107DOWNLOAD0001');
    const [path, options] = vi.mocked(fetch).mock.calls[0] || [];
    expect(path).toBe('/license/client/v1/download-token');
    expect(options?.method).toBe('POST');
    expect(options?.headers).toEqual({ 'Content-Type': 'application/json' });
    vi.mocked(fetch).mockResolvedValueOnce(
      new Response('TEST ONLY FILE', { status: 200 }),
    );
    await fetchReleaseFile('1', 'test-only.tar.gz', 'TEST-ONLY-DOWNLOAD');
    const [fileURL, downloadOptions] = vi.mocked(fetch).mock.calls[1] || [];
    expect(fileURL).not.toContain('TEST-ONLY-DOWNLOAD');
    expect(downloadOptions?.headers).toEqual({
      Authorization: 'Bearer TEST-ONLY-DOWNLOAD',
    });
    expect(downloadOptions?.credentials).toBe('omit');
  });
  it('copies a pinned HTTPS script with checksum and no sensitive arguments', () => {
    const release = {
      channel: 'trial',
      id: '9007199254740993',
      minimumUpgradeVersion: '0.0.0',
      publishedAt: '2026-10-16T00:00:00Z',
      signedManifest: 'TEST ONLY manifest',
      signingKeyId: 'TEST ONLY key id',
      version: '0.0.0-test-only',
      files: [
        { name: 'install-master.sh', sha256: 'a'.repeat(64), size: '32' },
      ],
    };
    const command = installCommand('https://test-only.invalid', release);
    expect(command).toContain('/9007199254740993/files/install-master.sh');
    expect(command).toContain('sha256sum -c -');
    // M9-01: the installer gets the center and release; the customer fills in the rest.
    expect(command).toContain(
      "--license-url 'https://test-only.invalid' --release-id '9007199254740993'",
    );
    expect(command).toContain(
      '--master-ip SERVER_IP --admin-domain ADMIN_DOMAIN --user-domain USER_DOMAIN',
    );
    expect(command).not.toMatch(/Authorization|activation-code|token/);
    expect(() => installCommand('http://test-only.invalid', release)).toThrow();
    expect(() =>
      installCommand('https://test-only.invalid', {
        ...release,
        version: "'; exit 1",
      }),
    ).toThrow();
    expect(() =>
      installCommand('https://test-only.invalid', { ...release, id: '../1' }),
    ).toThrow();
  });
});
