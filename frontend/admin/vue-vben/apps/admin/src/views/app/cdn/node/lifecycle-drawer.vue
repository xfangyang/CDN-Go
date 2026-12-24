<script setup lang="ts">
import type { CdnNode, CdnNodeAction } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAreas,
  fetchCdnNode,
  fetchCdnNodes,
  nodeActionName,
  nodeTypeOptions,
  PaginationQuery,
  useCdnNodeAction,
} from '#/api';
import { $t } from '#/locales';
import { reasonMessage } from '#/utils/reason-message';
import { safeCdnRequestError } from '#/utils/request-error';

import { replacementMappings } from './lifecycle-form';

const emit = defineEmits<{
  submitted: [nodeId: string, operationId?: string];
}>();
const action = ref<CdnNodeAction>('NODE_ACTION_INITIALIZE');
const original = ref<CdnNode>();
const oldNode = ref<CdnNode>();
const error = ref('');
const send = useCdnNodeAction();
let selection = 0;
const isReplace = () => action.value === 'NODE_ACTION_REPLACE';
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: submit,
  onOpenChange(open) {
    if (open) {
      const data = drawer.getData<{ action: CdnNodeAction; row: CdnNode }>();
      action.value = data.action;
      original.value = data.row;
      oldNode.value = undefined;
      void load();
    } else {
      selection++;
      oldNode.value = undefined;
    }
  },
});
function schema() {
  const fields = [
    {
      fieldName: 'areaId',
      component: 'ApiSelect' as const,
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
        afterFetch: (data: { items?: { id: string; name: string }[] }) =>
          (data.items ?? []).map((item) => ({
            label: item.name,
            value: item.id,
          })),
        showSearch: true,
        filterOption: (input: string, option: { label: string }) =>
          option.label.includes(input),
        'data-testid': 'lifecycle-area',
      },
    },
    {
      fieldName: 'type',
      component: 'Select' as const,
      label: $t('nodes.type'),
      rules: 'selectRequired',
      componentProps: {
        options: nodeTypeOptions,
        'data-testid': 'lifecycle-type',
      },
    },
  ];
  return [
    ...fields,
    ...(isReplace()
      ? [
          {
            fieldName: 'oldNodeId',
            component: 'ApiSelect' as const,
            label: $t('lifecycle.oldNode'),
            rules: 'selectRequired',
            componentProps: {
              api: () =>
                fetchCdnNodes(new PaginationQuery({ orderBy: ['name', 'id'] })),
              afterFetch: (data: { items?: CdnNode[] }) =>
                (data.items ?? [])
                  .filter(
                    (item) =>
                      item.id !== original.value?.id &&
                      item.status !== 'NODE_STATUS_DELETING' &&
                      !!item.areaId &&
                      !!item.type &&
                      item.type !== 'NODE_TYPE_UNSPECIFIED',
                  )
                  .map((item) => ({
                    label: `${item.name} (${item.mainIp}) #${item.id}`,
                    value: item.id,
                  })),
              showSearch: true,
              filterOption: (input: string, option: { label: string }) =>
                option.label.includes(input),
              onChange: selectOldNode,
              'data-testid': 'lifecycle-old-node',
            },
          },
        ]
      : []),
    ...(oldNode.value?.additionalIps ?? []).map((ip) => ({
      fieldName: `ip_${ip.id}`,
      component: 'Select' as const,
      label: $t('lifecycle.mapIP', { ip: ip.ip }),
      componentProps: {
        options: (original.value?.additionalIps ?? []).map((target) => ({
          label: target.ip,
          value: target.id,
        })),
        allowClear: true,
        'data-testid': `lifecycle-map-${ip.id}`,
        placeholder: $t('lifecycle.chooseTarget'),
      },
    })),
  ];
}
async function load() {
  const current = ++selection;
  error.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const loaded = await fetchCdnNode(original.value?.id ?? '');
    if (current !== selection) return;
    original.value = loaded;
    oldNode.value = undefined;
    await form.resetForm();
    form.setState({ schema: schema() });
    await form.setValues({
      areaId: original.value.areaId,
      type: ['NODE_TYPE_L1', 'NODE_TYPE_L2'].includes(original.value.type ?? '')
        ? original.value.type
        : undefined,
    });
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === selection) error.value = $t('nodes.failed');
  } finally {
    if (current === selection) drawer.setState({ loading: false });
  }
}
async function selectOldNode(id?: string) {
  const current = ++selection;
  oldNode.value = undefined;
  error.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const old = id ? await fetchCdnNode(id) : undefined;
    if (current !== selection) return;
    oldNode.value = old;
    form.setState({ schema: schema() });
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === selection) error.value = $t('nodes.failed');
  } finally {
    if (current === selection) drawer.setState({ loading: false });
  }
}
async function submit() {
  const validation = await form.validate();
  if (!validation.valid || !original.value?.id || !original.value.revision)
    return;
  error.value = '';
  drawer.setState({ loading: true });
  try {
    const values = await form.getValues();
    const ipMappings = isReplace()
      ? replacementMappings(
          values,
          (oldNode.value?.additionalIps ?? []).flatMap((ip) =>
            ip.id ? [ip.id] : [],
          ),
          (original.value.additionalIps ?? []).flatMap((ip) =>
            ip.id ? [ip.id] : [],
          ),
        )
      : [];
    const operation = await send.mutateAsync({
      id: original.value.id,
      revision: original.value.revision,
      action: action.value,
      areaId: values.areaId,
      type: values.type,
      oldNodeId: isReplace() ? oldNode.value?.id : undefined,
      oldRevision: isReplace() ? oldNode.value?.revision : undefined,
      ipMappings,
    });
    notification.success({ message: $t('lifecycle.queued') });
    emit('submitted', original.value.id, operation.id);
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error &&
      error_.message === 'NODE_REPLACEMENT_IP_MAPPING_INVALID'
        ? $t('lifecycle.mappingInvalid')
        : reasonMessage(error_, $t('lifecycle.submitFailed'));
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[760px]"
    :title="nodeActionName(action)"
    :confirm-text="$t('lifecycle.submit')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="lifecycle-form-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="action === 'NODE_ACTION_REPLACE'"
      type="info"
      :message="$t('lifecycle.mappingHelp')"
      class="mb-4"
      data-testid="lifecycle-mapping-help"
    />
    <a-descriptions v-if="oldNode" bordered :column="1" class="mb-4">
      <a-descriptions-item
        :label="$t('lifecycle.mainMapping')"
        data-testid="lifecycle-main-mapping"
      >
        {{ oldNode.mainIp }} → {{ original?.mainIp }}
      </a-descriptions-item>
    </a-descriptions>
    <a-empty
      v-if="oldNode && !original?.additionalIps?.length"
      :description="$t('lifecycle.noAdditionalIPs')"
      data-testid="lifecycle-no-ips"
    />
    <Form />
  </Drawer>
</template>
