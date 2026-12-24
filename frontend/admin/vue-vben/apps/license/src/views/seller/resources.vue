<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';

import { computed, onMounted, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCustomerOptions,
  fetchLicenseOptions,
  fetchResource,
  fetchSellerOptions,
  fetchTemplateOptions,
  issueActivationCode,
  licenseAction,
  PaginationQuery,
  saveResource,
  sellerApi,
  useSellerAuth,
} from '#/api';
import PageHeader from '#/components/ui/page-header.vue';
import StatusChip from '#/components/ui/status-chip.vue';
import ValidityTrack from '#/components/ui/validity-track.vue';
import { $t, $te } from '#/locales';

import ActivationCodePanel from '../account/activation-code-panel.vue';
import { actionColumn, columnWidth, type GridColumn } from '../columns';
import { formatCell, formatIds } from './format';

const props = defineProps<{ resource: string }>();
const codePanel = ref<InstanceType<typeof ActivationCodePanel>>();
const mode = ref(props.resource);
const store = useSellerAuth();
const error = ref(false);
const empty = ref(false);
const original = ref<Record<string, unknown>>();
const action = ref('');
const options = ref<{ label: string; value: string }[]>([]);
// 角色的权限点、账号的角色：编号 → 名称。 / Names behind the ID lists.
const idNames = ref<Record<string, string>>({});
const customerNames = ref<Record<string, string>>({});
const module = computed(
  () =>
    ({
      customers: 'customer',
      'payment-wallets': 'payment_wallet',
      'store-packages': 'store_package',
      'store-accounts': 'store_account',
      templates: 'template',
      licenses: 'license',
      permissions: 'permission',
      roles: 'permission',
      accounts: 'permission',
    })[mode.value] || 'permission',
);
const writable = computed(() =>
  [
    'accounts',
    'customers',
    'licenses',
    'payment-wallets',
    'roles',
    'store-packages',
    'templates',
  ].includes(mode.value),
);
const fields: Record<string, string[]> = {
  'payment-wallets': ['name', 'currency', 'network', 'address', 'enabled'],
  'store-packages': ['name', 'templateId', 'price', 'currency', 'enabled'],

  customers: ['name', 'email', 'notes'],
  templates: [
    'name',
    'durationDays',
    'nodeLimit',
    'graceDays',
    'offlineLeaseHours',
    'features',
    'enabled',
  ],
  licenses: ['customerId', 'templateId'],
  roles: ['code', 'name', 'permissionIds'],
  accounts: ['username', 'enabled', 'roleIds', 'initialPassword'],
};
const columns: Record<string, string[]> = {
  'payment-wallets': [
    'id',
    'name',
    'currency',
    'network',
    'address',
    'enabled',
    'revision',
  ],
  'store-packages': [
    'id',
    'name',
    'templateId',
    'price',
    'currency',
    'enabled',
    'revision',
  ],
  'store-accounts': ['id', 'accountId', 'email', 'customerId', 'totpEnabled'],

  customers: ['id', 'name', 'email', 'notes', 'revision'],
  templates: [
    'id',
    'name',
    'durationDays',
    'nodeLimit',
    'graceDays',
    'offlineLeaseHours',
    'enabled',
    'revision',
  ],
  licenses: [
    'id',
    'customerId',
    'status',
    'nodeLimit',
    'durationDays',
    'validFrom',
    'expiresAt',
    'deploymentId',
    'boundIp',
    'bindingGeneration',
    'revision',
  ],
  'check-events': [
    'id',
    'licenseId',
    'result',
    'sourceIp',
    'nodeCount',
    'siteCount',
    'masterVersion',
    'createdAt',
  ],
  'change-logs': [
    'id',
    'licenseId',
    'action',
    'actorId',
    'reason',
    'details',
    'createdAt',
  ],
  permissions: ['id', 'code', 'name'],
  roles: ['id', 'code', 'name', 'permissionIds', 'revision'],
  accounts: [
    'id',
    'username',
    'enabled',
    'mustChangePassword',
    'totpConfigured',
    'roleIds',
    'revision',
  ],
};
function dataColumns(value: string): GridColumn[] {
  return (columns[value] || []).flatMap((field): GridColumn | GridColumn[] => {
    const column = {
      field,
      title: $t(`seller.${field}`),
      minWidth: columnWidth(field),
    };
    if (field.endsWith('At') || field === 'validFrom') {
      return { ...column, formatter: 'formatDateTime' };
    }
    if (field.endsWith('Ids')) {
      return {
        ...column,
        minWidth: 280,
        showOverflow: 'tooltip' as const,
        formatter: ({ cellValue }: { cellValue: unknown }) =>
          formatIds(cellValue, idNames.value),
      };
    }
    if (value === 'licenses' && field === 'customerId') {
      return {
        ...column,
        minWidth: 160,
        formatter: ({ cellValue }: { cellValue: unknown }) => {
          const name = customerNames.value[String(cellValue)];
          return name ? `${name} (#${cellValue})` : String(cellValue ?? '');
        },
      };
    }
    if (value === 'permissions' && field === 'name') {
      // 预置权限点的名称就是编码本身。 / Built-in points are named by their code.
      return {
        ...column,
        formatter: ({
          cellValue,
          row,
        }: {
          cellValue: unknown;
          row: { code?: string };
        }) => {
          const key = `permissionName.${String(row.code ?? '')
            .replace('cdn:license_', '')
            .replace(':', '__')}`;
          return cellValue === row.code && $te(key)
            ? $t(key)
            : String(cellValue ?? '');
        },
      };
    }
    const text = {
      ...column,
      formatter: ({ cellValue }: { cellValue: unknown }) =>
        formatCell(field, cellValue),
    };
    if (field === 'status' || field === 'result') {
      const chip = { ...text, slots: { default: field } };
      // 授权列表在状态后面加有效期进度。 / The term sits next to the status.
      return value === 'licenses'
        ? [
            chip,
            {
              field: 'validity',
              title: $t('seller.validity'),
              minWidth: 200,
              slots: { default: 'validity' },
            },
          ]
        : chip;
    }
    return text;
  });
}
function gridColumns(value: string) {
  // 只读页面没有操作列。 / Read-only lists have no action column.
  const operations: Record<string, number> = {
    accounts: 100,
    customers: 100,
    licenses: 400,
    'payment-wallets': 100,
    roles: 100,
    'store-packages': 100,
    templates: 100,
  };
  const width = operations[value];
  return [...dataColumns(value), ...(width ? [actionColumn(width)] : [])];
}
async function loadIdNames(kind: string) {
  if (kind !== 'roles' && kind !== 'accounts') return;
  try {
    const list = await fetchSellerOptions(kind);
    idNames.value = Object.fromEntries(list.map((o) => [o.value, o.label]));
  } catch (error_) {
    // 名称取不到时列表仍显示编号。 / The list falls back to IDs.
    console.error('[SellerNames]', error_);
    idNames.value = {};
  }
}
async function loadCustomerNames(items: { customerId?: string }[]) {
  const ids = [...new Set(items.map((item) => item.customerId || ''))].filter(
    Boolean,
  );
  if (mode.value !== 'licenses' || ids.length === 0) return;
  try {
    const list = await fetchResource(
      'customers',
      new PaginationQuery({
        paging: { page: 1, pageSize: ids.length },
        formValues: { id__in: ids },
      }),
    );
    customerNames.value = Object.fromEntries(
      ((list.items || []) as { id?: string; name?: string }[]).map((item) => [
        String(item.id),
        item.name || '',
      ]),
    );
  } catch (error_) {
    // 没有客户查看权限时仍显示编号。 / The list falls back to IDs.
    console.error('[SellerCustomerNames]', error_);
    customerNames.value = {};
  }
}
function searchLabel(value: string) {
  if (['change-logs', 'check-events', 'licenses'].includes(value)) {
    return $t('seller.pickLicense');
  }
  return $t(value === 'accounts' ? 'seller.username' : 'seller.name');
}
const [Grid, grid] = useVbenVxeGrid({
  formOptions: {
    showCollapseButton: false,
    schema: [
      ['change-logs', 'check-events', 'licenses'].includes(mode.value)
        ? {
            fieldName: 'licenseId',
            component: 'EntitySelect',
            componentProps: { load: fetchLicenseOptions },
            label: searchLabel(mode.value),
          }
        : {
            fieldName: 'name',
            component: 'Input',
            label: searchLabel(mode.value),
          },
    ],
  },
  gridOptions: {
    pagerConfig: { pageSize: 10 },
    columns: gridColumns(mode.value),
    proxyConfig: {
      ajax: {
        query: async (
          { page }: { page: { currentPage: number; pageSize: number } },
          values: Record<string, unknown>,
        ) => {
          error.value = false;
          try {
            let formValues = values;
            if (mode.value === 'licenses' && values.licenseId)
              formValues = { id: values.licenseId };
            if (mode.value === 'accounts' && values.name)
              formValues = { username: values.name };
            const result = await fetchResource(
              mode.value,
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                formValues,
                orderBy: ['-id'],
              }),
            );
            empty.value = !result.items?.length;
            if (!empty.value) {
              await loadIdNames(mode.value);
              await loadCustomerNames(
                (result.items ?? []) as { customerId?: string }[],
              );
            }
            return result;
          } catch (error_) {
            console.error('[SellerList]', error_);
            error.value = true;
            throw error_;
          }
        },
      },
    },
  },
});
const references: Record<
  string,
  { label: string; load: typeof fetchCustomerOptions } | undefined
