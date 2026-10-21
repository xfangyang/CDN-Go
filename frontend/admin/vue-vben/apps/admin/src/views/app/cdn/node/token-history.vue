<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnInstallToken } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchCdnInstallTokens, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const error = ref('');
const gridOptions: VxeGridProps<CdnInstallToken> = {
  height: 450,
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }) => {
        error.value = '';
        try {
          return await fetchCdnInstallTokens(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              orderBy: ['-id'],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('nodes.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), width: 120 },
    { field: 'areaId', title: $t('nodes.areaId'), width: 100 },
    { field: 'releaseVersion', title: $t('nodes.release'), minWidth: 200 },
    {
      field: 'expiresAt',
      title: $t('nodes.expires'),
      formatter: 'formatDateTime',
      width: 180,
    },
    { field: 'consumedNodeId', title: $t('nodes.consumedNode'), width: 140 },
  ],
};
const [Grid, grid] = useVbenVxeGrid({ gridOptions });
const [Drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    if (open) void grid.reload();
  },
});
</script>
<template>
  <Drawer class="w-[850px]" :title="$t('nodes.history')">
    <a-alert type="info" :message="$t('nodes.noTokenEcho')" />
    <a-alert v-if="error" type="error" :message="error">
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid data-testid="install-token-history" />
  </Drawer>
</template>
