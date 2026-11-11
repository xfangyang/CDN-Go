<script setup lang="ts">
import type { AssignPeriod } from './purchase-display';

import type { VbenFormSchema } from '#/adapter/form';
import type {
  CdnAdminPackagePurchaseResult,
  CdnCustomer,
  CdnPackageAssignRequest,
  CdnPackagePlan,
} from '#/api';

import { computed, ref, shallowRef, watch } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { useQuery } from '@tanstack/vue-query';
import { refDebounced } from '@vueuse/core';
import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnCustomers,
  fetchPackagePlans,
  PaginationQuery,
  useAssignUserPackage,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import {
  assignPeriodLabel,
  assignPeriods,
  isAssignPeriod,
  periodPrice,
  reportPurchaseError,
  validPackageId,
} from './purchase-display';
import PurchaseResult from './purchase-result.vue';

type Review = {
  customer: string;
  period: AssignPeriod;
  plan: string;
  request: CdnPackageAssignRequest;
};

const emit = defineEmits<{ saved: [] }>();
const { hasAccessByCodes } = useAccess();
const browsePlans = hasAccessByCodes(['cdn:package:view']);
const browseCustomers = hasAccessByCodes(['cdn:customer:view']);
const selectedPlan = shallowRef<CdnPackagePlan>();
const selectedCustomer = shallowRef<CdnCustomer>();
const planSearch = ref('');
const customerSearch = ref('');
const planFilter = refDebounced(planSearch, 250);
const customerFilter = refDebounced(customerSearch, 250);
const review = shallowRef<Review>();
const result = shallowRef<CdnAdminPackagePurchaseResult>();
const ready = ref(false);
const error = ref('');
const assign = useAssignUserPackage();
let epoch = 0;

const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !drawer.store.state.confirmLoading,
  onConfirm: submit,
  onOpenChange(open) {
    epoch++;
    if (open) void prepare();
  },
});
const isOpen = drawer.useStore((state) => state.isOpen);
const saving = drawer.useStore((state) => state.confirmLoading);
const plans = useQuery({
  enabled: computed(() => isOpen.value && browsePlans),
  queryKey: ['assignPackagePlans', planFilter],
  queryFn: () =>
    fetchPackagePlans(
      new PaginationQuery({
        formValues: { enabled: true, name: planFilter.value },
        orderBy: ['name', 'id'],
        paging: { page: 1, pageSize: 40 },
      }),
    ),
  retry: false,
});
const customers = useQuery({
  enabled: computed(() => isOpen.value && browseCustomers),
  queryKey: ['assignPackageCustomers', customerFilter],
  queryFn: () =>
    fetchCdnCustomers(
      new PaginationQuery({
        formValues: { username: customerFilter.value },
        orderBy: ['id'],
        paging: { page: 1, pageSize: 40 },
      }),
    ),
  retry: false,
});
watch(plans.error, logLookupError);
watch(customers.error, logLookupError);

function logLookupError(error: unknown) {
  if (error) console.error(safeCdnRequestError(error));
}

function lookupLabel(id?: string, name?: string) {
  return name ? `${name} (#${id})` : (id ?? '');
}

const planOptions = computed(() => {
  const options = (plans.data.value?.items ?? []).filter(
    (plan) => plan.id && plan.enabled,
  );
  const current = selectedPlan.value;
  if (
    !planFilter.value &&
    current?.id &&
    current.enabled &&
    !options.some(({ id }) => id === current.id)
  ) {
    options.unshift(current);
  }
  return options;
});
const customerOptions = computed(() =>
  (customers.data.value?.items ?? []).filter((customer) => customer.userId),
);
const planField: VbenFormSchema = browsePlans
  ? {
      component: 'Select',
      componentProps: () => ({
        filterOption: false,
        loading: plans.isFetching.value,
        notFoundContent: $t(
          plans.isFetching.value
            ? 'package-purchase.loadingOptions'
            : 'package-purchase.noPlans',
        ),
        onSearch: (value: string) => {
          planSearch.value = value.trim();
        },
        options: planOptions.value.map(({ id, name }) => ({
          label: lookupLabel(id, name),
          value: id,
        })),
        placeholder: $t('package-purchase.searchPlan'),
        showSearch: true,
        'data-testid': 'package-assign-plan',
      }),
      fieldName: 'planId',
      label: $t('package-purchase.plan'),
      rules: 'selectRequired',
    }
  : {
      component: 'Input',
      componentProps: {
        inputmode: 'numeric',
        'data-testid': 'package-assign-plan-id',
      },
      description: $t('package-purchase.planIdHint'),
      fieldName: 'planId',
      label: $t('soldPackages.planId'),
      rules: 'required',
    };
