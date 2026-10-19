import type { cdnservicev1_CdnSystemTask as CdnSystemTask } from '@cdn/api/cdn/admin';

import type { PaginationQuery } from '#/transport/rest';

import { useMutation } from '@tanstack/vue-query';

import { cdnApiClient } from '#/api/cdn-client';

export type { CdnSystemTask };
export function fetchSystemTasks(query: PaginationQuery) {
  return cdnApiClient.cdnSystemTaskService.List(query.toRawParams());
}
export function fetchSystemTask(id: string) {
  return cdnApiClient.cdnSystemTaskService.Get({ id });
}
export function useCancelSystemTask() {
  return useMutation({
    mutationFn: (row: CdnSystemTask) =>
      cdnApiClient.cdnSystemTaskService.Cancel({
        id: row.id,
        revision: row.revision,
      }),
  });
}
export function taskCanCancel(row: CdnSystemTask) {
  return (
    ['PENDING', 'RETRY', 'RUNNING'].includes(row.status || '') &&
    !row.cancelRequestedAt
  );
}
