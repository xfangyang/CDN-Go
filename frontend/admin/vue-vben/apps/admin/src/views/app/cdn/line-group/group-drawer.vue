<script setup lang="ts">
import type { CdnArea, CdnLineGroup } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAreas,
  fetchL2Configs,
  fetchLineGroup,
  PaginationQuery,
  useCreateLineGroup,
  useUpdateLineGroup,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const original = ref<CdnLineGroup>();
const selected = ref<CdnLineGroup>();
const error = ref('');
const create = useCreateLineGroup();
const update = useUpdateLineGroup();
const [Form, form] = useVbenForm({ showDefaultActions: false, schema: [] });
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) {
      selected.value = drawer.getData<{ row?: CdnLineGroup }>().row;
      void load();
    } else {
      original.value = undefined;
    }
  },
});
async function load() {
  drawer.setState({ loading: true, showConfirmButton: false });
  error.value = '';
  try {
    await form.resetForm();
    original.value = selected.value?.id
      ? await fetchLineGroup(selected.value.id)
      : undefined;
    form.setState({
      schema: [
        {
          fieldName: 'name',
          component: 'Input',
          label: $t('cdn.name'),
          rules: 'required',
          componentProps: { maxlength: 128, 'data-testid': 'line-name' },
        },
        {
          fieldName: 'areaId',
          component: 'ApiSelect',
          label: $t('lines.area'),
          rules: 'selectRequired',
          componentProps: {
            api: () => fetchCdnAreas(new PaginationQuery({})),
            afterFetch: (response: { items?: CdnArea[] }) =>
              (response.items || []).map((area) => ({
                value: area.id,
                label: area.name,
              })),
            showSearch: true,
            filterOption: true,
            'data-testid': 'line-area',
          },
        },
        {
          fieldName: 'resolveLabel',
          component: 'Input',
          label: $t('lines.label'),
          componentProps: {
            disabled: !!original.value,
            maxlength: 63,
            placeholder: $t('lines.randomLabel'),
            'data-testid': 'line-label',
          },
        },
        {
          fieldName: 'l2ConfigId',
          component: 'ApiSelect',
          label: $t('lines.l2'),
          defaultValue: '0',
          componentProps: {
            api: () => fetchL2Configs(new PaginationQuery({ orderBy: ['id'] })),
            afterFetch: (response: {
              items?: { id?: string; name?: string }[];
            }) => [
              { value: '0', label: $t('lines.noL2') },
              ...(response.items || []).map((item) => ({
                value: item.id,
                label: `${item.name} (${item.id})`,
              })),
            ],
            showSearch: true,
            optionFilterProp: 'label',
            'data-testid': 'line-l2',
          },
        },
        {
          fieldName: 'sort',
          component: 'InputNumber',
          label: $t('lines.sort'),
          defaultValue: 0,
          componentProps: { min: 0, max: 4_294_967_295, precision: 0 },
        },
        {
          fieldName: 'remark',
          component: 'Textarea',
          label: $t('lines.remark'),
          componentProps: { maxlength: 4096 },
        },
      ],
    });
    await form.setValues({
      l2ConfigId: '0',
      ...(original.value || { sort: 0 }),
    });
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('lines.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function save() {
  const checked = await form.validate();
  if (!checked.valid) return;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const values = await form.getValues();
    const data: Record<string, unknown> = {
      name: values.name,
      areaId: values.areaId,
      l2ConfigId: values.l2ConfigId || '0',
      sort: values.sort || 0,
      remark: values.remark || '',
    };
    if (original.value?.id && original.value.revision) {
      const row = original.value;
      const changed = Object.fromEntries(
        Object.entries(data).filter(
          ([key, value]) => value !== row[key as keyof CdnLineGroup],
        ),
      );
      if (Object.keys(changed).length > 0)
        await update.mutateAsync({
          id: row.id!,
          revision: row.revision!,
          values: changed,
        });
    } else {
      await create.mutateAsync({
        ...data,
        resolveLabel: values.resolveLabel || '',
      });
    }
    notification.success({ message: $t('lines.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('lines.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    :title="$t(selected ? 'lines.edit' : 'lines.create')"
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="line-drawer-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <Form />
  </Drawer>
</template>
