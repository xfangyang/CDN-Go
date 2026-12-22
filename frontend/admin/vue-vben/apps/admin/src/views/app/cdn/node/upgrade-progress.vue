<script setup lang="ts">
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { formatDateTime } from '@vben/utils';

import {
  fetchSystemTask,
  upgradeStatusColor,
  upgradeStatusName,
  useCancelSystemTask,
  useNodeUpgrade,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueLabel } from '#/utils/value-label';

const id = ref('');
const nodeId = ref('');
const open = ref(false);
const cancelError = ref('');
const state = useNodeUpgrade(id, nodeId, open);
const cancel = useCancelSystemTask();
const columns = [
  { title: $t('cdn.id'), dataIndex: 'nodeId' },
  { title: $t('upgrade.batch'), dataIndex: 'batchNumber' },
  { title: $t('upgrade.source'), dataIndex: 'sourceVersion' },
  { title: $t('upgrade.status'), key: 'status' },
  { title: $t('upgrade.rollback'), dataIndex: 'rollbackVersion' },
  {
    title: $t('upgrade.reason'),
    dataIndex: 'lastError',
    customRender: ({ text }: { text?: string }) => reasonName(text),
  },
];
// 原因是服务端的内部码，界面上换成说明 / reason codes are shown as words.
function reasonName(code?: string) {
  return valueLabel('upgradeReason', code);
}
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(value) {
    open.value = value;
    cancelError.value = '';
    const data = value
      ? drawer.getData<{ id?: string; nodeId?: string }>()
      : {};
    id.value = data.id ?? '';
    nodeId.value = data.nodeId ?? '';
  },
});
async function refresh() {
  const r = await state.refetch();
  if (r.error) console.error(safeCdnRequestError(r.error));
}
async function stop() {
  const taskId = state.data.value?.taskId;
  if (!taskId) return;
  try {
    await cancel.mutateAsync(await fetchSystemTask(taskId));
  } catch (error) {
    console.error(safeCdnRequestError(error));
    cancelError.value = $t('upgrade.cancelFailed');
  } finally {
    await refresh();
  }
}
</script>
<template>
  <Drawer class="w-[900px]" :title="$t('upgrade.progress')">
    <a-alert
      v-if="state.isPending.value"
      type="info"
      :message="$t('upgrade.loading')"
      data-testid="upgrade-loading"
    />
    <a-alert
      v-if="state.isError.value"
      type="error"
      :message="$t('upgrade.loadFailed')"
      data-testid="upgrade-load-error"
    >
      <template #action>
        <a-button data-testid="upgrade-retry" @click="refresh">
          {{ $t('cdn.retry') }}
        </a-button>
      </template>
    </a-alert>
    <a-empty
      v-else-if="!state.isPending.value && !state.data.value"
      :description="$t('upgrade.empty')"
      data-testid="upgrade-empty"
    />
    <template v-else-if="state.data.value">
      <a-space class="mb-4">
        <a-tag
          :color="upgradeStatusColor(state.data.value.status)"
          data-testid="upgrade-batch-status"
        >
          {{ upgradeStatusName(state.data.value.status) }}
        </a-tag>
        <a-button data-testid="upgrade-refresh" @click="refresh">
          {{ $t('upgrade.refresh') }}
        </a-button>
        <a-popconfirm
          v-if="
            !['SUCCEEDED', 'FAILED', 'CANCELLED'].includes(
              state.data.value.status ?? '',
            )
          "
          :title="$t('upgrade.cancelConfirm')"
          @confirm="stop"
        >
          <a-button
            v-access:code="['cdn:task:cancel']"
            :loading="cancel.isPending.value"
            data-testid="upgrade-cancel"
          >
            {{ $t('upgrade.cancel') }}
          </a-button>
        </a-popconfirm>
      </a-space>
      <a-alert
        v-if="state.data.value.lastError || cancelError"
        type="error"
        :message="cancelError || reasonName(state.data.value.lastError)"
        data-testid="upgrade-reason"
      />
      <a-descriptions :column="1" bordered class="my-4">
        <a-descriptions-item :label="$t('cdn.id')">
          {{ state.data.value.id }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('upgrade.targetVersion')">
          {{ state.data.value.version }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('upgrade.minimum')">
          {{ state.data.value.minimumVersion }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('upgrade.batchSize')">
          {{ state.data.value.batchSize }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('upgrade.healthyAt')">
          {{
            state.data.value.canaryHealthyAt
              ? formatDateTime(state.data.value.canaryHealthyAt)
              : '—'
          }}
        </a-descriptions-item>
      </a-descriptions>
      <a-table
        :columns="columns"
        :data-source="state.data.value.targets"
        row-key="id"
        :pagination="false"
        data-testid="upgrade-targets"
      >
        <template #bodyCell="{ column, record }">
          <a-tag
            v-if="column.key === 'status'"
            :color="upgradeStatusColor(record.status)"
          >
            {{ upgradeStatusName(record.status) }}
          </a-tag>
        </template>
      </a-table>
    </template>
  </Drawer>
</template>
