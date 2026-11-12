<script setup lang="ts">
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { dateUtil } from '@vben/utils';

import { useVbenForm } from '#/adapter/form';
import {
  useAdminPackageUsageHistory,
  useAdminPackageUsageTimeZone,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import {
  formatUsageBandwidth,
  usageDateTimeFormat,
  usagePresets,
  usageRange,
} from './usage-fields';

const id = ref<string>();
const name = ref('');
const error = ref('');
const preparing = ref(false);
let epoch = 0;
const zone = useAdminPackageUsageTimeZone(id);
const history = useAdminPackageUsageHistory();
const { query } = history;
const [Form, form] = useVbenForm({
  schema: [
    {
      component: 'Select',
      componentProps: {
        'data-testid': 'package-usage-preset',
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
        'data-testid': 'package-usage-custom',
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
const [Drawer, drawer] = useVbenDrawer({
  onOpenChange(open) {
    const current = ++epoch;
    history.clear();
    error.value = '';
    preparing.value = false;
    if (!open) {
      id.value = undefined;
      return;
    }
    const item = drawer.getData<{ id: string; name: string }>();
    id.value = item.id;
    name.value = item.name;
    void form.resetForm().catch((error_: unknown) => {
      console.error(safeCdnRequestError(error_));
      if (current === epoch) error.value = $t('packageUsage.loadFailed');
    });
  },
  showConfirmButton: false,
});
const columns = [
  { dataIndex: 'startAt', title: $t('packageUsage.minute') },
  { dataIndex: 'bandwidthBps', title: $t('packageUsage.bandwidth') },
  { dataIndex: 'bytesOut', title: $t('packageUsage.actualBytes') },
  { dataIndex: 'bodyBytesOut', title: $t('packageUsage.billableBytes') },
];

function date(value?: string) {
  const timeZone = zone.data.value;
  return value && timeZone
    ? dateUtil.utc(value).tz(timeZone).format(usageDateTimeFormat)
    : '';
}

async function search() {
  const currentEpoch = epoch;
  const packageId = id.value;
  const previousZone = zone.data.value;
  if (!packageId || !previousZone || preparing.value) return;
  preparing.value = true;
  error.value = '';
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const current = await zone.refetch();
    if (currentEpoch !== epoch || current.error || !current.data) return;
    if (current.data !== previousZone) {
      history.clear();
      error.value = $t('packageUsage.timeZoneChanged');
      return;
    }
    history.search({
      ...usageRange(values.preset, current.data, values.custom),
      id: packageId,
    });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (currentEpoch === epoch) error.value = $t('packageUsage.invalidRange');
  } finally {
    if (currentEpoch === epoch) preparing.value = false;
  }
}
</script>

<template>
  <Drawer
    class="w-[min(900px,100vw)]"
    :cancel-text="$t('packageUsage.close')"
    :title="name || $t('packageUsage.usageTitle')"
  >
    <a-alert
      v-if="id && zone.isPending.value"
      :message="$t('packageUsage.loading')"
      type="info"
    />
    <a-alert
      v-else-if="zone.isError.value"
      :message="$t('packageUsage.timeZoneFailed')"
      type="error"
    >
      <template #action>
        <a-button @click="zone.refetch()">
          {{ $t('packageUsage.retry') }}
        </a-button>
      </template>
    </a-alert>
    <p v-else-if="zone.data.value" class="text-muted-foreground mb-4">
      {{ $t('packageUsage.timeZone', { timeZone: zone.data.value }) }}
    </p>
    <Form v-show="zone.data.value && !zone.isError.value" />
    <a-button
      v-if="zone.data.value && !zone.isError.value"
      class="mb-4"
      data-testid="package-usage-search"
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
        data-testid="package-usage-loading"
        type="info"
      />
      <a-alert
        v-else-if="query.isError.value"
        :message="$t('packageUsage.loadFailed')"
        data-testid="package-usage-error"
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
        data-testid="package-usage-empty"
        :description="$t('packageUsage.noHistory')"
      />
      <template v-else>
        <p class="text-muted-foreground mb-3">
          {{
            $t('packageUsage.resultRange', {
              end: date(history.request.value.endAt),
              start: date(history.request.value.startAt),
            })
          }}
        </p>
        <a-table
          :columns="columns"
          :data-source="query.data.value?.points ?? []"
          :pagination="false"
          :scroll="{ x: 630 }"
          data-testid="package-usage-table"
          row-key="startAt"
          size="small"
        >
          <template #bodyCell="{ column, record }">
            <time
              v-if="column.dataIndex === 'startAt'"
              :datetime="record.startAt"
            >
              {{ date(record.startAt) }}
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
  </Drawer>
</template>
