<script setup lang="ts">
import type { CdnPackageGroup, CdnPackagePlan } from '#/api';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAreas,
  fetchLineGroups,
  fetchPackageGroups,
  fetchRootDomains,
  PaginationQuery,
  useCreatePackageGroup,
  useCreatePackagePlan,
  useUpdatePackageGroup,
  useUpdatePackagePlan,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

type EditorData = {
  kind: 'groups' | 'plans';
  row?: CdnPackageGroup | CdnPackagePlan;
};
const selection = ref<EditorData>({ kind: 'plans' });
const isGroup = computed(() => selection.value.kind === 'groups');
const edit = computed(() => !!selection.value.row?.id);
const error = ref('');
const createGroup = useCreatePackageGroup();
const createPlan = useCreatePackagePlan();
const updateGroup = useUpdatePackageGroup();
const updatePlan = useUpdatePackagePlan();
const [Form, form] = useVbenForm({ showDefaultActions: false, schema: [] });

function inputs() {
  return [
    {
      fieldName: 'name',
      component: 'Input' as const,
      label: $t('cdn.name'),
      rules: 'required' as const,
      componentProps: { maxlength: 128, 'data-testid': 'package-name' },
    },
    {
      fieldName: 'sort',
      component: 'InputNumber' as const,
      label: $t('packages.sort'),
      componentProps: { min: 0, max: 4_294_967_295, precision: 0 },
    },
  ];
}

function lookup(
  field:
    'areaId' | 'backupLineGroupId' | 'groupId' | 'lineGroupId' | 'rootDomainId',
  fetch: (query: PaginationQuery) => Promise<unknown>,
  labelField: 'domain' | 'name' = 'name',
) {
  const optional = field === 'backupLineGroupId';
  return {
    fieldName: field,
    label: $t(`packages.${field}`),
    component: 'ApiSelect' as const,
    rules: optional ? undefined : ('selectRequired' as const),
    componentProps: {
      api: () => fetch(new PaginationQuery({ orderBy: [labelField, 'id'] })),
      afterFetch: (response: {
        items?: { domain?: string; id?: string; name?: string }[];
      }) =>
        (response.items || []).map((item) => ({
          value: item.id,
          label: item[labelField],
        })),
      showSearch: true,
      optionFilterProp: 'label',
      allowClear: optional,
      'data-testid': `package-${field}`,
    },
  };
}
const counters = [
  'connectionLimit',
  'websiteLimit',
  'domainLimit',
  'rootDomainLimit',
  'nonstdPortLimit',
  'streamPortLimit',
  'certLimit',
] as const;
const features = [
  'customCcAllowed',
  'websocket',
  'http3',
  'waf',
  'l2',
] as const;
const decimals = [
  'trafficQuotaBytes',
  'bandwidthLimitBps',
  'priceMonth',
  'priceQuarter',
  'priceYear',
] as const;
function planSchema() {
  return [
    ...inputs(),
    {
      fieldName: 'description',
      label: $t('packages.description'),
      component: 'Textarea' as const,
    },
    lookup('groupId', fetchPackageGroups),
    lookup('areaId', fetchCdnAreas),
    lookup('lineGroupId', fetchLineGroups),
    lookup('backupLineGroupId', fetchLineGroups),
    lookup('rootDomainId', fetchRootDomains, 'domain'),
    {
      fieldName: 'saleScope',
      label: $t('packages.saleScope'),
      component: 'Select' as const,
      rules: 'selectRequired' as const,
      componentProps: {
        options: [
          { value: 'PACKAGE_SALE_SCOPE_PUBLIC', label: $t('packages.public') },
          {
            value: 'PACKAGE_SALE_SCOPE_ASSIGNED',
            label: $t('packages.assigned'),
          },
        ],
        'data-testid': 'package-scope',
      },
    },
    ...counters.map((field) => ({
      fieldName: field,
      label: $t(`packages.${field}`),
      component: 'InputNumber' as const,
      componentProps: {
        min: 0,
        max: 4_294_967_295,
        precision: 0,
        'data-testid': `package-${field}`,
      },
    })),
    ...decimals.map((field) => ({
      fieldName: field,
      label: $t(`packages.${field}`),
      component: 'Input' as const,
      componentProps: {
        inputmode: 'decimal',
        'data-testid': `package-${field}`,
      },
    })),
    ...features.map((field) => ({
      fieldName: field,
      label: $t(`packages.${field}`),
      component: 'Switch' as const,
    })),
  ];
}
function groupValues(row?: Partial<CdnPackageGroup>) {
  return {
    name: row?.name?.trim() ?? '',
    sort: row?.sort ?? 0,
    visible: row?.visible ?? true,
  };
}
function planValues(row?: Partial<CdnPackagePlan>) {
  return {
    name: row?.name?.trim() ?? '',
    sort: row?.sort ?? 0,
    description: row?.description ?? '',
    groupId: row?.groupId,
    areaId: row?.areaId,
    lineGroupId: row?.lineGroupId,
    backupLineGroupId: row?.backupLineGroupId || undefined,
    rootDomainId: row?.rootDomainId,
    saleScope: row?.saleScope ?? ('PACKAGE_SALE_SCOPE_PUBLIC' as const),
    trafficQuotaBytes: row?.trafficQuotaBytes?.trim() || '0',
    bandwidthLimitBps: row?.bandwidthLimitBps?.trim() || '0',
    connectionLimit: row?.connectionLimit ?? 0,
    websiteLimit: row?.websiteLimit ?? 0,
    domainLimit: row?.domainLimit ?? 0,
    rootDomainLimit: row?.rootDomainLimit ?? 0,
    nonstdPortLimit: row?.nonstdPortLimit ?? 0,
    streamPortLimit: row?.streamPortLimit ?? 0,
    certLimit: row?.certLimit ?? 0,
    priceMonth: row?.priceMonth?.trim() ?? '',
    priceQuarter: row?.priceQuarter?.trim() ?? '',
    priceYear: row?.priceYear?.trim() ?? '',
    customCcAllowed: row?.customCcAllowed ?? false,
    websocket: row?.websocket ?? false,
    http3: row?.http3 ?? false,
    waf: row?.waf ?? false,
    l2: row?.l2 ?? false,
  };
}
function differences<T extends Record<string, unknown>>(
  before: T,
  after: T,
): Partial<T> {
  return Object.fromEntries(
    Object.entries(after).filter(([key, value]) => before[key] !== value),
  ) as Partial<T>;
}

