<script setup lang="ts">
import type { CheckoutTarget } from './display';

import type { VbenFormSchema } from '#/adapter/form';
import type { PackagePurchaseResult, PackageReview } from '#/api';

import { computed, ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  changedPackageQuote,
  normalizeUserPackageName,
  usePackageCheckout,
  useUserDates,
} from '#/api';
import { $t } from '#/locales';

import { checkoutSelection, dnsStatus, reportPackageError } from './display';

const emit = defineEmits<{ saved: [result: PackagePurchaseResult] }>();

// 金额按字符串处理（不转浮点）：至少保留 2 位小数，去掉多余的尾随 0，如 1.000000 → 1.00。
function money(value?: string) {
  if (!value) return '0.00';
  const [whole = '0', fraction = ''] = value.split('.');
  const trimmed = fraction.replace(/0+$/, '').padEnd(2, '0');
  return `${whole}.${trimmed}`;
}

const dates = useUserDates();

const target = shallowRef<CheckoutTarget>();
const review = shallowRef<PackageReview>();
const result = shallowRef<PackagePurchaseResult>();
const action = usePackageCheckout();
const pending = computed(() => action.pending());
const error = ref('');
const priceChanged = ref(false);
const quoting = ref(false);
const buying = ref(false);
let epoch = 0;

const [Form, form] = useVbenForm({ schema: [], showDefaultActions: false });
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !quoting.value && !buying.value,
  onOpenChange(open) {
    const current = ++epoch;
    if (!open) return;
    target.value = drawer.getData<{ target?: CheckoutTarget }>().target;
    review.value = pending.value;
    result.value = undefined;
    priceChanged.value = false;
    error.value = '';
    drawer.setState({ loading: false });
    if (target.value) void prepareForm(target.value, current);
  },
  showConfirmButton: false,
});
const formLoading = drawer.useStore((state) => state.loading);

async function prepareForm(selection: CheckoutTarget, current: number) {
  drawer.setState({ loading: true });
  try {
    await form.resetForm();
    if (current !== epoch) return;
    const schema: VbenFormSchema[] = [
      {
        component: 'Select',
        componentProps: {
          'data-testid': 'user-purchase-choice',
          options: selection.choices.map((choice) => ({
            label:
              choice.price === undefined
                ? choice.label
                : `${choice.label} · ${choice.price} USDT`,
            value: choice.value,
          })),
        },
        fieldName: 'choice',
        label: $t(
          selection.category === 'MARKETING_CATEGORY_NEW' ||
            selection.category === 'MARKETING_CATEGORY_RENEW'
            ? 'packages.period'
            : 'packages.pack',
        ),
        rules: 'selectRequired',
      },
      {
        component: 'Input',
        componentProps: { 'data-testid': 'user-purchase-coupon' },
        fieldName: 'couponCode',
        label: $t('packages.coupon'),
      },
    ];
    if (selection.category === 'MARKETING_CATEGORY_NEW') {
      schema.push({
        component: 'Input',
        componentProps: { 'data-testid': 'user-purchase-name' },
        fieldName: 'name',
        label: $t('packages.optionalName'),
      });
    }
    form.setState({ schema });
    if (selection.choices.length === 1) {
      await form.setFieldValue('choice', selection.choices[0]?.value);
    }
  } catch (error_) {
    const message = reportPackageError(error_, 'packages.loadFailed');
    if (current === epoch) error.value = message;
  } finally {
    if (current === epoch) drawer.setState({ loading: false });
  }
}

async function requestQuote() {
  const selected = target.value;
  if (!selected || quoting.value || buying.value || formLoading.value) return;
  if (pending.value) {
    review.value = pending.value;
    return;
  }
  error.value = '';
  quoting.value = true;
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const fields = await form.getValues();
    const choice = selected.choices.find(
      (option) => option.value === fields.choice,
    );
    if (!choice) {
      error.value = $t('packages.errors.invalid');
      return;
    }
    const selection = checkoutSelection(
      selected,
      choice,
      fields.couponCode ?? '',
    );
    const name =
      selected.category === 'MARKETING_CATEGORY_NEW'
        ? normalizeUserPackageName(fields.name ?? '', true)
        : undefined;
    const quote = await action.quote(selection);
    review.value = {
      choice: choice.label,
      name: name || undefined,
      quote,
      selection,
      target: selected.name,
    };
  } catch (error_) {
    error.value = reportPackageError(error_, 'packages.quoteFailed');
  } finally {
    quoting.value = false;
  }
}