> = {
  customerId: { label: 'seller.pickCustomer', load: fetchCustomerOptions },
  templateId: { label: 'seller.pickTemplate', load: fetchTemplateOptions },
};
function fieldSchema(field: string): VbenFormSchema {
  let rules: VbenFormSchema['rules'] = 'required';
  if (['email', 'features', 'initialPassword', 'notes'].includes(field))
    rules = undefined;
  if (field.endsWith('Ids')) rules = 'selectRequired';
  let component: VbenFormSchema['component'] = 'Input';
  if (field.endsWith('Ids')) component = 'Select';
  if (field === 'enabled') component = 'Switch';
  if (
    ['durationDays', 'graceDays', 'nodeLimit', 'offlineLeaseHours'].includes(
      field,
    )
  )
    component = 'InputNumber';
  if (field === 'initialPassword') component = 'InputPassword';
  let componentProps: Record<string, unknown> = {};
  if (field.endsWith('Ids'))
    componentProps = {
      mode: 'multiple',
      options: options.value,
      showSearch: true,
      optionFilterProp: 'label',
    };
  if (field === 'currency' || field === 'network')
    componentProps = { readonly: true };
  // 引用别的记录时按名称搜索着选。 / References are picked by name.
  const reference = references[field];
  if (reference) {
    component = 'EntitySelect';
    componentProps = { load: reference.load };
  }
  if (['code', 'username'].includes(field))
    componentProps = { disabled: !!original.value };
  componentProps['data-testid'] = `seller-field-${field}`;
  return {
    fieldName: field,
    label: $t(reference?.label ?? `seller.${field}`),
    rules: reference ? 'selectRequired' : rules,
    component,
    componentProps,
    dependencies:
      field === 'initialPassword'
        ? { triggerFields: [], show: () => !original.value }
        : undefined,
  };
}
const schema = computed<VbenFormSchema[]>(() =>
  (fields[mode.value] || [])
    .filter((field) => field !== 'initialPassword' || !original.value)
    .map((field) => fieldSchema(field)),
);
const [Form, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: schema.value,
});
const [Drawer, drawer] = useVbenDrawer({
  title: $t('seller.edit'),
  confirmText: $t('seller.confirm'),
  onConfirm: async () => {
    const valid = await form.validate();
    if (!valid.valid) return;
    drawer.setState({ confirmLoading: true, loading: true });
    try {
      const values = await form.getValues();
      await saveResource(mode.value, values, original.value);
      await drawer.close();
      notification.success({ message: $t('seller.success') });
      await grid.reload();
    } catch (error_) {
      console.error('[SellerSave]', error_);
      notification.error({ message: $t('seller.failed') });
    } finally {
      drawer.setState({ confirmLoading: false, loading: false });
    }
  },
});
async function edit(row?: Record<string, unknown>) {
  original.value = row;
  try {
    if (mode.value === 'roles' || mode.value === 'accounts') {
      options.value = await fetchSellerOptions(mode.value);
    }
  } catch (error_) {
    console.error('[SellerOptions]', error_);
    notification.error({ message: $t('seller.failed') });
    return;
  }
  form.setState({ schema: schema.value });
  drawer.setState({ title: $t(row ? 'seller.edit' : 'seller.create') });
  drawer.open();
  await form.resetForm();
  let defaults: Record<string, unknown> = {
    enabled: true,
    currency: 'USDT',
    network: 'TRC20',
  };
  if (mode.value === 'templates')
    defaults = {
      durationDays: 30,
      nodeLimit: 1,
      graceDays: 7,
      offlineLeaseHours: 72,
      enabled: true,
    };
  if (row)
    defaults = {
      ...row,
      features: Array.isArray(row.features)
        ? row.features.join(',')
        : row.features,
    };
  await form.setValues(defaults);
}
function actionSchema(name: string): VbenFormSchema[] {
  const fields: VbenFormSchema[] = [
    {
      fieldName: 'reason',
      component: 'Textarea',
      label: $t('seller.reason'),
      rules: 'required',
    },
  ];
  if (name === 'extend')
    fields.push({
      fieldName: 'days',
      component: 'InputNumber',
      label: $t('seller.days'),
      rules: 'required',
      componentProps: { min: 1 },
    });
  if (name === 'node_limit')
    fields.push({
      fieldName: 'nodeLimit',
      component: 'InputNumber',
      label: $t('seller.nodeLimit'),
      rules: 'required',
      componentProps: { min: 1 },
    });
  return fields;
}
const [ActionForm, actionForm] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: actionSchema(''),
});
const [ActionDrawer, actionDrawer] = useVbenDrawer({
  title: $t('seller.confirmAction'),
  confirmText: $t('seller.confirm'),
  onConfirm: async () => {
    const valid = await actionForm.validate();
    if (!valid.valid) return;
    actionDrawer.setState({ confirmLoading: true, loading: true });
    try {
      const value = await actionForm.getValues();
      if (action.value === 'activation_code') {
        const issued = await issueActivationCode({
          id: original.value?.id as string,
          revision: original.value?.revision as string,
          reason: value.reason,
          days: undefined,
          nodeLimit: undefined,
        });
        await actionDrawer.close();
        codePanel.value?.show(issued.activationCode, issued.expiresAt);
        notification.success({ message: $t('seller.success') });
        return;
      }
      await licenseAction(action.value, {
        id: original.value?.id as string,
        revision: original.value?.revision as string,
        reason: value.reason,
        days: action.value === 'extend' ? value.days : undefined,
        nodeLimit: action.value === 'node_limit' ? value.nodeLimit : undefined,
      });
      await actionDrawer.close();
      notification.success({ message: $t('seller.success') });
      await grid.reload();
    } catch (error_) {
      console.error('[SellerAction]', error_);
      notification.error({ message: $t('seller.failed') });
    } finally {
      actionDrawer.setState({ confirmLoading: false, loading: false });
    }
  },
});
function actions(row: Record<string, unknown>) {
  return [
    'activation_code',
    'extend',
    'suspend',
    'resume',
    'revoke',
    'node_limit',
    'unbind',
  ].filter((name) => {
    if (!store.can(`cdn:license_license:${name}`)) return false;
    if (name === 'unbind') return !!row.bound;
    if (row.status === 'LICENSE_STATUS_REVOKED') return false;
    // 只有正常且未绑定的授权能发激活码。
    if (name === 'activation_code') {
      return row.status === 'LICENSE_STATUS_ACTIVE' && !row.bound;
    }
    if (name === 'resume') return row.status === 'LICENSE_STATUS_SUSPENDED';
    if (name === 'suspend') return row.status === 'LICENSE_STATUS_ACTIVE';
    return true;
  });
}
// 申请激活码不改授权状态，不能套用吊销、解绑的警告。
function warningKey(name: string) {
  return name === 'activation_code'
    ? 'seller.codeWarning'
    : 'seller.actionWarning';
}
async function openAction(name: string, row: Record<string, unknown>) {
  action.value = name;
  actionDrawer.setState({
    title: $t(
      name === 'activation_code'
        ? 'seller.activation_code'
        : 'seller.confirmAction',
    ),
  });
  original.value = row;
  actionForm.setState({ schema: actionSchema(name) });
  actionDrawer.open();
  await actionForm.resetForm();
}
async function switchMode(value: string) {
  mode.value = value;
  grid.formApi.updateSchema([{ fieldName: 'name', label: searchLabel(value) }]);
  await grid.setGridOptions({ columns: gridColumns(value) });
  await grid.reload();
}
async function sync(kind: string) {
  try {
    await (kind === 'apis'
      ? sellerApi.permissionService.SyncApis({})
      : sellerApi.permissionService.SyncMenus({}));
    notification.success({ message: $t('seller.success') });
    await grid.reload();
  } catch (error_) {
    console.error('[SellerSync]', error_);
    notification.error({ message: $t('seller.failed') });
  }
}
onMounted(() => form.setState({ schema: schema.value }));
</script>
<template>
  <Page auto-content-height>
    <ActivationCodePanel ref="codePanel" />
    <div :data-testid="`seller-${mode}`">
      <PageHeader
        :title="$t(`seller.${mode}`)"
        :note="$t(`seller.note_${resource}`)"
      >
        <template v-if="resource === 'permissions'">
          <a-button
            v-if="store.can('cdn:license_permission:manage')"
            @click="sync('apis')"
          >
            {{ $t('seller.syncApis') }}
          </a-button>
          <a-button
            v-if="store.can('cdn:license_permission:manage')"
            @click="sync('menus')"
          >
            {{ $t('seller.syncMenus') }}
          </a-button>
        </template>
        <a-button data-testid="seller-refresh" @click="grid.reload()">
          {{ $t('seller.refresh') }}
        </a-button>
        <a-button
          v-if="
            (writable && store.can(`cdn:license_${module}:create`)) ||
            (['roles', 'accounts'].includes(mode) &&
              store.can('cdn:license_permission:manage'))
          "
          type="primary"
          data-testid="seller-create"
          @click="edit()"
        >
          {{ $t('seller.create') }}
        </a-button>
      </PageHeader>
      <div class="lc-sheet">
        <div v-if="resource === 'permissions'" class="lc-toolbar">
          <a-button
            v-for="tab in ['permissions', 'roles', 'accounts']"
            :key="tab"
            :data-testid="`seller-tab-${tab}`"
            :type="mode === tab ? 'primary' : 'default'"
            :ghost="mode === tab"
            @click="switchMode(tab)"
          >
            {{ $t(`seller.${tab}`) }}
          </a-button>
        </div>
        <a-alert
          v-if="error"
          type="error"
          :message="$t('seller.failed')"
          data-testid="seller-error"
        >
          <template #action>
            <a-button @click="grid.reload()">
              {{ $t('seller.retry') }}
            </a-button>
          </template>
        </a-alert>
        <Grid data-testid="seller-grid">
          <template #empty>
            <a-empty
              v-if="empty && !error"
              :description="$t('seller.empty')"
              data-testid="seller-empty"
            />
          </template>
          <template #status="{ row }">
            <StatusChip
              :value="String(row.status)"
              :label="formatCell('status', row.status)"
            />
          </template>
          <template #result="{ row }">
            <StatusChip
              :value="String(row.result)"
              :label="formatCell('result', row.result)"
            />
          </template>
          <template #validity="{ row }">
            <ValidityTrack
              :from="row.validFrom"
              :to="row.expiresAt"
              :status="row.status"
            />
          </template>
          <template #actions="{ row }">
            <a-button
              class="lc-row-action"
              size="small"
              v-if="
                ([
                  'customers',
                  'templates',
                  'payment-wallets',
                  'store-packages',
                ].includes(mode) &&
                  store.can(`cdn:license_${module}:update`)) ||
                (['roles', 'accounts'].includes(mode) &&
                  store.can('cdn:license_permission:manage'))
              "
              @click="edit(row)"
            >
              {{ $t('seller.edit') }}
            </a-button>
            <a-popconfirm
              v-for="name in mode === 'licenses' ? actions(row) : []"
              :key="name"
              :title="$t(warningKey(name))"
              :ok-text="$t('seller.confirm')"
              :cancel-text="$t('seller.cancel')"
              @confirm="openAction(name, row)"
            >
              <a-button
                class="lc-row-action"
                size="small"
                :danger="name === 'revoke'"
                :data-testid="`license-${name}`"
                :data-license-id="row.id"
              >
                {{ $t(`seller.${name}`) }}
              </a-button>
            </a-popconfirm>
          </template>
        </Grid>
      </div>
    </div>
    <Drawer>
      <Form />
    </Drawer>
    <ActionDrawer>
      <a-alert :message="$t(warningKey(action))" type="warning" class="mb-4" />
      <ActionForm />
    </ActionDrawer>
  </Page>
</template>
