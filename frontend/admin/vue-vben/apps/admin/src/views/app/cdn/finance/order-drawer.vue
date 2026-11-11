<script setup lang="ts">
import type { CdnAdminOrder } from '#/api/composables/finance';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { formatDateTime } from '@vben/utils';

import { notification } from 'ant-design-vue';

import {
  fetchFinanceOrder,
  useReviewRecharge,
} from '#/api/composables/finance';
import { $t } from '#/locales';

import {
  displayFinanceAmount,
  financeActionKey,
  financeLabel,
  finishFinanceAction,
  pendingReview,
  reportFinanceError,
  validPositiveFinanceAmount,
} from './display';
import LoadError from './load-error.vue';

const emit = defineEmits<{ saved: [] }>();
const mode = ref<'approve' | 'detail' | 'reject'>('detail');
const id = ref('');
const detail = ref<CdnAdminOrder>();
const order = computed(() => detail.value?.order);
const canReview = computed(
  () =>
    order.value?.status === pendingReview &&
    order.value?.type === 'ORDER_TYPE_RECHARGE',
);
const hash = ref('');
const received = ref('');
const note = ref('');
const loadError = ref('');
const saveError = ref('');
const mutation = useReviewRecharge();
let epoch = 0;

const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !drawer.store.state.confirmLoading,
  onConfirm: save,
  onOpenChange(open) {
    epoch++;
    if (open) {
      const selection = drawer.getData<{
        id: string;
        mode: typeof mode.value;
      }>();
      id.value = selection.id;
      mode.value = selection.mode;
      hash.value = '';
      received.value = '';
      note.value = '';
      void load();
    } else {
      detail.value = undefined;
    }
  },
});

async function load() {
  const current = ++epoch;
  detail.value = undefined;
  loadError.value = '';
  saveError.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const record = await fetchFinanceOrder(id.value);
    if (current !== epoch) return;
    if (!record.order?.id) throw new Error('ORDER_DETAIL_MISSING');
    detail.value = record;
    drawer.setState({
      showConfirmButton: mode.value !== 'detail' && canReview.value,
    });
  } catch (error) {
    const message = reportFinanceError(error, 'finance.loadFailed');
    if (current === epoch) loadError.value = message;
  } finally {
    if (current === epoch) drawer.setState({ loading: false });
  }
}

async function save() {
  if (
    mode.value === 'detail' ||
    drawer.store.state.confirmLoading ||
    !canReview.value
  ) {
    return;
  }
  saveError.value = '';
  const reason = note.value.trim();
  const receivedAmount = received.value.trim();
  const txHash = hash.value.trim().toLowerCase();
  if (mode.value === 'reject' && !reason) {
    saveError.value = $t('finance.reasonRequired');
    return;
  }
  if (
    mode.value === 'approve' &&
    (!/^[0-9a-f]{64}$/.test(txHash) ||
      !validPositiveFinanceAmount(receivedAmount))
  ) {
    saveError.value = $t('finance.approvalInputError');
    return;
  }
  drawer.setState({ confirmLoading: true });
  let close = false;
  try {
    if (mode.value === 'approve') {
      const request = { id: id.value, note: reason, receivedAmount, txHash };
      await mutation.mutateAsync({
        key: financeActionKey('approve', request),
        mode: 'approve',
        request,
      });
      finishFinanceAction('approve', request);
    } else {
      const request = { id: id.value, reason };
      await mutation.mutateAsync({
        key: financeActionKey('reject', request),
        mode: 'reject',
        request,
      });
      finishFinanceAction('reject', request);
    }
    notification.success({ message: $t('finance.saved') });
    emit('saved');
    close = true;
  } catch (error) {
    saveError.value = reportFinanceError(error, 'finance.saveFailed');
  } finally {
    drawer.setState({ confirmLoading: false });
  }
  if (close) drawer.close();
}
</script>

