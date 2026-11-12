<script setup lang="ts">
import { computed, ref } from 'vue';

import { useVbenForm } from '#/adapter/form';
import { useMyPackageUsageHistory, useUserDates, useUserOverview } from '#/api';
import { $t } from '#/locales';

import {
  formatUsageBandwidth,
  usageDateTimeFormat,
  usagePresets,
  usageRange,
} from './usage-fields';

const props = defineProps<{ id: string }>();
const overview = useUserOverview();
const { error: dateError, format, refetch: retryZone } = useUserDates();
const zone = computed(() => overview.data.value?.timeZone);
const error = ref('');
const preparing = ref(false);
const history = useMyPackageUsageHistory();
const { query } = history;
const [Form, form] = useVbenForm({
  schema: [
    {
      component: 'Select',
      componentProps: {
        'data-testid': 'my-package-usage-preset',
        options: usagePresets.map((value) => ({
          label: $t(`packageUsage.presets.${value}`),
          value,
        })),
      },
      defaultValue: 'today',
      fieldName: 'preset',
      label: $t('packageUsage.period'),
      rules: 'selectRequired',
    },
    {
      component: 'RangePicker',
      componentProps: {
        'data-testid': 'my-package-usage-custom',
        format: usageDateTimeFormat,
        showTime: true,
        valueFormat: usageDateTimeFormat,
      },
      dependencies: {
        show: (values) => values.preset === 'custom',
        triggerFields: ['preset'],
      },
      fieldName: 'custom',
      label: $t('packageUsage.customRange'),
    },
  ],
  showDefaultActions: false,
});
const columns = [
  { dataIndex: 'startAt', title: $t('packageUsage.minute') },
  { dataIndex: 'bandwidthBps', title: $t('packageUsage.bandwidth') },
  { dataIndex: 'bytesOut', title: $t('packageUsage.actualBytes') },
  { dataIndex: 'bodyBytesOut', title: $t('packageUsage.billableBytes') },
];

async function search() {
  const previousZone = zone.value;
  if (!previousZone || preparing.value) return;
  preparing.value = true;
  error.value = '';
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const current = await overview.refetch();
    const timeZone = current.data?.timeZone;
    if (current.error || !timeZone) return;
    if (timeZone !== previousZone) {
      history.clear();
      error.value = $t('packageUsage.timeZoneChanged');
      return;
    }
    history.search({
      ...usageRange(values.preset, timeZone, values.custom),
      id: props.id,
    });
  } catch (error_) {
    console.error(
      error_ instanceof Error
        ? new Error(error_.message)
        : new Error('INVALID_USAGE_RANGE'),
    );
    error.value = $t('packageUsage.invalidRange');
  } finally {
    preparing.value = false;
  }
}
</script>

<template>
  <a-card :title="$t('packageUsage.historyTitle')">
    <a-alert
      v-if="overview.isPending.value"
      :message="$t('packageUsage.loading')"
      type="info"
    />
    <a-alert
      v-else-if="overview.isError.value || dateError || !zone"
      :message="$t('packageUsage.timeZoneFailed')"
      type="error"
    >
      <template #action>
        <a-button @click="retryZone()">{{ $t('packageUsage.retry') }}</a-button>
      </template>
    </a-alert>
    <p v-else class="text-muted-foreground mb-4">
      {{ $t('packageUsage.timeZone', { timeZone: zone }) }}
    </p>
    <Form v-show="zone && !overview.isError.value && !dateError" />
    <a-button
      v-if="zone && !overview.isError.value && !dateError"
      class="mb-4"
      data-testid="my-package-usage-search"
      :loading="preparing || query.isFetching.value"
      type="primary"
      @click="search"
    >
      {{ $t('packageUsage.search') }}
    </a-button>
    <a-alert v-if="error" class="mb-4" :message="error" type="error" />
    <template v-if="history.request.value">
      <a-alert
        v-if="query.isFetching.value"
        :message="$t('packageUsage.loading')"
        data-testid="my-package-history-loading"
        type="info"
      />
      <a-alert
        v-else-if="query.isError.value"
        :message="$t('packageUsage.loadFailed')"
        data-testid="my-package-history-error"
        type="error"
      >
        <template #action>
          <a-button @click="query.refetch()">
            {{ $t('packageUsage.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-empty
        v-else-if="!query.data.value?.points?.length"
        data-testid="my-package-history-empty"
        :description="$t('packageUsage.noHistory')"
      />
      <template v-else>
        <p class="text-muted-foreground mb-3">
          {{
            $t('packageUsage.resultRange', {
              end: format(history.request.value.endAt),
              start: format(history.request.value.startAt),
            })
          }}
        </p>
        <a-table
          :columns="columns"
          :data-source="query.data.value?.points ?? []"
          :pagination="false"
          :scroll="{ x: 630 }"
          data-testid="my-package-history-table"
          row-key="startAt"
          size="small"
        >
          <template #bodyCell="{ column, record }">
            <time
              v-if="column.dataIndex === 'startAt'"
              :datetime="record.startAt"
            >
              {{ format(record.startAt) }}
            </time>
            <template v-else-if="column.dataIndex === 'bandwidthBps'">
              {{ formatUsageBandwidth(record.bandwidthBps ?? 0) }}
            </template>
            <template
              v-else-if="
                column.dataIndex === 'bytesOut' ||
                column.dataIndex === 'bodyBytesOut'
              "
            >
              {{ record[column.dataIndex] ?? '0' }}
            </template>
          </template>
        </a-table>
      </template>
      <a-space
        v-if="history.canPrevious.value || history.canNext.value"
        class="mt-4"
      >
        <a-button
          :disabled="!history.canPrevious.value || query.isFetching.value"
          @click="history.previous()"
        >
          {{ $t('packageUsage.previous') }}
        </a-button>
        <span>{{ $t('packageUsage.page', { page: history.page.value }) }}</span>
        <a-button
          :disabled="!history.canNext.value || query.isFetching.value"
          @click="history.next()"
        >
          {{ $t('packageUsage.next') }}
        </a-button>
      </a-space>
    </template>
  </a-card>
</template>