const customerField: VbenFormSchema = browseCustomers
  ? {
      component: 'Select',
      componentProps: () => ({
        filterOption: false,
        loading: customers.isFetching.value,
        notFoundContent: $t(
          customers.isFetching.value
            ? 'package-purchase.loadingOptions'
            : 'package-purchase.noCustomers',
        ),
        onSearch: (value: string) => {
          customerSearch.value = value.trim();
        },
        options: customerOptions.value.map(({ userId, username }) => ({
          label: lookupLabel(userId, username),
          value: userId,
        })),
        placeholder: $t('package-purchase.searchCustomer'),
        showSearch: true,
        'data-testid': 'package-assign-customer',
      }),
      fieldName: 'userId',
      label: $t('packages.customer'),
      rules: 'selectRequired',
    }
  : {
      component: 'Input',
      componentProps: {
        inputmode: 'numeric',
        'data-testid': 'package-assign-customer-id',
      },
      description: $t('package-purchase.customerIdHint'),
      fieldName: 'userId',
      label: $t('package-purchase.customerId'),
      rules: 'required',
    };
const [Form, form] = useVbenForm({
  handleValuesChange({ planId, userId }) {
    if (!ready.value) return;
    if (selectedPlan.value?.id !== planId) {
      selectedPlan.value = planOptions.value.find((plan) => plan.id === planId);
    }
    if (selectedCustomer.value?.userId !== userId) {
      selectedCustomer.value = customerOptions.value.find(
        (customer) => customer.userId === userId,
      );
    }
  },
  schema: [
    planField,
    customerField,
    {
      component: 'Select',
      componentProps: () => ({
        options: assignPeriods.map((value) => ({
          label: periodLabel(value, selectedPlan.value),
          value,
        })),
        'data-testid': 'package-assign-period',
      }),
      fieldName: 'period',
      label: $t('package-purchase.period'),
      rules: 'selectRequired',
    },
    {
      component: 'Input',
      componentProps: { maxlength: 128, 'data-testid': 'package-assign-name' },
      description: $t('package-purchase.nameHint'),
      fieldName: 'name',
      label: $t('cdn.name'),
    },
  ],
  showDefaultActions: false,
});

function periodLabel(period: AssignPeriod, plan?: CdnPackagePlan) {
  const label = assignPeriodLabel(period);
  return plan && !plan[periodPrice[period]]
    ? $t('package-purchase.unpricedPeriod', { period: label })
    : label;
}

const unpricedAssignedPeriod = computed(() => {
  const period = review.value?.period;
  const snapshot = result.value?.package?.package?.snapshot;
  return !browsePlans && period && snapshot && !snapshot[periodPrice[period]]
    ? $t('package-purchase.unpricedPeriod', {
        period: assignPeriodLabel(period),
      })
    : '';
});

async function prepare() {
  const current = epoch;
  const initial = drawer.getData<{ plan?: CdnPackagePlan }>().plan;
  review.value = undefined;
  result.value = undefined;
  ready.value = false;
  error.value = '';
  planSearch.value = '';
  customerSearch.value = '';
  selectedCustomer.value = undefined;
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    if (current !== epoch) return;
    selectedPlan.value = initial;
    if (initial?.id) await form.setValues({ planId: initial.id });
    if (current === epoch) ready.value = true;
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === epoch) error.value = $t('package-purchase.loadFailed');
  } finally {
    if (current === epoch) {
      drawer.setState({ loading: false, showConfirmButton: ready.value });
    }
  }
}

