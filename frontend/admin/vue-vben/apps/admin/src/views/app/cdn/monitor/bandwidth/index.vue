<script setup lang="ts">
import type { CdnMonitorBandwidth, CdnNode } from '#/api';

import { computed, ref, watch } from 'vue';

import { useAccess } from '@vben/access';
import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnNodes,
  makeUpdateMask,
  monitorBooleanName,
  monitorStateName,
  monitorValueName,
  PaginationQuery,
  useMasterLicense,
  useMonitorBandwidth,
  useUpdateMonitorBandwidth,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const nodeId = ref('');
const query = useMonitorBandwidth(nodeId);
const update = useUpdateMonitorBandwidth();
const access = useAccess();
const license = useMasterLicense();
const editable = computed(
  () =>
    access.hasAccessByCodes(['cdn:monitor:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const original = ref<CdnMonitorBandwidth>();
const error = ref('');
const editReady = ref(false);
let editVersion = 0;
const fields = [
  'nodeId',
  'limitBps',
  'consecutiveThreshold',
  'consecutiveExceeded',
  'consecutiveRecovered',
  'paused',
  'state',
  'sampledTxBps',
  'sampledAt',
];
const [Choose, choose] = useVbenForm({
  commonConfig: { componentProps: { class: 'w-full' } },
  handleSubmit(values) {
    nodeId.value = values.nodeId;
  },
  submitButtonOptions: { content: $t('monitor.load') },
  schema: [
    {
      fieldName: 'nodeId',
      component: 'ApiSelect',
      label: $t('monitor.fields.nodeId'),
      rules: 'selectRequired',
      componentProps: {
        'data-testid': 'monitor-bandwidth-node',
        api: () => fetchCdnNodes(new PaginationQuery({ orderBy: ['id'] })),
        afterFetch: (r: { items?: CdnNode[] }) =>
          (r.items || []).map((x) => ({
            label: `${x.name} (${x.id})`,
            value: x.id,
          })),
      },
    },
  ],
});
const [Form, form] = useVbenForm({
  commonConfig: { componentProps: { class: 'w-full' }, disabled: true },
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'consecutiveThreshold',
      component: 'InputNumber',
      label: $t('monitor.fields.consecutiveThreshold'),
      rules: 'required',
      componentProps: {
        min: 1,
        max: 4_294_967_295,
        precision: 0,
        'data-testid': 'monitor-bandwidth-threshold',
      },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  async onOpenChange(open) {
    const current = ++editVersion;
    editReady.value = false;
    if (open) {
      original.value = query.data.value;
      error.value = '';
      drawer.setState({ loading: true });
      try {
        await form.resetForm();
        await form.setFieldValue(
          'consecutiveThreshold',
          original.value?.consecutiveThreshold,
        );
        if (current === editVersion) editReady.value = true;
      } catch (error_) {
        console.error(safeCdnRequestError(error_));
        if (current === editVersion) error.value = $t('monitor.failed');
      } finally {
        if (current === editVersion) drawer.setState({ loading: false });
      }
    } else original.value = undefined;
  },
});
watch(
  [query.isFetching, update.isPending],
  ([loading, pending]) =>
    choose.setState({ commonConfig: { disabled: loading || pending } }),
  { immediate: true },
);
watch(
  [editable, editReady, update.isPending],
  ([canEdit, loaded, pending]) =>
    form.setState({
      commonConfig: { disabled: !canEdit || !loaded || pending },
    }),
  { immediate: true },
);
async function save(clear = false) {
  const row = clear ? query.data.value : original.value;
  if (
    !editable.value ||
    !row?.nodeId ||
    !row.revision ||
    (!clear && !editReady.value)
  )
    return;
  if (!clear) {
    const validation = await form.validate();
    if (!validation.valid) return;
  }
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const values = clear ? {} : await form.getValues();
    const value = values.consecutiveThreshold;
    await update.mutateAsync({
      nodeId: row.nodeId,
      revision: row.revision,
      data: { consecutiveThreshold: value } as CdnMonitorBandwidth,
      updateMask: makeUpdateMask(['consecutiveThreshold'], false),
    });
    await query.refetch();
    drawer.close();
    notification.success({ message: $t('monitor.saved') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('monitor.failed');
    notification.error({ message: $t('monitor.failed') });
  } finally {
    drawer.setState({ loading: false });
  }
}
function display(field: string) {
  const value = query.data.value?.[field as keyof CdnMonitorBandwidth];
  if (field === 'paused')
    return monitorBooleanName(value as boolean | undefined, true);
  if (field === 'state') return monitorStateName(value as string | undefined);
  return monitorValueName(value);
}
</script>
<template>
  <Page auto-content-height>
    <a-alert type="info" :message="$t('monitor.bandwidthHint')" class="mb-4" />
    <Choose />
    <a-alert
      v-if="!nodeId"
      type="info"
      :message="$t('monitor.chooseNode')"
      data-testid="monitor-bandwidth-empty"
    />
    <a-spin
      v-else-if="query.isPending.value"
      :spinning="true"
      data-testid="monitor-bandwidth-loading"
    />
    <a-alert
      v-else-if="query.isError.value"
      type="error"
      :message="$t('monitor.failed')"
      data-testid="monitor-bandwidth-error"
    >
      <template #action>
        <a-button @click="query.refetch()">
          {{ $t('monitor.retry') }}
        </a-button>
      </template>
    </a-alert>
    <template v-else-if="query.data.value">
      <a-alert
        v-if="query.data.value.consecutiveThreshold === undefined"
        type="warning"
        :message="$t('monitor.bandwidthUnconfigured')"
        class="mb-4"
        data-testid="monitor-bandwidth-unconfigured"
      />
      <a-alert
        v-if="!editable"
        type="warning"
        :message="$t('monitor.readonly')"
        class="mb-4"
      />
      <a-descriptions
        :column="1"
        bordered
        data-testid="monitor-bandwidth-state"
      >
        <a-descriptions-item
          v-for="field in fields"
          :key="field"
          :label="$t(`monitor.fields.${field}`)"
        >
          {{ display(field) }}
        </a-descriptions-item>
      </a-descriptions>
      <a-space v-if="editable" class="mt-4">
        <a-button
          type="primary"
          data-testid="monitor-bandwidth-edit"
          :disabled="query.isFetching.value || update.isPending.value"
          @click="drawer.open()"
        >
          {{ $t('monitor.edit') }}
        </a-button>
        <a-popconfirm
          v-if="query.data.value.consecutiveThreshold !== undefined"
          :title="$t('monitor.bandwidthConfirm')"
          @confirm="save(true)"
        >
          <a-button
            danger
            data-testid="monitor-bandwidth-clear"
            :disabled="query.isFetching.value || update.isPending.value"
          >
            {{ $t('monitor.bandwidthClear') }}
          </a-button>
        </a-popconfirm>
      </a-space>
    </template>
    <Drawer :title="$t('monitor.bandwidth')">
      <a-alert
        type="warning"
        :message="$t('monitor.bandwidthConfirm')"
        class="mb-4"
      />
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="monitor-bandwidth-edit-error"
      />
      <Form />
      <template #footer>
        <a-button @click="drawer.close()">
          {{ $t('ui.button.cancel') }}
        </a-button>
        <a-popconfirm
          v-if="editable"
          :title="$t('monitor.bandwidthConfirm')"
          @confirm="save(false)"
        >
          <a-button
            type="primary"
            data-testid="monitor-bandwidth-save"
            :disabled="!editReady || update.isPending.value"
          >
            {{ $t('monitor.save') }}
          </a-button>
        </a-popconfirm>
      </template>
    </Drawer>
  </Page>
</template>
