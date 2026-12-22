<script setup lang="ts">
import type { SettingField, SettingTarget } from '#/api';

import { computed, ref, watch } from 'vue';

import { useAccess } from '@vben/access';
import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnAreas,
  fetchCdnNodes,
  PaginationQuery,
  parseSettingInput,
  settingPatch,
  settingPreview,
  settingValue,
  useMasterLicense,
  useScopedSetting,
  useUpdateScopedSetting,
} from '#/api';
import { $t, $te } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueLabel } from '#/utils/value-label';

const props = defineProps<{ category: string }>();
const target = ref<SettingTarget>({
  category: props.category,
  scope: 'GLOBAL',
  scopeId: '0',
});
const query = useScopedSetting(target);
const update = useUpdateScopedSetting();
const { hasAccessByCodes } = useAccess();
const license = useMasterLicense();
const editable = computed(
  () =>
    hasAccessByCodes(['cdn:config:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const error = ref('');
const selected = ref<SettingField>();
const preview = ref('');
const sources = computed(() => query.data.value?.sources || {});
const inherited = computed(() => query.data.value?.valuesJson === '{}');
const [ScopeForm] = useVbenForm({
  showDefaultActions: true,
  submitButtonOptions: { content: $t('scoped.load') },
  handleSubmit: async (values) => {
    target.value = {
      category: props.category,
      scope: values.scope,
      scopeId: values.scope === 'GLOBAL' ? '0' : values.scopeId,
    };
  },
  schema: [
    {
      fieldName: 'scope',
      component: 'Select',
      label: $t('scoped.scope'),
      defaultValue: 'GLOBAL',
      rules: 'selectRequired',
      componentProps: {
        options: (props.category === 'RESOURCE'
          ? ['GLOBAL', 'AREA']
          : ['GLOBAL', 'AREA', 'NODE']
        ).map((value) => ({ value, label: $t(`scoped.${value}`) })),
        'data-testid': 'setting-scope',
      },
    },
    {
      fieldName: 'scopeId',
      component: 'ApiSelect',
      label: $t('scoped.target'),
      dependencies: {
        triggerFields: ['scope'],
        if: (values) => values.scope !== 'GLOBAL',
        componentProps: (values) => ({
          params: { scope: values.scope },
          api: () =>
            values.scope === 'AREA'
              ? fetchCdnAreas(new PaginationQuery({}))
              : fetchCdnNodes(new PaginationQuery({})),
          afterFetch: (data: any) =>
            data.items.map((item: any) => ({
              label: `${item.name} (#${item.id})`,
              value: item.id,
            })),
        }),
      },
      rules: 'selectRequired',
      componentProps: { 'data-testid': 'setting-target' },
    },
  ],
});
// 来源形如 DEFAULT、GLOBAL:0、AREA:3。
function sourceName(source: string) {
  const [scope = '', id] = String(source ?? '').split(':');
  const name = valueLabel('source', scope);
  return id && id !== '0' ? `${name} #${id}` : name;
}
interface Row extends SettingField {
  value: unknown;
  source: string;
}
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    pagerConfig: { enabled: false },
    height: 'auto',
    rowConfig: { keyField: 'path' },
    columns: [
      {
        field: 'path',
        title: $t('scoped.field'),
        minWidth: 320,
        slots: { default: 'path' },
      },
      {
        field: 'value',
        title: $t('scoped.effective'),
        minWidth: 200,
        slots: { default: 'value' },
      },
      {
        field: 'source',
        title: $t('scoped.source'),
        formatter: ({ cellValue }: { cellValue: string }) =>
          sourceName(cellValue),
        width: 150,
      },
      {
        field: 'actions',
        title: $t('scoped.actions'),
        width: 210,
        slots: { default: 'actions' },
      },
    ],
  },
});
watch(
  query.data,
  (data) => {
    if (!data) return;
    const fields = JSON.parse(data.schemaJson || '[]') as SettingField[];
    const values = JSON.parse(data.effectiveJson || '{}');
    grid.setGridOptions({
      data: fields.map((field) => ({
        ...field,
        value: settingValue(values, field.path),
        source: sources.value[field.path] || 'DEFAULT',
      })),
    });
  },
  { immediate: true },
);
const [EditForm, form] = useVbenForm({ showDefaultActions: false, schema: [] });
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (!open) selected.value = undefined;
  },
});
// 设置项的中文名；没收录的键原样显示。 / Words for a setting; an unknown key is shown as it is.
function fieldName(path: string) {
  const key = `settingField.${path.replaceAll('.', '__')}`;
  return $te(key) ? $t(key) : path;
}
function display(value: unknown) {
  if (typeof value === 'boolean') return $t(value ? 'nodes.yes' : 'nodes.no');
  return typeof value === 'string' ? value : JSON.stringify(value);
}
async function edit(row: Row) {
  selected.value = row;
  error.value = '';
  let component: 'Input' | 'InputNumber' | 'Select' | 'Switch' | 'Textarea' =
    'Input';
  let value = row.value;
  const componentProps: Record<string, unknown> = {
    'data-testid': 'setting-value',
  };
  switch (row.kind) {
    case 'boolean': {
      component = 'Switch';
      break;
    }
    case 'enum':
    case 'enum_array': {
      component = 'Select';
      componentProps.options = row.choices?.map((value) => ({
        value,
        label: value,
      }));
      if (row.kind === 'enum_array') componentProps.mode = 'multiple';

      break;
    }
    case 'html': {
      component = 'Textarea';
      componentProps.rows = 12;

      break;
    }
    case 'integer': {
      component = 'InputNumber';
      Object.assign(componentProps, {
        min: row.min,
        max: row.max,
        step: row.step || 1,
        precision: 0,
      });

      break;
    }
    case 'ports':
    case 'ranges': {
      value = (value as unknown[]).join(',');

      break;
    }
    case 'worker': {
      value = String(value);
      break;
    }
  }
  form.setState({
    schema: [
      {
        fieldName: 'value',
        component,
        label: fieldName(row.path),
        componentProps,
      },
    ],
  });
  drawer.open();
  await form.resetForm();
  await form.setValues({ value });
}
async function save() {
  if (!selected.value || !editable.value || !query.data.value) return;
  drawer.setState({ loading: true });
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const value = parseSettingInput(selected.value, values.value);
    await update.mutateAsync({
      ...target.value,
      revision: query.data.value.revision,
      valuesJson: JSON.stringify(settingPatch(selected.value.path, value)),
      removePaths: [],
    });
    await query.refetch();
    notification.success({ message: $t('scoped.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('scoped.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function inherit(row: Row) {
  if (!query.data.value || !editable.value) return;
  try {
    await update.mutateAsync({
      ...target.value,
      revision: query.data.value.revision,
      valuesJson: '{}',
      removePaths: [row.path],
    });
    await query.refetch();
    notification.success({ message: $t('scoped.saved') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({ message: $t('scoped.failed') });
  }
}
function showPreview(row: Row) {
  preview.value = settingPreview(
    String(row.value || query.data.value?.defaultPages?.[row.path] || ''),
  );
}
</script>
<template>
  <Page auto-content-height>
    <ScopeForm />
    <a-alert
      v-if="query.isPending.value"
      type="info"
      :message="$t('scoped.loading')"
      data-testid="settings-loading"
    />
    <a-alert
      v-else-if="query.isError.value"
      type="error"
      :message="$t('scoped.failed')"
      data-testid="settings-error"
    >
      <template #action>
        <a-button @click="query.refetch()">
          {{ $t('scoped.retry') }}
        </a-button>
      </template>
    </a-alert>
    <template v-else>
      <a-alert
        v-if="inherited"
        type="info"
        :message="$t('scoped.empty')"
        data-testid="settings-empty"
      />
      <a-alert v-if="!editable" type="info" :message="$t('scoped.readonly')" />
      <Grid data-testid="scoped-settings">
        <template #path="{ row }">
          <span>{{ fieldName(row.path) }}</span>
          <a-typography-text
            v-if="fieldName(row.path) !== row.path"
            type="secondary"
            class="ml-2"
          >
            {{ row.path }}
          </a-typography-text>
        </template>
        <template #value="{ row }">
          <a-typography-text :ellipsis="true" :title="display(row.value)">
            {{
              display(row.value) ||
              (row.source === 'DEFAULT'
                ? $t('scoped.unset')
                : $t('scoped.explicitEmpty'))
            }}
          </a-typography-text>
        </template>
        <template #actions="{ row }">
          <a-space>
            <a-button
              v-if="editable"
              type="link"
              :data-testid="`edit-${row.path}`"
              @click="edit(row)"
            >
              {{ $t('scoped.edit') }}
            </a-button>
            <a-popconfirm
              v-if="
                editable && row.source === `${target.scope}:${target.scopeId}`
              "
              :title="$t('scoped.inheritConfirm')"
              @confirm="inherit(row)"
            >
              <a-button type="link" :data-testid="`inherit-${row.path}`">
                {{ $t('scoped.inherit') }}
              </a-button>
            </a-popconfirm>
            <a-button
              v-if="category === 'ERROR_PAGE'"
              type="link"
              @click="showPreview(row)"
            >
              {{ $t('scoped.preview') }}
            </a-button>
          </a-space>
        </template>
      </Grid>
    </template>
    <Drawer :title="selected?.path || $t('scoped.edit')">
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="setting-edit-error"
      /><EditForm />
    </Drawer>
    <a-modal
      :open="!!preview"
      :title="$t('scoped.preview')"
      :footer="null"
      @cancel="preview = ''"
    >
      <iframe
        :title="$t('scoped.preview')"
        sandbox=""
        referrerpolicy="no-referrer"
        :srcdoc="preview"
        class="h-96 w-full"
        data-testid="error-page-preview"
      ></iframe>
    </a-modal>
  </Page>
</template>
