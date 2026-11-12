<script setup lang="ts">
import type { UserRechargeAction } from '#/api';

import { computed, onBeforeUnmount, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  awaitingTransfer,
  formatUserFinanceMoney,
  normalizeRechargeHash,
  rechargeOrderType,
  userFinanceErrorMessage,
  userFinanceLabel,
  userFinanceReason,
  userFinanceStatusColor,
  useUserDates,
  useUserFinanceOrder,
  useUserRechargeAction,
} from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

const emit = defineEmits<{ changed: [] }>();
const auth = useUserAuth();
const orderId = ref<string>();
const details = useUserFinanceOrder(orderId);
const dates = useUserDates();
const mutation = useUserRechargeAction();
const error = ref('');
const busy = ref(false);
const order = computed(() => details.data.value);
const awaiting = computed(
  () =>
    order.value?.type === rechargeOrderType &&
    order.value.status === awaitingTransfer,
);
let active = true;
onBeforeUnmount(() => {
  active = false;
});

const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  footer: false,
  onBeforeClose: () => !busy.value,
  onOpenChange(open) {
    error.value = '';
    orderId.value = open ? drawer.getData<{ id: string }>().id : undefined;
  },
});

const [ProofForm, proof] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      component: 'Input',
      componentProps: {
        autocomplete: 'off',
        'data-testid': 'user-recharge-hash',
        maxlength: 128,
      },
      fieldName: 'txHash',
      label: $t('finance.txHash'),
      rules: 'required',
    },
  ],
});