function edit() {
  review.value = undefined;
  priceChanged.value = false;
  error.value = '';
}

async function confirm() {
  const reviewed = review.value;
  if (!reviewed || buying.value) return;
  error.value = '';
  buying.value = true;
  try {
    const saved = await action.checkout(reviewed);
    result.value = saved;
    edit();
    emit('saved', saved);
    notification.success({ message: $t('packages.purchased') });
  } catch (error_) {
    const message = reportPackageError(error_, 'packages.checkoutFailed');
    if (pending.value) {
      review.value = pending.value;
      error.value = $t('packages.errors.pending');
      return;
    }
    try {
      const replacement = changedPackageQuote(error_);
      if (replacement) {
        review.value = { ...reviewed, quote: replacement };
        priceChanged.value = true;
        return;
      }
      error.value = message;
    } catch (error_) {
      edit();
      error.value = reportPackageError(error_, 'packages.errors.quoteInvalid');
    }
  } finally {
    buying.value = false;
  }
}
</script>

<template>
  <Drawer
    class="w-[min(620px,100vw)]"
    :cancel-text="$t('packages.close')"
    :title="$t('packages.checkout')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      data-testid="user-purchase-error"
      :message="error"
      type="error"
    />
    <a-alert
      v-if="priceChanged"
      class="mb-4"
      data-testid="user-purchase-price-changed"
      :message="$t('packages.errors.changed')"
      type="warning"
    />
    <template v-if="result">
      <a-alert
        class="mb-4"
        data-testid="user-purchase-success"
        :message="$t('packages.purchased')"
        type="success"
      />
      <a-descriptions bordered size="small" :column="1">
        <a-descriptions-item :label="$t('packages.orderNo')">
          {{ result.order?.orderNo }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.packageName')">
          {{ result.package?.name }}
        </a-descriptions-item>
        <a-descriptions-item
          v-if="result.package?.expiresAt"
          :label="$t('packages.expiresAt')"
        >
          {{ dates.format(result.package.expiresAt) }}
        </a-descriptions-item>
        <a-descriptions-item label="CNAME">
          <code>{{ result.package?.cnameFqdn }}</code>
          <a-tag class="ml-2">{{ dnsStatus(result.package?.dnsStatus) }}</a-tag>
        </a-descriptions-item>
      </a-descriptions>
    </template>
    <template v-else-if="review">
      <a-alert
        v-if="pending && !buying && !error"
        class="mb-4"
        :message="$t('packages.errors.pending')"
        type="info"
      />
      <a-descriptions
        bordered
        size="small"
        :column="1"
        data-testid="user-purchase-quote"
      >
        <a-descriptions-item :label="$t('packages.packageName')">
          {{ review.name || review.target }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.choice')">
          {{ review.choice }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.original')">
          {{ money(review.quote.originalAmount) }} {{ review.quote.currency }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.marketingDiscount')">
          {{ money(review.quote.marketingDiscountAmount) }}
          {{ review.quote.currency }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.couponDiscount')">
          {{ money(review.quote.couponDiscountAmount) }}
          {{ review.quote.currency }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.payable')">
          <strong data-testid="user-purchase-payable">
            {{ money(review.quote.payableAmount) }} {{ review.quote.currency }}
          </strong>
        </a-descriptions-item>
      </a-descriptions>
      <p class="text-muted-foreground my-4">
        {{ $t('packages.confirmHint') }}
      </p>
      <a-space>
        <a-button v-if="target && !pending" :disabled="buying" @click="edit">
          {{ $t('packages.edit') }}
        </a-button>
        <a-button
          data-testid="user-purchase-confirm"
          :loading="buying"
          type="primary"
          @click="confirm"
        >
          {{
            $t(
              pending && !buying
                ? 'packages.retryCheckout'
                : 'packages.confirm',
            )
          }}
        </a-button>
      </a-space>
    </template>
    <Form v-show="target && !review && !result && !formLoading" />
    <a-button
      v-if="target && !review && !result && !formLoading"
      data-testid="user-purchase-quote-request"
      :loading="quoting"
      type="primary"
      @click="requestQuote"
    >
      {{ $t('packages.quote') }}
    </a-button>
  </Drawer>
</template>
