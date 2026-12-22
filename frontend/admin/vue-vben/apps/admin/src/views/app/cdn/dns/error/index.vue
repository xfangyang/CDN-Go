<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnDNSFailure } from '#/api';

import { computed, ref } from 'vue';

import { useAccess } from '@vben/access';
import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  dnsFailureActionName,
  dnsFailureCanRetry,
  dnsManagedReadback,
  fetchDNSFailures,
  PaginationQuery,
  useMasterLicense,
  useRetryDNSFailure,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueColumn } from '#/utils/value-label';

const access = useAccess();
const license = useMasterLicense();
const retry = useRetryDNSFailure();
const editable = computed(
  () =>
    access.hasAccessByCodes(['cdn:dns:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const error = ref('');
const gridOptions: VxeGridProps<CdnDNSFailure> = {
  height: 'auto',
  rowConfig: { keyField: 'task.id' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  columns: [
    { field: 'task.id', title: $t('dns.task'), minWidth: 130 },
    {
      field: 'task.status',
      title: $t('tasks.fields.status'),
      formatter: valueColumn('status'),
      minWidth: 110,
    },
    { field: 'fqdn', title: $t('dns.fqdn'), minWidth: 230 },
    { field: 'rootDomainId', title: $t('dns.domain'), minWidth: 120 },
    {
      field: 'operation',
      title: $t('dns.operation'),
      formatter: valueColumn('dnsOperation'),
      width: 110,
    },
    { field: 'generation', title: $t('dns.desired'), width: 110 },
    { field: 'readbackGeneration', title: $t('dns.readback'), width: 110 },
    { field: 'task.failures', title: $t('tasks.fields.failures'), width: 100 },
    {
      field: 'task.lastError',
      title: $t('dns.lastError'),
      minWidth: 230,
      slots: { default: 'failure' },
    },
    {
      field: 'task.nextAttemptAt',
      title: $t('tasks.fields.nextAttemptAt'),
      formatter: 'formatDateTime',
      width: 180,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: 210,
      slots: { default: 'action' },
    },
  ],
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchDNSFailures(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['-id'],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('dns.errors.loadFailed');
          throw error_;
        }
      },
    },
  },
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      { fieldName: 'id', component: 'Input', label: $t('dns.task') },
      {
        fieldName: 'status__eq',
        component: 'Select',
        label: $t('tasks.fields.status'),
        componentProps: {
          allowClear: true,
          options: ['CANCELLED', 'FAILED', 'RETRY'].map((value) => ({
            label: value,
            value,
          })),
        },
      },
    ],
  },
});
function retryLabels(row: CdnDNSFailure) {
  if (dnsManagedReadback(row)) {
    return {
      confirm: 'dns.errors.confirmVerifyManaged',
      detail: 'dns.errors.verifyManagedQueuedTask',
      success: 'dns.errors.verifyManagedQueued',
    };
  }
  if (row.recoveryOnly) {
    return {
      confirm: 'dns.errors.confirmVerifyDelete',
      detail: 'dns.errors.verifyQueuedTask',
      success: 'dns.errors.verifyQueued',
    };
  }
  return {
    confirm: 'dns.errors.confirmRetry',
    detail: 'dns.reconcile.queuedTask',
    success: 'dns.errors.retryQueued',
  };
}

async function retryFailure(row: CdnDNSFailure) {
  if (
    !editable.value ||
    !dnsFailureCanRetry(row) ||
    !row.task?.id ||
    !row.task.revision
  )
    return;
  try {
    const task = await retry.mutateAsync({
      id: row.task.id,
      revision: row.task.revision,
    });
    const labels = retryLabels(row);
    notification.success({
      description: $t(labels.detail, { id: task.id }),
      message: $t(labels.success),
    });
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({
      message: $t(
        row.recoveryOnly ? 'dns.errors.verifyFailed' : 'dns.errors.retryFailed',
      ),
    });
    await grid.reload();
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert type="info" :message="$t('dns.errors.hint')" class="mb-4" />
    <a-alert
      v-if="!editable"
      type="warning"
      :message="$t('dns.reconcile.readonly')"
      class="mb-4"
      data-testid="dns-errors-readonly"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="dns-errors-error"
    >
      <template #action>
        <a-button @click="grid.reload()">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('dns.errors.title')" data-testid="dns-errors-grid">
      <template #failure="{ row }">
        <a-space direction="vertical">
          <a-typography-text>
            {{ row.task?.lastError || '—' }}
          </a-typography-text>
          <a-typography-text v-if="row.recordError" type="secondary">
            {{ row.recordError }}
          </a-typography-text>
        </a-space>
      </template>
      <template #action="{ row }">
        <a-popconfirm
          v-if="editable && dnsFailureCanRetry(row)"
          :title="$t(retryLabels(row).confirm)"
          :cancel-text="$t('ui.button.cancel')"
          :ok-text="$t('ui.button.ok')"
          @confirm="retryFailure(row)"
        >
          <a-button
            type="link"
            :loading="retry.isPending.value"
            data-testid="dns-errors-retry"
          >
            {{ dnsFailureActionName(row) }}
          </a-button>
        </a-popconfirm>
        <a-typography-text v-else-if="!row.retryable" type="secondary">
          {{ $t('dns.errors.notRetryable') }}
        </a-typography-text>
      </template>
    </Grid>
  </Page>
</template>
