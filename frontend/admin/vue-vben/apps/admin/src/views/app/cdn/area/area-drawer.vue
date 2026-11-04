<script setup lang="ts">
import type { CdnArea } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { fetchCdnArea, useCreateCdnArea, useUpdateCdnArea } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const original = ref<CdnArea>();
const selected = ref<CdnArea>();
const error = ref('');
const create = useCreateCdnArea();
const update = useUpdateCdnArea();
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'name',
      component: 'Input',
      label: $t('cdn.name'),
      rules: 'required',
      componentProps: { 'data-testid': 'area-name', maxlength: 100 },
    },
    {
      fieldName: 'enabled',
      component: 'Switch',
      label: $t('nodes.enabled'),
      defaultValue: true,
      componentProps: { 'data-testid': 'area-enabled' },
    },
    {
      fieldName: 'isOverseas',
      component: 'Switch',
      label: $t('l2.isOverseas'),
      defaultValue: false,
      componentProps: { 'data-testid': 'area-is-overseas' },
    },
    {
      fieldName: 'l2ProbePort',
      component: 'InputNumber',
      label: $t('nodes.probePort'),
      rules: 'required',
      defaultValue: 80,
      componentProps: {
        min: 1,
        max: 65_535,
        precision: 0,
        'data-testid': 'area-probe-port',
      },
    },
    {
      fieldName: 'sort',
      component: 'InputNumber',
      label: $t('nodes.sort'),
      defaultValue: 0,
      componentProps: { min: 0, max: 4_294_967_295, precision: 0 },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) {
      selected.value = drawer.getData<{ row?: CdnArea }>()?.row;
      void load();
    }
  },
});
async function load() {
  error.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    original.value = selected.value?.id
      ? await fetchCdnArea(selected.value.id)
      : undefined;
    await form.setValues(
      original.value
        ? {
            name: original.value.name,
            enabled: original.value.enabled,
            isOverseas: original.value.isOverseas ?? false,
            l2ProbePort: original.value.l2ProbePort,
            sort: original.value.sort,
          }
        : { enabled: true, isOverseas: false, l2ProbePort: 80, sort: 0 },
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
  if (!validation.valid) return;
  drawer.setState({ loading: true });
  try {
    const values = await form.getValues();
    if (original.value?.id && original.value.revision) {
      const row = original.value;
      const changed = Object.fromEntries(
        ['name', 'enabled', 'isOverseas', 'l2ProbePort', 'sort']
          .filter((key) => values[key] !== row[key as keyof CdnArea])
          .map((key) => [key, values[key]]),
      );
      if (Object.keys(changed).length > 0)
        await update.mutateAsync({
          id: row.id!,
          revision: row.revision!,
          values: changed,
        });
    } else if (selected.value) {
      return;
    } else {
      await create.mutateAsync(values);
    }
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('nodes.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    :title="$t(selected ? 'nodes.editArea' : 'nodes.createArea')"
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="area-drawer-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }} </a-button>
      </template>
    </a-alert>
    <Form />
  </Drawer>
</template>
