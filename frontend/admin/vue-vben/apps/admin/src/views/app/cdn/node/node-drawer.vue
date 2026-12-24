<script setup lang="ts">
import type { CdnNode } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAreas,
  fetchCdnNode,
  filterL2LabelOption,
  nodeTypeOptions,
  normalizeNodeLabels,
  PaginationQuery,
  useUpdateCdnNode,
} from '#/api';
import { $t } from '#/locales';
import { reasonMessage } from '#/utils/reason-message';
import { safeCdnRequestError } from '#/utils/request-error';

const selected = ref<CdnNode>();
const original = ref<CdnNode>();
const error = ref('');
const update = useUpdateCdnNode();
const keys = [
  'name',
  'areaId',
  'type',
  'bandwidthLimitBps',
  'monthlyTrafficLimitBytes',
  'cacheDir',
  'cacheMaxSize',
  'logDir',
  'sort',
  'remark',
  'labels',
];
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'name',
      component: 'Input',
      label: $t('cdn.name'),
      rules: 'required',
      componentProps: { 'data-testid': 'node-name', maxlength: 100 },
    },
    {
      fieldName: 'areaId',
      component: 'ApiSelect',
      label: $t('nodes.area'),
      rules: 'selectRequired',
      componentProps: {
        api: () =>
          fetchCdnAreas(
            new PaginationQuery({
              formValues: { enabled: true },
              orderBy: ['sort', 'id'],
            }),
          ),
        afterFetch: (data: any) =>
          data.items.map((item: any) => ({ label: item.name, value: item.id })),
        showSearch: true,
        filterOption: (input: string, option: any) =>
          option.label.includes(input),
        'data-testid': 'node-area',
      },
    },
    {
      fieldName: 'type',
      component: 'Select',
      label: $t('nodes.type'),
      componentProps: {
        options: nodeTypeOptions,
        allowClear: true,
        'data-testid': 'node-type',
      },
    },
    ...['bandwidthLimitBps', 'monthlyTrafficLimitBytes', 'cacheMaxSize'].map(
      (fieldName) => ({
        fieldName,
        component: 'Input' as const,
        label: $t(`nodes.${fieldName}`),
        componentProps: {
          inputmode: 'numeric',
          'data-testid': `node-${fieldName}`,
        },
      }),
    ),
    {
      fieldName: 'cacheDir',
      component: 'Input',
      label: $t('nodes.cacheDir'),
      componentProps: { 'data-testid': 'node-cacheDir' },
    },
    { fieldName: 'logDir', component: 'Input', label: $t('nodes.logDir') },
    {
      fieldName: 'sort',
      component: 'InputNumber',
      label: $t('nodes.sort'),
      componentProps: { min: 0, max: 4_294_967_295, precision: 0 },
    },
    {
      fieldName: 'labels',
      component: 'Select',
      label: $t('l2.nodeLabels'),
      componentProps: {
        mode: 'tags',
        filterOption: filterL2LabelOption,
        placeholder: $t('l2.nodeLabelsHint'),
        'data-testid': 'node-labels',
      },
    },
    {
      fieldName: 'remark',
      component: 'Textarea',
      label: $t('cdn.remark'),
      componentProps: { maxlength: 2000, 'data-testid': 'node-remark' },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) {
      selected.value = drawer.getData<{ row?: CdnNode }>()?.row;
      void load();
    }
  },
});
async function load() {
  error.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    original.value = await fetchCdnNode(selected.value?.id || '');
    const row = original.value;
    await form.setValues(
      Object.fromEntries(keys.map((key) => [key, row[key as keyof CdnNode]])),
    );
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('nodes.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function save() {
  const validation = await form.validate();
  if (!validation.valid || !original.value?.id || !original.value.revision)
    return;
  drawer.setState({ loading: true });
  try {
    const values = await form.getValues();
    const changed: Record<string, any> = {};
    for (const key of keys) {
      let value =
        key === 'labels'
          ? normalizeNodeLabels(values.labels || [])
          : values[key];
      if (
        ['cacheMaxSize', 'monthlyTrafficLimitBytes'].includes(key) &&
        value === ''
      )
        value = undefined;
      if (key === 'labels') {
        if (
          JSON.stringify(value) !==
          JSON.stringify(normalizeNodeLabels(original.value.labels || []))
        )
          changed.labels = value;
        continue;
      }
      if (
        String(value ?? '') !==
        String(original.value[key as keyof CdnNode] ?? '')
      )
        changed[key] = value;
    }
    if (Object.keys(changed).length > 0)
      await update.mutateAsync({
        id: original.value.id,
        revision: original.value.revision,
        values: changed,
      });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = reasonMessage(
      error_,
      error_ instanceof Error ? error_.message : $t('nodes.failed'),
    );
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer :title="$t('nodes.editNode')" :confirm-text="$t('cdn.save')">
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="node-drawer-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }} </a-button>
      </template>
    </a-alert>
    <a-alert type="info" :message="$t('nodes.optionalLimits')" />
    <Form />
  </Drawer>
</template>
