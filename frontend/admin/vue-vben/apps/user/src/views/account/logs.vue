<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { AccountLog } from '#/api';

import { onBeforeUnmount, ref } from 'vue';

import { Page } from '@vben/common-ui';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { fetchAccountLogs, PaginationQuery } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

import { formatLogValue } from './log-format';

const auth = useUserAuth();
const error = ref('');
const kind = ref('login');
let active = true;
onBeforeUnmount(() => {
  active = false;
});
const options: VxeGridProps<AccountLog> = {
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        const version = auth.sessionVersion;
        try {
          const result = await fetchAccountLogs(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['-id'],
            }),
            kind.value === 'login',
          );
          if (!active || version !== auth.sessionVersion)
            throw new Error('SESSION_CHANGED');
          return result;
        } catch (error_) {
          console.error(error_);
          if (active && version === auth.sessionVersion)
            error.value = $t('system.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    ...(
      [
        ['id', 70],
        ['action', 100],
        ['resourceType', 100],
        ['resourceId', 90],
        ['ipAddress', 140],
        ['success', 70],
        ['reason', 130],
        ['mfaStatus', 100],
      ] as const
    ).map(([field, minWidth]) => ({
      field,
      title: $t(`logs.fields.${field}`),
      minWidth,
      formatter: ({ cellValue }: { cellValue: unknown }) => {
        if (field === 'success') return $t(cellValue ? 'logs.yes' : 'logs.no');
        return field === 'action' ||
          field === 'resourceType' ||
          field === 'reason'
          ? formatLogValue(field, cellValue, $t)
          : String(cellValue ?? '');
      },
    })),
    {
      field: 'createdAt',
      title: $t('logs.fields.createdAt'),
      formatter: 'formatDateTime',
      width: 170,
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: options,
  formOptions: {
    schema: [
      {
        component: 'Input',
        fieldName: 'ipAddress',
        label: $t('logs.fields.ipAddress'),
      },
    ],
  },
});
function switchKind(value: string) {
  kind.value = value;
  void grid.reload();
}
</script>
<template>
  <Page auto-content-height>
    <a-space class="mb-3">
      <a-button
        :type="kind === 'login' ? 'primary' : 'default'"
        data-testid="logs-login"
        @click="switchKind('login')"
      >
        {{ $t('logs.logins') }}
      </a-button>
      <a-button
        :type="kind === 'operation' ? 'primary' : 'default'"
        data-testid="logs-operation"
        @click="switchKind('operation')"
      >
        {{ $t('logs.operations') }}
      </a-button>
    </a-space>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="account-log-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('system.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('logs.title')" data-testid="account-log-grid" />
  </Page>
</template>
