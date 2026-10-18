<script setup lang="ts">
import type { CdnUserGroup } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { fetchCdnGroup, useCreateCdnGroup, useUpdateCdnGroup } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const create = useCreateCdnGroup();
const update = useUpdateCdnGroup();
const original = ref<CdnUserGroup>();
const state = ref<{ create: boolean; row?: CdnUserGroup }>({ create: true });
const error = ref('');
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'name',
      component: 'Input',
      label: $t('cdn.name'),
      rules: 'required',
      componentProps: { 'data-testid': 'group-name' },
    },
    {
      fieldName: 'remark',
      component: 'Textarea',
      label: $t('cdn.remark'),
      componentProps: { 'data-testid': 'group-remark' },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) {
      state.value = drawer.getData();
      void load();
    }
  },
});
async function load() {
  error.value = '';
  drawer.setState({ loading: true });
  try {
    await form.resetForm();
    original.value = state.value.create
      ? undefined
      : await fetchCdnGroup(state.value.row?.id || '');
    await form.setValues(
      original.value
        ? { name: original.value.name, remark: original.value.remark }
        : {},
    );
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function save() {
  const checked = await form.validate();
  if (!checked.valid) return;
  error.value = '';
  try {
    drawer.setState({ loading: true });
    const values = await form.getValues();
    if (state.value.create) await create.mutateAsync(values);
    else if (original.value?.id && original.value.revision) {
      const row = original.value;
      const changed = Object.fromEntries(
        ['name', 'remark']
          .filter(
            (key) =>
              String(values[key] ?? '') !==
              String(row[key as keyof CdnUserGroup] ?? ''),
          )
          .map((key) => [key, values[key] ?? '']),
      );
      if (Object.keys(changed).length > 0)
        await update.mutateAsync({
          id: row.id!,
          revision: row.revision!,
          values: changed,
        });
    }
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>

<template>
  <Drawer
    :title="$t(state.create ? 'cdn.createGroup' : 'cdn.editGroup')"
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="group-drawer-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>

    <Form />
  </Drawer>
</template>
