<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type {
  MarketingEntry,
  MarketingKind,
} from '#/api/composables/marketing';

import { ref, shallowRef } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { fetchCdnGroups } from '#/api/composables/customer';
import {
  fetchMarketingEntry,
  useSaveMarketingEntry,
} from '#/api/composables/marketing';
import { fetchPackagePlans } from '#/api/composables/package-plan';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';

import {
  categories,
  categoryName,
  discounts,
  periods,
  reportMarketingError,
} from './marketing-display';
import {
  marketingFormValues,
  marketingSaveValues,
  supportsBillingPeriod,
} from './marketing-fields';

const { kind } = defineProps<{ kind: MarketingKind }>();
const emit = defineEmits<{ saved: [] }>();
const isRule = kind === 'rules';
const scopeField = isRule ? 'userGroupIds' : 'planIds';
const { hasAccessByCodes } = useAccess();
const canBrowseScope = !isRule || hasAccessByCodes(['cdn:user-group:view']);
const scopeHint = isRule ? 'marketing.userGroupsHint' : 'marketing.plansHint';
const fetchScope = isRule ? fetchCdnGroups : fetchPackagePlans;
const id = ref<string>();
const original = shallowRef<MarketingEntry>();
const loadError = ref('');
const writeError = ref('');
const save = useSaveMarketingEntry(kind);
let loadGeneration = 0;

const categoryOptions = categories.map((value) => ({
  label: categoryName(value),
  value,
}));
const ruleFields: VbenFormSchema[] = [
  {
    component: 'Input',
    fieldName: 'name',
    label: $t('cdn.name'),
    rules: 'required',
    componentProps: { maxlength: 128, 'data-testid': 'marketing-rule-name' },
  },
  {
    component: 'Select',
    fieldName: 'category',
    label: $t('marketing.category'),
    rules: 'selectRequired',
    componentProps: {
      options: categoryOptions,
      'data-testid': 'marketing-rule-category',
    },
  },
  {
    component: 'Select',
    fieldName: 'duration',
    label: $t('marketing.duration'),
    dependencies: {
      if: (values) => supportsBillingPeriod(values.category),
      triggerFields: ['category'],
    },
    componentProps: {
      options: periods.map((value) => ({
        label: $t(`marketing.periods.${value}`),
        value,
      })),
      'data-testid': 'marketing-rule-duration',
    },
  },
  {
    component: 'InputNumber',
    fieldName: 'priority',
    label: $t('marketing.priority'),
    description: $t('marketing.priorityHint'),
    componentProps: {
      class: 'w-full',
      min: -2_147_483_648,
      max: 2_147_483_647,
      precision: 0,
    },
  },
];
const couponFields: VbenFormSchema[] = [
  {
    component: 'Input',
    fieldName: 'code',
    label: $t('marketing.code'),
    description: $t('marketing.codeHint'),
    rules: 'required',
    componentProps: { 'data-testid': 'marketing-coupon-code' },
  },
  {
    component: 'Select',
    fieldName: 'categories',
    label: $t('marketing.category'),
    description: $t('marketing.categoriesHint'),
    componentProps: {
      allowClear: true,
      mode: 'multiple',
      options: categoryOptions,
      placeholder: $t('marketing.allCategories'),
      'data-testid': 'marketing-coupon-categories',
    },
  },
  {
    component: 'Input',
    fieldName: 'minAmount',
    label: $t('marketing.minAmount'),
    description: $t('marketing.minAmountHint'),
    componentProps: {
      inputmode: 'decimal',
      'data-testid': 'marketing-coupon-minAmount',
    },
  },
  ...(['totalLimit', 'perUserLimit'] as const).map((field): VbenFormSchema => ({
    component: 'Input',
    fieldName: field,
    label: $t(`marketing.${field}`),
    description: $t('marketing.limitHint'),
    componentProps: {
      inputmode: 'numeric',
      'data-testid': `marketing-coupon-${field}`,
    },
  })),
];
const editFields: VbenFormSchema[] = [
  ...(isRule ? ruleFields : couponFields),
  {
    component: 'Select',
    fieldName: scopeField,
    label: $t(isRule ? 'marketing.userGroups' : 'marketing.plans'),
    description: $t(canBrowseScope ? scopeHint : 'marketing.userGroupIdsHint'),
    componentProps: {
      allowClear: true,
      mode: canBrowseScope ? 'multiple' : 'tags',
      optionFilterProp: 'label',
      placeholder: $t(
        isRule ? 'marketing.allUserGroups' : 'marketing.allPlans',
      ),
      showSearch: true,
      'data-testid': `marketing-${scopeField}`,
    },
  },
  {
    component: 'Select',
    fieldName: 'discountType',
    label: $t('marketing.discountType'),
    rules: 'selectRequired',
    componentProps: {
      options: discounts.map((value) => ({
        label: $t(`marketing.discounts.${value}`),
        value,
      })),
      'data-testid': 'marketing-discount-type',
    },
  },
  {
    component: 'Input',
    fieldName: 'discountValue',
    label: $t('marketing.discountValue'),
    description: $t('marketing.discountHint'),
    rules: 'required',
    componentProps: {
      inputmode: 'decimal',
      'data-testid': 'marketing-discount-value',
    },
  },
  ...(['startsAt', 'endsAt'] as const).map((field): VbenFormSchema => ({
    component: 'DatePicker',
    fieldName: field,
    label: $t(`marketing.${field}`),
    rules: 'required',
    componentProps: {
      class: 'w-full',
      format: 'YYYY-MM-DD HH:mm:ss',
      showTime: true,
      valueFormat: 'YYYY-MM-DD HH:mm:ss',
    },
  })),
];
const enabledField: VbenFormSchema = {
  component: 'Switch',
  fieldName: 'enabled',
  label: $t('cdn.active'),
  componentProps: { 'data-testid': 'marketing-enabled' },
};
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: editFields,
});
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !drawer.store.state.confirmLoading,
  onConfirm: submit,
  onOpenChange(open) {
    if (open) {
      id.value = drawer.getData<{ id?: string }>().id;
      original.value = undefined;
      void load();
    } else {
      loadGeneration++;
    }
  },
});
const drawerLoading = drawer.useStore((state) => state.loading);

