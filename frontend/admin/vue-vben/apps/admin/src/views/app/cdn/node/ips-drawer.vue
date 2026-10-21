<script setup lang="ts">
import type { CdnNode, CdnNodeIP } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { fetchCdnNode, useAddCdnNodeIPs, useDeleteCdnNodeIP } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import IPEditDrawer from './ip-edit-drawer.vue';

const original = ref<CdnNode>();
const selected = ref<CdnNode>();
const error = ref('');
const add = useAddCdnNodeIPs();
const remove = useDeleteCdnNodeIP();
const columns = [
  { key: 'ip', dataIndex: 'ip', title: $t('nodes.ip') },
  { key: 'enabled', dataIndex: 'enabled', title: $t('nodes.enabled') },
  { key: 'sort', dataIndex: 'sort', title: $t('nodes.sort') },
  { key: 'remark', dataIndex: 'remark', title: $t('cdn.remark') },
  { key: 'action', title: $t('cdn.actions') },
];
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'ips',
      component: 'Textarea',
      label: $t('nodes.addIPs'),
      rules: 'required',
      componentProps: {
        placeholder: $t('nodes.onePerLine'),
        'data-testid': 'node-add-ips',
      },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: addIPs,
  onOpenChange(open) {
    if (open) {
      selected.value = drawer.getData<{ row?: CdnNode }>()?.row;
      void load();
    }
  },
});
const [Edit, edit] = useVbenDrawer({
  connectedComponent: IPEditDrawer,
  onOpenChange(open) {
    if (!open) void load();
  },
});
async function load() {
  error.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    original.value = await fetchCdnNode(selected.value?.id || '');
    await form.resetForm();
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('nodes.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function addIPs() {
  const validation = await form.validate();
  if (!validation.valid || !original.value?.id || !original.value.revision)
    return;
  drawer.setState({ loading: true });
  try {
    const values = await form.getValues();
    await add.mutateAsync({
      nodeId: original.value.id,
      revision: original.value.revision,
      ips: String(values.ips)
        .split(/\r?\n/)
        .map((value) => value.trim())
        .filter(Boolean),
    });
    await load();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('nodes.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
function editIP(row: CdnNodeIP) {
  edit.setData({ row });
  edit.open();
}
async function deleteIP(row: CdnNodeIP) {
  if (!row.nodeId || !row.id || !row.revision) return;
  try {
    await remove.mutateAsync({
      nodeId: row.nodeId,
      id: row.id,
      revision: row.revision,
    });
    await load();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('nodes.failed');
  }
}
</script>
<template>
  <Drawer
    class="w-[820px]"
    :title="$t('nodes.additionalIPs')"
    :confirm-text="$t('nodes.addIPs')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="node-ips-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }} </a-button>
      </template>
    </a-alert>
    <a-table
      :columns="columns"
      :data-source="original?.additionalIps"
      :pagination="false"
      row-key="id"
      data-testid="node-ip-table"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.key === 'enabled'">
          <a-tag>
            {{ record.enabled ? $t('nodes.yes') : $t('nodes.no') }}
          </a-tag>
        </template>
        <template v-else-if="column.key === 'action'">
          <a-button
            type="link"
            data-testid="node-ip-edit"
            @click="editIP(record)"
          >
            {{ $t('cdn.edit') }}
          </a-button>
          <a-popconfirm
            :title="$t('cdn.confirmDelete')"
            @confirm="deleteIP(record)"
          >
            <a-button type="link" danger data-testid="node-ip-delete">
              {{ $t('cdn.delete') }}
            </a-button>
          </a-popconfirm>
        </template>
      </template>
    </a-table>
    <Form />
    <Edit />
  </Drawer>
</template>
