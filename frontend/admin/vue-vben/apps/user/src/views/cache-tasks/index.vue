<script setup lang="ts">
import type { MyCacheTask, MyCacheTaskType } from '#/api';

import { computed, ref } from 'vue';

import { Page } from '@vben/common-ui';

import {
  myCacheTaskApi,
  useMyCacheQuota,
  useMyCacheTasks,
  useUserDates,
} from '#/api';
import { $t } from '#/locales';

import PackageListState from '../packages/package-list-state.vue';
import PackagePages from '../packages/package-pages.vue';

// M6-08 / §9.11: purge URLs or directories, preload URLs, and follow progress.
const types: MyCacheTaskType[] = [
  'CACHE_TASK_TYPE_PURGE_URL',
  'CACHE_TASK_TYPE_PURGE_DIR',
  'CACHE_TASK_TYPE_PRELOAD_URL',
];
const dates = useUserDates();
const page = ref(1);
const pageSize = 20;
const records = useMyCacheTasks(page, pageSize);
const quota = useMyCacheQuota();
const type = ref<MyCacheTaskType>('CACHE_TASK_TYPE_PURGE_URL');
const targets = ref('');
const error = ref('');
const submitting = ref(false);
const remaining = computed(
  () => quota.data.value?.find((item) => item.type === type.value)?.remaining,
);
const columns = [
  { dataIndex: 'createdAt', title: $t('cache.createdAt') },
  { dataIndex: 'type', title: $t('cache.type') },
  { dataIndex: 'targets', title: $t('cache.targets') },
  { dataIndex: 'progress', title: $t('cache.progress') },
  { dataIndex: 'status', title: $t('cache.status') },
];
const statusColor: Record<string, string> = {
  CACHE_TASK_STATUS_FAILED: 'red',
  CACHE_TASK_STATUS_RUNNING: 'blue',
  CACHE_TASK_STATUS_SUCCEEDED: 'green',
};

async function submit() {
  error.value = '';
  if (!targets.value.trim()) {
    error.value = $t('cache.empty');
    return;
  }
  submitting.value = true;
  try {
    await myCacheTaskApi.create(type.value, targets.value);
    targets.value = '';
    page.value = 1;
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('cache.submitFailed');
  } finally {
    submitting.value = false;
    await Promise.all([records.refetch(), quota.refetch()]);
  }
}

function targetText(row: MyCacheTask) {
  const list = row.targets ?? [];
  return list.length > 3
    ? `${list.slice(0, 3).join('\n')}\n${$t('cache.more', { n: list.length - 3 })}`
    : list.join('\n');
}
</script>

<template>
  <Page auto-content-height :title="$t('cache.title')">
    <a-card class="mb-4" data-testid="user-cache-task-form">
      <a-radio-group v-model:value="type" class="mb-4" button-style="solid">
        <a-radio-button v-for="item in types" :key="item" :value="item">
          {{ $t(`cache.enum.${item}`) }}
        </a-radio-button>
      </a-radio-group>
      <a-textarea
        v-model:value="targets"
        :auto-size="{ minRows: 6, maxRows: 16 }"
        :placeholder="$t(`cache.placeholder.${type}`)"
        data-testid="user-cache-task-targets"
      />
      <div class="mt-2 text-gray-500">
        {{ $t(`cache.help.${type}`) }}
        <span v-if="remaining !== undefined" data-testid="user-cache-quota">
          {{ $t('cache.remaining', { n: remaining }) }}
        </span>
      </div>
      <a-alert
        v-if="error"
        class="mt-4"
        type="error"
        :message="error"
        data-testid="user-cache-task-error"
      />
      <a-button
        class="mt-4"
        type="primary"
        :loading="submitting"
        data-testid="user-cache-task-submit"
        @click="submit"
      >
        {{ $t('cache.submit') }}
      </a-button>
    </a-card>
    <a-card :title="$t('cache.records')" data-testid="user-cache-tasks">
      <template #extra>
        <a-button
          :loading="records.isFetching.value"
          @click="records.refetch()"
        >
          {{ $t('cache.refresh') }}
        </a-button>
      </template>
      <PackageListState
        :empty="!records.data.value?.items.length"
        :empty-text="$t('cache.emptyRecords')"
        :failed="records.isError.value"
        :loading="records.isPending.value"
        test-id="user-cache-tasks"
        @retry="records.refetch()"
      >
        <a-table
          row-key="id"
          :columns="columns"
          :data-source="records.data.value?.items ?? []"
          :pagination="false"
          :scroll="{ x: 720 }"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'createdAt'">
              {{ record.createdAt ? dates.format(record.createdAt) : '' }}
            </template>
            <template v-else-if="column.dataIndex === 'type'">
              {{ $t(`cache.enum.${record.type}`) }}
            </template>
            <span
              v-else-if="column.dataIndex === 'targets'"
              class="whitespace-pre-line break-all"
            >
              {{ targetText(record) }}
            </span>
            <template v-else-if="column.dataIndex === 'progress'">
              {{
                $t('cache.progressText', {
                  done: record.nodeDone ?? 0,
                  failed: record.nodeFailed ?? 0,
                  total: record.nodeTotal ?? 0,
                })
              }}
            </template>
            <a-tag
              v-else-if="column.dataIndex === 'status'"
              :color="statusColor[record.status ?? '']"
            >
              {{ $t(`cache.enum.${record.status}`) }}
            </a-tag>
          </template>
        </a-table>
      </PackageListState>
      <PackagePages
        :page="page"
        :page-size="pageSize"
        :total="records.data.value?.total ?? 0"
        @change="page = $event"
      />
    </a-card>
  </Page>
</template>
