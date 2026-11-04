<script setup lang="ts">
import type { CdnL2Config } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  changedCdnFields,
  fetchCdnAreas,
  fetchL2Config,
  l2LoadMethodOptions,
  l2ModeOptions,
  PaginationQuery,
  useCreateL2Config,
  useUpdateL2Config,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const original = ref<CdnL2Config>();
const selected = ref<CdnL2Config>();
const error = ref('');
let epoch = 0;
const create = useCreateL2Config();
const update = useUpdateL2Config();
const [Form, form] = useVbenForm({ showDefaultActions: false, schema: [] });
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    epoch++;
    if (open) {
      selected.value = drawer.getData<{ row?: CdnL2Config }>().row;
      void load();
    } else original.value = undefined;
  },
});
async function load() {
  const current = ++epoch;
  error.value = '';
  original.value = undefined;
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const [row, areas] = await Promise.all([
      selected.value?.id ? fetchL2Config(selected.value.id) : undefined,
      fetchCdnAreas(new PaginationQuery({ orderBy: ['sort', 'id'] })),
    ]);
    if (current !== epoch) return;
    original.value = row;
    await form.resetForm();
    form.setState({
      schema: [
        {
          fieldName: 'name',
          component: 'Input',
          label: $t('cdn.name'),
          rules: 'required',
          componentProps: { maxlength: 128, 'data-testid': 'l2-config-name' },
        },
        {
          fieldName: 'areaId',
          component: 'Select',
          label: $t('l2.area'),
          rules: 'selectRequired',
          componentProps: {
            options: (areas.items || []).map((area) => ({
              value: area.id,
              label: `${area.name} (${area.id})`,
            })),
            showSearch: true,
            optionFilterProp: 'label',
            'data-testid': 'l2-config-area',
          },
        },
        {
          fieldName: 'mode',
          component: 'Select',
          label: $t('l2.mode'),
          rules: 'selectRequired',
          componentProps: {
            options: l2ModeOptions,
            'data-testid': 'l2-config-mode',
          },
        },
        {
          fieldName: 'loadMethod',
          component: 'Select',
          label: $t('l2.loadMethod'),
          rules: 'selectRequired',
          componentProps: {
            options: l2LoadMethodOptions,
            'data-testid': 'l2-config-load-method',
          },
        },
      ],
    });
    await form.setValues(
      row ?? {
        mode: 'L2_MODE_CACHE_ONLY',
        loadMethod: 'L2_LOAD_METHOD_ROUND_ROBIN',
      },
    );
    if (current === epoch) drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === epoch) error.value = $t('l2.failed');
  } finally {
    if (current === epoch) drawer.setState({ loading: false });
  }
}
async function save() {
  const checked = await form.validate();
  if (!checked.valid) return;
  if (selected.value && !original.value) return;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const values = await form.getValues();
    const data = {
      name: values.name.trim(),
      areaId: values.areaId,
      mode: values.mode,
      loadMethod: values.loadMethod,
    };
    const row = original.value;
    if (row?.id && row.revision) {
      const changed = changedCdnFields(row, data);
      if (Object.keys(changed).length > 0)
        await update.mutateAsync({
          id: row.id,
          revision: row.revision,
          values: changed,
        });
    } else if (selected.value) {
      return;
    } else {
      await create.mutateAsync(data);
    }
    notification.success({ message: $t('l2.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.writeFailed');
    drawer.setState({ showConfirmButton: false });
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    :title="$t(selected ? 'l2.editConfig' : 'l2.createConfig')"
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      class="mb-3"
      type="error"
      :message="error"
      data-testid="l2-config-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('l2.reload') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      class="mb-3"
      type="info"
      :message="$t('l2.modeHint')"
      :description="$t('l2.crossAreaHint')"
    />
    <Form />
  </Drawer>
</template>