async function submit(kind: 'cancel' | 'proof') {
  const id = order.value?.id;
  if (!id || !awaiting.value || busy.value) return;
  const version = auth.sessionVersion;
  busy.value = true;
  error.value = '';
  try {
    let action: UserRechargeAction = { kind: 'cancel', request: { id } };
    if (kind === 'proof') {
      const { valid } = await proof.validate();
      if (!valid) return;
      const fields = await proof.getValues();
      const txHash = normalizeRechargeHash(fields.txHash);
      if (!txHash) {
        error.value = $t('finance.invalidHash');
        return;
      }
      action = { kind, request: { id, txHash } };
    }
    if (!active || version !== auth.sessionVersion || orderId.value !== id) {
      return;
    }
    await mutation.mutateAsync(action);
    if (!active || version !== auth.sessionVersion || orderId.value !== id) {
      return;
    }
    notification.success({
      message: $t(kind === 'proof' ? 'finance.proofSent' : 'finance.cancelled'),
    });
    emit('changed');
  } catch (error_) {
    console.error(error_);
    if (active && version === auth.sessionVersion && orderId.value === id) {
      error.value = userFinanceErrorMessage(error_, 'finance.saveFailed');
      if (
        userFinanceReason(error_, 'FINANCE_ERROR_REASON_INVALID_ORDER_STATE')
      ) {
        void details.refetch();
      }
    }
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Drawer class="w-[min(650px,100vw)]" :title="$t('finance.detail')">
    <div class="space-y-4" data-testid="user-finance-detail">
      <a-spin
        v-if="details.isPending.value || details.isFetching.value"
        class="block py-8"
        data-testid="user-finance-detail-loading"
        :tip="$t('finance.loading')"
      />
      <a-alert
        v-else-if="details.isError.value"
        data-testid="user-finance-detail-error"
        type="error"
        :message="
          userFinanceErrorMessage(details.error.value, 'finance.detailFailed')
        "
      >
        <template #action>
          <a-button @click="details.refetch()">
            {{ $t('finance.retry') }}
          </a-button>
        </template>
      </a-alert>
      <template v-else-if="order">
        <div class="flex items-center justify-between gap-3">
          <a-tag :color="userFinanceStatusColor(order.status)">
            {{ userFinanceLabel(order.status) }}
          </a-tag>
          <a-button
            data-testid="user-finance-refresh-order"
            :disabled="busy"
            type="link"
            @click="details.refetch()"
          >
            {{ $t('finance.refresh') }}
          </a-button>
        </div>
        <a-alert
          v-if="dates.error.value"
          :message="$t('finance.timeZoneFailed')"
          type="warning"
        >
          <template #action>
            <a-button @click="dates.refetch()">
              {{ $t('finance.retry') }}
            </a-button>
          </template>
        </a-alert>
        <a-descriptions bordered size="small" :column="1">
          <a-descriptions-item :label="$t('finance.orderNo')">
            <span class="break-all">{{ order.orderNo }}</span>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('finance.type')">
            {{ userFinanceLabel(order.type) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('finance.paymentMethod')">
            {{ userFinanceLabel(order.paymentMethod) }}
          </a-descriptions-item>
          <template
            v-if="
              order.type !== rechargeOrderType &&
              order.originalAmount !== order.payableAmount
            "
          >
            <a-descriptions-item :label="$t('finance.originalAmount')">
              <span
                :title="
                  formatUserFinanceMoney(
                    order.originalAmount,
                    order.currency,
                    6,
                  )
                "
              >
                {{
                  formatUserFinanceMoney(order.originalAmount, order.currency)
                }}
              </span>
            </a-descriptions-item>
            <a-descriptions-item :label="$t('finance.discountAmount')">
              <span
                :title="
                  formatUserFinanceMoney(
                    order.discountAmount,
                    order.currency,
                    6,
                  )
                "
              >
                {{
                  formatUserFinanceMoney(order.discountAmount, order.currency)
                }}
              </span>
            </a-descriptions-item>
          </template>
          <a-descriptions-item :label="$t('finance.payableAmount')">
            <a-typography-text
              v-if="awaiting"
              code
              data-testid="user-recharge-exact-amount"
              :copyable="{
                text: formatUserFinanceMoney(order.payableAmount, undefined, 6),
              }"
            >
              {{
                formatUserFinanceMoney(order.payableAmount, order.currency, 6)
              }}
            </a-typography-text>
            <span
              v-else
              :title="
                formatUserFinanceMoney(order.payableAmount, order.currency, 6)
              "
            >
              {{ formatUserFinanceMoney(order.payableAmount, order.currency) }}
            </span>
          </a-descriptions-item>
          <a-descriptions-item
            v-if="order.receivedAmount"
            :label="$t('finance.receivedAmount')"
          >
            <span
              data-testid="user-finance-received"
              :title="
                formatUserFinanceMoney(order.receivedAmount, order.currency, 6)
              "
            >
              {{ formatUserFinanceMoney(order.receivedAmount, order.currency) }}
            </span>
          </a-descriptions-item>
          <template v-if="order.wallet?.address">
            <a-descriptions-item :label="$t('finance.wallet')">
              {{ order.wallet.name }} ({{ order.wallet.network }})
            </a-descriptions-item>
            <a-descriptions-item :label="$t('finance.walletAddress')">
              <a-typography-text
                class="break-all"
                data-testid="user-finance-wallet-address"
                :copyable="awaiting ? { text: order.wallet.address } : false"
              >
                {{ order.wallet.address }}
              </a-typography-text>
            </a-descriptions-item>
          </template>
          <a-descriptions-item
            v-if="order.txHash"
            :label="$t('finance.txHash')"
          >
            <span class="break-all">{{ order.txHash }}</span>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('finance.createdAt')">
            {{ dates.format(order.createdAt) }}
          </a-descriptions-item>
          <a-descriptions-item
            v-if="order.paidAt"
            :label="$t('finance.paidAt')"
          >
            {{ dates.format(order.paidAt) }}
          </a-descriptions-item>
          <a-descriptions-item
            v-if="order.reviewedAt"
            :label="$t('finance.reviewedAt')"
          >
            {{ dates.format(order.reviewedAt) }}
          </a-descriptions-item>
          <a-descriptions-item
            v-if="order.rejectionReason"
            :label="$t('finance.rejectionReason')"
          >
            {{ order.rejectionReason }}
          </a-descriptions-item>
        </a-descriptions>
        <a-alert
          v-if="error"
          data-testid="user-recharge-action-error"
          type="error"
          :message="error"
        />
        <template v-if="awaiting">
          <a-alert type="info" :message="$t('finance.transferHelp')" />
          <ProofForm />
          <a-space wrap>
            <a-button
              data-testid="user-recharge-submit-proof"
              :loading="busy"
              type="primary"
              @click="submit('proof')"
            >
              {{ $t('finance.submitProof') }}
            </a-button>
            <a-popconfirm
              :cancel-text="$t('finance.keepOrder')"
              :disabled="busy"
              :ok-text="$t('finance.confirmCancel')"
              :title="$t('finance.cancelConfirm')"
              @confirm="submit('cancel')"
            >
              <a-button
                danger
                data-testid="user-recharge-cancel"
                :disabled="busy"
              >
                {{ $t('finance.cancelOrder') }}
              </a-button>
            </a-popconfirm>
          </a-space>
        </template>
      </template>
    </div>
  </Drawer>
</template>
