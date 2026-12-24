import type { licenseservicev1_Release as Release } from '@cdn/api/license';
import type { ClientTransport } from '@cdn/api/license/client';

import { createApiClient } from '@cdn/api/license/client';

import { useSellerAuth } from '#/stores/seller-auth';
import { PaginationQuery } from '#/transport/rest/pagination';

import { apiClient } from '../client';
import { storeClient } from '../store-client';

export type { Release };
export function fetchReleases(seller: boolean, query: PaginationQuery) {
  return seller
    ? apiClient.releaseService.List(query.toRawParams())
    : storeClient.downloadService.List(query.toRawParams());
}
async function responseJSON(response: Response) {
  const body = await response.json();
  if (!response.ok) throw new Error(body.reason || `HTTP_${response.status}`);
  return body;
}
const openTransport: ClientTransport = {
  async unary(path, method, body) {
    return responseJSON(
      await fetch(path, {
        method,
        body,
        headers: { 'Content-Type': 'application/json' },
        cache: 'no-store',
        credentials: 'omit',
      }),
    );
  },
  serverStream() {
    throw new Error('Streaming unavailable');
  },
  duplexStream() {
    throw new Error('Streaming unavailable');
  },
};
const downloads = createApiClient(openTransport);
export function exchangeDownloadToken(
  releaseId: string,
  activationCode: string,
) {
  return downloads.downloadService.Token({ releaseId, activationCode });
}
export async function uploadRelease(
  manifest: string,
  files: File[],
): Promise<Release> {
  const body = new FormData();
  body.append('manifest', manifest);
  for (const file of files) body.append('files', file, file.name);
  const store = useSellerAuth();
  const token = store.token;
  const response = await fetch('/license/admin/v1/releases/upload', {
    method: 'POST',
    body,
    credentials: 'omit',
    cache: 'no-store',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (response.status === 401 && store.token === token) store.clear();
  return responseJSON(response);
}
export function releaseFileURL(id: string, name: string) {
  if (!/^[1-9]\d*$/.test(id) || !/^\w[\w.+-]{0,127}$/.test(name))
    throw new Error('INVALID_REQUEST');
  return `/license/download/v1/releases/${id}/files/${name}`;
}
export async function fetchReleaseFile(
  id: string,
  name: string,
  token: string,
) {
  const response = await fetch(releaseFileURL(id, name), {
    cache: 'no-store',
    credentials: 'omit',
    headers: token ? { Authorization: `Bearer ${token}` } : {},
  });
  if (!response.ok) {
    await responseJSON(response);
    throw new Error('DOWNLOAD_FAILED');
  }
  return response.blob();
}
export function saveReleaseFile(blob: Blob, name: string) {
  const href = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = href;
  link.download = name;
  link.click();
  // Give the browser time to claim the object URL; never persist authorization in a URL.
  setTimeout(() => URL.revokeObjectURL(href), 60_000);
}
export function installCommand(origin: string, release: Release) {
  const url = new URL(origin);
  const script = release.files?.find((f) => f.name === 'install-master.sh');
  if (
    url.protocol !== 'https:' ||
    url.username ||
    url.password ||
    !release.id ||
    !script?.sha256 ||
    !/^[a-f\d]{64}$/.test(script.sha256) ||
    !release.version ||
    !/^\w[\w.+-]{0,127}$/.test(release.version)
  )
    throw new Error('INVALID_REQUEST');
  const path = releaseFileURL(release.id, 'install-master.sh');
  return `curl --fail --show-error --proto '=https' --tlsv1.2 '${url.origin}${path}' -o install-master.sh && printf '%s  %s\\n' '${script.sha256}' 'install-master.sh' | sha256sum -c - && bash install-master.sh --ver '${release.version}' --license-url '${url.origin}' --release-id '${release.id}' --master-ip SERVER_IP --admin-domain ADMIN_DOMAIN --user-domain USER_DOMAIN`;
}