async function load() {
  const generation = ++loadGeneration;
  const editId = id.value;
  loadError.value = '';
  writeError.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const lookup = new PaginationQuery({
      fieldMask: isRule ? undefined : 'id,name',
      orderBy: ['name', 'id'],
    });
    const [row, scope] = await Promise.all([
      editId ? fetchMarketingEntry(kind, editId) : undefined,
      canBrowseScope ? fetchScope(lookup) : undefined,
    ]);
    if (generation !== loadGeneration) return;
    if (editId && (!row?.id || !row.revision)) {
      throw new Error('MARKETING_REVISION_MISSING');
    }
    await form.resetForm();
    if (generation !== loadGeneration) return;
    const choices =
      scope?.items?.flatMap(({ id, name }) =>
        id ? [{ label: `${name ?? ''} (#${id})`, value: id }] : [],
      ) ??
      (row && 'userGroupIds' in row
        ? (row.userGroupIds?.map((id) => ({ label: id, value: id })) ?? [])
        : []);
    form.setState({
      schema: editId ? editFields : [...editFields, enabledField],
    });
    form.updateSchema([
      {
        fieldName: scopeField,
        componentProps: { options: choices },
      },
    ]);
    await form.setValues({
      ...marketingFormValues(kind, row),
      ...(editId ? {} : { enabled: true }),
    });
    if (generation === loadGeneration) {
      original.value = row;
      drawer.setState({ showConfirmButton: true });
    }
  } catch (error) {
    const message = reportMarketingError(
      error,
      $t('marketing.loadEditorFailed'),
    );
    if (generation === loadGeneration) loadError.value = message;
  } finally {
    if (generation === loadGeneration) drawer.setState({ loading: false });
  }
}

async function submit() {
  if (
    drawer.store.state.confirmLoading ||
    !drawer.store.state.showConfirmButton
  ) {
    return;
  }
  drawer.setState({ confirmLoading: true });
  writeError.value = '';
  let close = false;
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const raw = await form.getValues();
    const row = original.value;
    const values = marketingSaveValues(kind, raw, row);
    if (values.userGroupIds?.some((id) => !/^\d+$/.test(id))) {
      writeError.value = $t('marketing.invalidUserGroupIds');
      return;
    }
    const key =
      row?.id && row.revision
        ? { id: row.id, revision: row.revision }
        : undefined;
    if (!key || Object.keys(values).length > 0) {
      await save.mutateAsync(
        key
          ? { key, values }
          : { values: { ...values, enabled: raw.enabled !== false } },
      );
      notification.success({ message: $t('cdn.saved') });
      emit('saved');
    }
    close = true;
  } catch (error) {
    writeError.value = reportMarketingError(error, $t('cdn.failed'));
  } finally {
    drawer.setState({ confirmLoading: false });
  }
  if (close) drawer.close();
}
</script>

<template>
  <Drawer
    class="w-[min(680px,100vw)]"
    :confirm-text="$t('cdn.save')"
    :description="$t('marketing.windowHint')"
    :title="$t(`marketing.${kind}.${id ? 'edit' : 'create'}`)"
  >
    <a-alert
      v-if="loadError"
      class="mb-4"
      type="error"
      :message="loadError"
      data-testid="marketing-editor-load-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="writeError"
      class="mb-4"
      type="error"
      :message="writeError"
      data-testid="marketing-editor-write-error"
    />
    <Form v-show="!loadError && !drawerLoading" />
  </Drawer>
</template>
