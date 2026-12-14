<script setup lang="ts">
// M6-05 分组管理: the customer's own labels for websites.
import { ref, watch } from 'vue';

import { Alert, Button, Input, Modal, Popconfirm, Table } from 'ant-design-vue';

import { mySiteApi } from '#/api';
import { $t } from '#/locales';

const emit = defineEmits<{ changed: [] }>();
const open = defineModel<boolean>('open', { required: true });

type Group = { id?: string; name?: string; siteCount?: string };
const groups = ref<Group[]>([]);
const name = ref('');
const editing = ref<Record<string, string>>({});
const error = ref('');
const loading = ref(false);
const columns = [
  { dataIndex: 'name', title: $t('site.groupName') },
  { dataIndex: 'siteCount', title: $t('site.siteCountShort'), width: 100 },
  { dataIndex: 'action', title: $t('site.actions'), width: 180 },
];

async function run(action?: () => Promise<unknown>) {
  error.value = '';
  loading.value = true;
  try {
    if (action) {
      await action();
      emit('changed');
    }
    const response = await mySiteApi.listGroups();
    groups.value = response.items ?? [];
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  } finally {
    loading.value = false;
  }
}
async function create() {
  await run(() => mySiteApi.createGroup(name.value));
  if (!error.value) name.value = '';
}
async function rename(id: string) {
  await run(() => mySiteApi.renameGroup(id, editing.value[id] ?? ''));
  if (!error.value) delete editing.value[id];
}
watch(open, (value) => {
  if (value) void run();
});
</script>

<template>
  <Modal
    v-model:open="open"
    :footer="null"
    :title="$t('site.groups')"
    width="640px"
  >
    <div class="mb-4 flex gap-2" data-testid="site-groups">
      <Input
        v-model:value="name"
        :maxlength="64"
        :placeholder="$t('site.groupName')"
        data-testid="site-group-name"
      />
      <Button
        type="primary"
        :loading="loading"
        data-testid="site-group-create"
        @click="create"
      >
        {{ $t('site.groupCreate') }}
      </Button>
    </div>
    <Alert v-if="error" class="mb-4" type="error" :message="error" />
    <Table
      row-key="id"
      size="small"
      :columns="columns"
      :data-source="groups"
      :loading="loading"
      :pagination="false"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.dataIndex === 'name'">
          <Input
            v-if="editing[record.id] !== undefined"
            v-model:value="editing[record.id]"
            :maxlength="64"
          />
          <span v-else>{{ record.name }}</span>
        </template>
        <template v-else-if="column.dataIndex === 'action'">
          <Button
            v-if="editing[record.id] !== undefined"
            type="link"
            @click="rename(record.id)"
          >
            {{ $t('site.save') }}
          </Button>
          <Button
            v-else
            type="link"
            @click="editing[record.id] = record.name ?? ''"
          >
            {{ $t('site.editShort') }}
          </Button>
          <Popconfirm
            :title="$t('site.confirmDeleteGroup')"
            @confirm="run(() => mySiteApi.removeGroup(record.id))"
          >
            <Button danger type="link">{{ $t('site.delete') }}</Button>
          </Popconfirm>
        </template>
      </template>
    </Table>
  </Modal>
</template>
