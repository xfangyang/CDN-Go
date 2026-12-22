<script setup lang="ts">
import { computed, ref, toRef } from 'vue';

import { notification } from 'ant-design-vue';

import {
  amountText,
  byteAmount,
  countText,
  dateTimeText,
  downloadColors,
  fetchLogFile,
  logsByUser,
  saveFile,
  useCanDownloadLogs,
  useLogDownloads,
  useStatisticsZone,
} from '#/api';
import { $t } from '#/locales';

// R-STAT-08：下载记录；文件到期后删除，只有本人和管理员能下载。
const props = defineProps<{ active: boolean }>();
const page = ref({ page: 1, pageSize: 20 });
const list = useLogDownloads(page, toRef(props, 'active'));
const canDownload = useCanDownloadLogs();
const zone = useStatisticsZone();
const fetching = ref<string>();

const columns = computed(() => [
  { key: 'created', title: $t('statistics.log.column.created'), width: 170 },
  { key: 'kind', title: $t('statistics.log.column.kind'), width: 110 },
  { key: 'window', title: $t('statistics.log.column.window'), width: 260 },
  ...(logsByUser
    ? [{ key: 'owner', title: $t('statistics.column.owner'), width: 100 }]
    : []),
  { key: 'lines', title: $t('statistics.log.column.lines'), width: 110 },
  { key: 'size', title: $t('statistics.log.column.size'), width: 110 },
  { key: 'status', title: $t('statistics.log.column.status'), width: 100 },
  { key: 'expires', title: $t('statistics.log.column.expires'), width: 170 },
  // 固定在右侧，窄窗口下也看得到“下载”。
  // Pinned so the download button stays on screen in a narrow window.
  {
    fixed: 'right' as const,
    key: 'action',
    title: $t('statistics.log.column.action'),
    width: 90,
  },
]);

const rows = computed(() =>
  (list.data.value?.items ?? []).map((item) => {
    const done = item.status === 'DONE';
    const conditions = Object.entries(item.conditions ?? {})
      .filter(([name]) => name !== 'dimension')
      .map(([, value]) => value)
      .join('，');
    return {
      conditions,
      created: dateTimeText(item.createdAt, zone.value),
      expires: dateTimeText(item.expiresAt, zone.value),
      id: String(item.id),
      kind: $t(`statistics.log.kind.${item.kind}`),
      lines: done ? countText(Number(item.lines ?? 0)) : '-',
      owner: Number(item.userId ?? 0)
        ? `#${item.userId}`
        : $t('statistics.log.allUsers'),
      size: done ? amountText(byteAmount(item.size)) : '-',
      status: item.status ?? '',
      truncated: !!item.truncated,
      window: `${dateTimeText(item.from, zone.value)} ～ ${dateTimeText(item.to, zone.value)}`,
    };
  }),
);

async function download(id: string) {
  fetching.value = id;
  try {
    const file = await fetchLogFile(id);
    saveFile(file.blob, file.name);
  } catch (error) {
    console.error('log download failed', error);
    notification.error({ message: $t('statistics.log.downloadFailed') });
  } finally {
    fetching.value = undefined;
  }
}
</script>
<template>
  <div>
    <div class="text-muted-foreground mb-3 text-xs">
      {{ $t('statistics.log.downloadHint') }}
      <span v-if="Number(list.data.value?.dailyLimit ?? 0)">
        {{
          $t('statistics.log.quota', {
            limit: list.data.value?.dailyLimit,
            used: list.data.value?.usedToday ?? 0,
          })
        }}
      </span>
    </div>
    <a-alert
      v-if="list.isError.value"
      type="error"
      :message="$t('statistics.loadError')"
    />
    <a-table
      v-else
      :columns="columns"
      :data-source="rows"
      :loading="list.isPending.value && list.isFetching.value"
      :pagination="{
        current: page.page,
        hideOnSinglePage: true,
        pageSize: page.pageSize,
        showSizeChanger: false,
        total: Number(list.data.value?.total ?? 0),
        onChange: (current: number) => (page = { ...page, page: current }),
      }"
      :scroll="{ x: 1230 }"
      row-key="id"
      size="middle"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.key === 'window'">
          <div>{{ record.window }}</div>
          <div
            v-if="record.conditions"
            class="text-muted-foreground break-all text-xs"
          >
            {{ record.conditions }}
          </div>
        </template>
        <template v-else-if="column.key === 'status'">
          <a-tag :color="downloadColors[record.status]">
            {{ $t(`statistics.log.status.${record.status}`) }}
          </a-tag>
          <a-tooltip
            v-if="record.truncated"
            :title="$t('statistics.log.truncated')"
          >
            <a-tag color="warning">{{ $t('statistics.log.partial') }}</a-tag>
          </a-tooltip>
        </template>
        <template v-else-if="column.key === 'action'">
          <a-button
            v-if="record.status === 'DONE' && canDownload"
            :loading="fetching === record.id"
            class="!px-0"
            type="link"
            @click="download(record.id)"
          >
            {{ $t('statistics.log.download') }}
          </a-button>
          <span v-else>-</span>
        </template>
        <template v-else>{{ record[column.key as 'kind'] }}</template>
      </template>
    </a-table>
  </div>
</template>
