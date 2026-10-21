<script setup lang="ts">
import type { CdnNodeIP } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { useUpdateCdnNodeIP } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const row = ref<CdnNodeIP>();
const error = ref('');
const update = useUpdateCdnNodeIP();
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'enabled',
      component: 'Switch',
      label: $t('nodes.enabled'),
      componentProps: { 'data-testid': 'ip-enabled' },
    },
    {
      fieldName: 'sort',
      component: 'InputNumber',
      label: $t('nodes.sort'),
      componentProps: { min: 0, max: 4_294_967_295, precision: 0 },
    },
    {
      fieldName: 'remark',
      component: 'Textarea',
      label: $t('cdn.remark'),
      componentProps: { maxlength: 2000, 'data-testid': 'ip-remark' },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) {
      row.value = drawer.getData<{ row: CdnNodeIP }>().row;
      error.value = '';
      void form.setValues({
        enabled: row.value.enabled,
        sort: row.value.sort,
        remark: row.value.remark,
      });
    }
  },
});
async function save() {
  if (!row.value?.nodeId || !row.value.id || !row.value.revision) return;
  drawer.setState({ loading: true });
  try {
    const values = await form.getValues();
    const changed = Object.fromEntries(
      ['enabled', 'sort', 'remark']
        .filter((key) => values[key] !== row.value?.[key as keyof CdnNodeIP])
        .map((key) => [key, values[key]]),
    );
    if (Object.keys(changed).length > 0)
      await update.mutateAsync({
        nodeId: row.value.nodeId,
        id: row.value.id,
        revision: row.value.revision,
        values: changed,
      });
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
  <Drawer :title="row?.ip" :confirm-text="$t('cdn.save')">
    <a-alert v-if="error" type="error" :message="error" />
    <Form />
  </Drawer>
</template>