async function submit() {
  if (!ready.value || saving.value || result.value) return;
  drawer.setState({ confirmLoading: true });
  error.value = '';
  try {
    if (!review.value) {
      const { valid } = await form.validate();
      if (!valid) return;
      const values = await form.getValues();
      const planId = String(values.planId ?? '').trim();
      const userId = String(values.userId ?? '').trim();
      const period: unknown = values.period;
      if (
        !validPackageId(planId) ||
        !validPackageId(userId, 4_294_967_295n) ||
        !isAssignPeriod(period)
      ) {
        error.value = $t('package-purchase.invalidAssignment');
        return;
      }
      const name = String(values.name ?? '').trim() || undefined;
      review.value = {
        customer: lookupLabel(userId, selectedCustomer.value?.username),
        period,
        plan: lookupLabel(planId, selectedPlan.value?.name),
        request: { name, period, planId, userId },
      };
      return;
    }
    result.value = await assign.mutateAsync(review.value.request);
    drawer.setState({ showConfirmButton: false });
    notification.success({ message: $t('package-purchase.assignSuccess') });
    emit('saved');
  } catch (error_) {
    error.value = reportPurchaseError(error_);
  } finally {
    drawer.setState({ confirmLoading: false });
  }
}

function edit() {
  review.value = undefined;
  error.value = '';
}
</script>

<template>
  <Drawer
    class="w-[min(620px,100vw)]"
    :confirm-text="
      $t(review ? 'package-purchase.confirmAssign' : 'package-purchase.review')
    "
    :title="$t('package-purchase.assign')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      :message="error"
      data-testid="package-assign-error"
      type="error"
    >
      <template v-if="!ready" #action>
        <a-button @click="prepare()">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <template v-if="ready && !review">
      <a-alert
        v-if="plans.isError.value"
        class="mb-4"
        data-testid="package-assign-plan-error"
        :message="$t('package-purchase.loadPlansFailed')"
        type="error"
      >
        <template #action>
          <a-button @click="plans.refetch()">{{ $t('cdn.retry') }}</a-button>
        </template>
      </a-alert>
      <a-alert
        v-if="customers.isError.value"
        class="mb-4"
        data-testid="package-assign-customer-error"
        :message="$t('package-purchase.loadCustomersFailed')"
        type="error"
      >
        <template #action>
          <a-button @click="customers.refetch()">
            {{ $t('cdn.retry') }}
          </a-button>
        </template>
      </a-alert>
    </template>
    <Form v-show="ready && !review" />
    <template v-if="result">
      <PurchaseResult mode="assign" :result="result" />
      <a-alert
        v-if="unpricedAssignedPeriod"
        class="mt-3"
        :message="unpricedAssignedPeriod"
        type="info"
      />
    </template>
    <template v-else-if="review">
      <a-alert
        class="mb-4"
        type="warning"
        :message="$t('package-purchase.assignConfirmHint')"
      />
      <a-descriptions
        bordered
        size="small"
        :column="1"
        data-testid="package-assign-review"
      >
        <a-descriptions-item :label="$t('package-purchase.plan')">
          {{ review.plan }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.customer')">
          {{ review.customer }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('package-purchase.period')">
          {{ periodLabel(review.period, selectedPlan) }}
        </a-descriptions-item>
        <a-descriptions-item v-if="review.request.name" :label="$t('cdn.name')">
          {{ review.request.name }}
        </a-descriptions-item>
      </a-descriptions>
      <a-button class="mt-4" :disabled="saving" @click="edit()">
        {{ $t('package-purchase.edit') }}
      </a-button>
    </template>
  </Drawer>
</template>