<template>
  <Drawer
    class="w-[min(680px,100vw)]"
    :title="$t(`finance.${mode}`)"
    :confirm-text="
      $t(mode === 'approve' ? 'finance.confirmCredit' : 'finance.confirmReject')
    "
  >
    <LoadError :message="loadError" @retry="load()" />
    <a-alert
      v-if="saveError"
      class="mb-4"
      data-testid="finance-review-save-error"
      :message="saveError"
      type="error"
    />
    <template v-if="order && detail">
      <a-descriptions bordered size="small" :column="1">
        <a-descriptions-item :label="$t('finance.orderNo')">
          {{ order.orderNo }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.customer')">
          {{ detail.userId }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.type')">
          {{ financeLabel(order.type) }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('cdn.status')">
          {{ financeLabel(order.status) }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.paymentMethod')">
          {{ financeLabel(order.paymentMethod) }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.originalAmount')">
          {{ displayFinanceAmount(order.originalAmount) }}
          {{ order.currency }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.discountAmount')">
          {{ displayFinanceAmount(order.discountAmount) }}
          {{ order.currency }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.payableAmount')">
          {{ displayFinanceAmount(order.payableAmount) }}
          {{ order.currency }}
        </a-descriptions-item>
        <a-descriptions-item
          v-if="order.receivedAmount"
          :label="$t('finance.receivedAmount')"
        >
          {{ displayFinanceAmount(order.receivedAmount) }}
          {{ order.currency }}
        </a-descriptions-item>
        <a-descriptions-item v-if="order.wallet" :label="$t('finance.address')">
          <div class="break-all">
            {{ order.wallet.address }} ({{ order.wallet.network }})
          </div>
        </a-descriptions-item>
        <a-descriptions-item v-if="order.txHash" :label="$t('finance.txHash')">
          <span class="break-all">{{ order.txHash }}</span>
        </a-descriptions-item>
        <a-descriptions-item
          v-if="order.createdAt"
          :label="$t('finance.createdAt')"
        >
          {{ formatDateTime(order.createdAt) }}
        </a-descriptions-item>
        <a-descriptions-item v-if="order.paidAt" :label="$t('finance.paidAt')">
          {{ formatDateTime(order.paidAt) }}
        </a-descriptions-item>
        <a-descriptions-item
          v-if="detail.reviewedBy"
          :label="$t('finance.reviewer')"
        >
          {{ detail.reviewedBy }}
        </a-descriptions-item>
        <a-descriptions-item
          v-if="order.reviewedAt"
          :label="$t('finance.reviewedAt')"
        >
          {{ formatDateTime(order.reviewedAt) }}
        </a-descriptions-item>
        <a-descriptions-item
          v-if="detail.reviewNote && !order.rejectionReason"
          :label="$t('finance.reviewNote')"
        >
          {{ detail.reviewNote }}
        </a-descriptions-item>
        <a-descriptions-item
          v-if="order.rejectionReason"
          :label="$t('finance.reason')"
        >
          {{ order.rejectionReason }}
        </a-descriptions-item>
        <a-descriptions-item v-if="detail.remark" :label="$t('finance.remark')">
          {{ detail.remark }}
        </a-descriptions-item>
      </a-descriptions>
      <div v-if="mode !== 'detail' && canReview" class="mt-4 space-y-3">
        <a-alert
          :message="
            $t(
              mode === 'approve' ? 'finance.approveHelp' : 'finance.rejectHelp',
            )
          "
          type="warning"
        />
        <template v-if="mode === 'approve'">
          <label class="block" for="finance-confirmed-hash">{{
            $t('finance.confirmedHash')
          }}</label>
          <a-input
            id="finance-confirmed-hash"
            v-model:value="hash"
            :maxlength="64"
            autocomplete="off"
          />
          <label class="block" for="finance-received-amount">{{
            $t('finance.receivedAmount')
          }}</label>
          <a-input
            id="finance-received-amount"
            v-model:value="received"
            inputmode="decimal"
            :maxlength="64"
          />
        </template>
        <label class="block" for="finance-review-note">{{
          $t(mode === 'approve' ? 'finance.reviewNote' : 'finance.reason')
        }}</label>
        <a-textarea
          id="finance-review-note"
          v-model:value="note"
          :maxlength="512"
        />
      </div>
      <a-alert
        v-else-if="mode !== 'detail'"
        class="mt-4"
        type="warning"
        :message="$t('finance.reviewUnavailable')"
      />
    </template>
  </Drawer>
</template>
