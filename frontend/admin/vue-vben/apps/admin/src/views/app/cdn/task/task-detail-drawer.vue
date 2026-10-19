<script setup lang="ts">
import type { CdnSystemTask } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { fetchSystemTask } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const row = ref<CdnSystemTask>();
const error = ref('');
let generation = 0;
const fields = [
  'id',
  'name',
  'idempotencyKey',
  'type',
  'resourceType',
  'resourceId',
  'dependsOn',
  'priority',
  'status',
  'attempts',
  'failures',
  'nextAttemptAt',
  'lastError',
  'startedAt',
  'completedAt',
  'firstFailedAt',
  'cancelRequestedAt',
  'durationMs',
  'revision',
  'createdAt',
  'updatedAt',
] as const;
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    if (open) void load();
    else generation++;
  },
});
async function load() {
  const version = ++generation;
  row.value = undefined;
  error.value = '';
  drawer.setState({ loading: true });
  try {
    const result = await fetchSystemTask(drawer.getData<{ id: string }>().id);
    if (version === generation) row.value = result;
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (version === generation) error.value = $t('tasks.failed');
  } finally {
    if (version === generation) drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer :title="$t('tasks.detail')">
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="task-detail-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('system.retry') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="row?.cancelRequestedAt && row.status === 'RUNNING'"
      type="info"
      :message="$t('tasks.stopping')"
    />
    <a-descriptions v-if="row" bordered :column="1" data-testid="task-detail">
      <a-descriptions-item
        v-for="field in fields"
        :key="field"
        :label="$t(`tasks.fields.${field}`)"
      >
        {{ row[field] ?? $t('system.unconfigured') }}
      </a-descriptions-item>
    </a-descriptions>
  </Drawer>
</template>