const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  async onOpenChange(open) {
    if (!open) return;
    selection.value = drawer.getData<EditorData>();
    error.value = '';
    await form.resetForm();
    form.setState({
      schema: isGroup.value
        ? [
            ...inputs(),
            {
              fieldName: 'visible',
              label: $t('packages.visible'),
              component: 'Switch',
            },
          ]
        : planSchema(),
    });
    await form.setValues(
      isGroup.value
        ? groupValues(selection.value.row)
        : planValues(selection.value.row),
    );
  },
});

async function save() {
  const { valid } = await form.validate();
  if (!valid) return;
  drawer.setState({ confirmLoading: true });
  error.value = '';
  try {
    const row = selection.value.row;
    const values = await form.getValues();
    if (isGroup.value) {
      const next = groupValues(values);
      if (row?.id && row.revision) {
        const changed = differences(groupValues(row), next);
        if (Object.keys(changed).length > 0)
          await updateGroup.mutateAsync({
            id: row.id,
            revision: row.revision,
            values: changed,
          });
      } else {
        await createGroup.mutateAsync(next);
      }
    } else {
      const next = planValues(values);
      if (row?.id && row.revision) {
        const changed = differences(planValues(row), next);
        if (Object.keys(changed).length > 0)
          await updatePlan.mutateAsync({
            id: row.id,
            revision: row.revision,
            values: changed,
          });
      } else {
        await createPlan.mutateAsync(next);
      }
    }
    notification.success({ message: $t('packages.saved') });
    drawer.close();
  } catch (error_) {
    const failure = safeCdnRequestError(error_);
    console.error(failure);
    error.value = failure.message || $t('packages.saveFailed');
  } finally {
    drawer.setState({ confirmLoading: false });
  }
}
</script>

<template>
  <Drawer
    class="w-[min(720px,100vw)]"
    :confirm-text="$t('cdn.save')"
    :title="
      $t(
        isGroup
          ? edit
            ? 'packages.editGroup'
            : 'packages.createGroup'
          : edit
            ? 'packages.editPlan'
            : 'packages.createPlan',
      )
    "
  >
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="package-editor-error"
    />
    <p v-if="!isGroup" class="text-muted-foreground mb-4">
      {{ $t('packages.limitHint') }}
      {{ edit ? '' : $t('packages.newPlanHint') }}
    </p>
    <Form />
  </Drawer>
</template>
