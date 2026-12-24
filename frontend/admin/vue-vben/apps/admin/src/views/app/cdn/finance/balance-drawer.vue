<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type { CdnFinanceBalance } from '#/api/composables/finance';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCustomerBalance,
  useAdjustCustomerBalance,
} from '#/api/composables/finance';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';

import {
  displayFinanceAmount,
  financeActionKey,
  finishFinanceAction,
  reportFinanceError,
  validFinanceUserID,
  validPositiveFinanceAmount,
} from './display';

type Selection = { adjust: boolean; userId?: string };
const emit = defineEmits<{ saved: [] }>();
const adjust = ref(false);
const loaded = ref(false);
const error = ref('');
const balance = ref<{ userId: string; value: CdnFinanceBalance }>();
const mutation = useAdjustCustomerBalance();
let epoch = 0;

const userField: VbenFormSchema = {
  component: 'CdnEntitySelect',
  componentProps: {
    load: fetchOwnerOptions,
    'data-testid': 'finance-balance-user',
  },
  fieldName: 'userId',
  label: $t('finance.customer'),
  rules: 'required',
};
const adjustFields: VbenFormSchema[] = [
  userField,
  {
    component: 'Select',
    componentProps: {
      options: [
        { label: $t('finance.credit'), value: 'credit' },
        { label: $t('finance.debit'), value: 'debit' },
      ],
      'data-testid': 'finance-adjust-direction',
    },
    defaultValue: 'credit',
    fieldName: 'direction',
    label: $t('finance.adjustDirection'),
    rules: 'selectRequired',
  },
  {
    component: 'Input',
    componentProps: {
      inputmode: 'decimal',
      maxlength: 64,
      'data-testid': 'finance-adjust-amount',
    },
    fieldName: 'amount',
    label: $t('finance.adjustAmount'),
    rules: 'required',
  },
  {
    component: 'Textarea',
    componentProps: { maxlength: 512, 'data-testid': 'finance-adjust-reason' },
    fieldName: 'reason',
    label: $t('finance.reason'),
    rules: 'required',
  },
];
const [Form, form] = useVbenForm({
  schema: [userField],
  showDefaultActions: false,
});
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !drawer.store.state.confirmLoading,
  onConfirm: submit,
  onOpenChange(open) {
    epoch++;
    loaded.value = false;
    if (open) void prepare(drawer.getData<Selection>());
  },
});

async function prepare(selection: Selection) {
  const current = epoch;
  adjust.value = selection.adjust;
  error.value = '';
  balance.value = undefined;
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    if (current !== epoch) return;
    form.setState({ schema: adjust.value ? adjustFields : [userField] });
    await form.setValues({
      userId: selection.userId ?? '',
      direction: 'credit',
    });
    if (current !== epoch) return;
    loaded.value = true;
  } catch (error_) {
    const message = reportFinanceError(error_, 'finance.loadFailed');
    if (current === epoch) error.value = message;
  } finally {
    if (current === epoch) {
      drawer.setState({ loading: false, showConfirmButton: loaded.value });
    }
  }
}

async function submit() {
  if (!loaded.value || drawer.store.state.confirmLoading) return;
  drawer.setState({ confirmLoading: true });
  error.value = '';
  let close = false;
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const userId = values.userId.trim();
    if (!validFinanceUserID(userId)) {
      error.value = $t('finance.invalidUser');
      return;
    }
    if (!adjust.value) {
      balance.value = undefined;
      balance.value = { userId, value: await fetchCustomerBalance(userId) };
      return;
    }
    const amount = values.amount.trim();
    const reason = values.reason.trim();
    if (!reason || !validPositiveFinanceAmount(amount)) {
      error.value = $t(
        reason ? 'finance.invalidAmount' : 'finance.reasonRequired',
      );
      return;
    }
    const request = {
      amount: values.direction === 'debit' ? `-${amount}` : amount,
      reason,
      userId,
    };
    await mutation.mutateAsync({
      key: financeActionKey('adjust', request),
      request,
    });
    finishFinanceAction('adjust', request);
    notification.success({ message: $t('finance.saved') });
    emit('saved');
    close = true;
  } catch (error_) {
    error.value = reportFinanceError(
      error_,
      adjust.value ? 'finance.saveFailed' : 'finance.loadFailed',
    );
  } finally {
    drawer.setState({ confirmLoading: false });
  }
  if (close) drawer.close();
}
</script>

<template>
  <Drawer
    :confirm-text="
      $t(adjust ? 'finance.confirmAdjustment' : 'finance.lookupBalance')
    "
    :description="adjust ? $t('finance.adjustHelp') : undefined"
    :title="$t(adjust ? 'finance.adjustBalance' : 'finance.lookupBalance')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      :message="error"
      data-testid="finance-balance-error"
      type="error"
    />
    <Form v-show="loaded" />
    <a-descriptions
      v-if="balance"
      bordered
      size="small"
      :column="1"
      data-testid="finance-balance-result"
    >
      <a-descriptions-item :label="$t('finance.customer')">
        {{ balance.userId }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.balance')">
        {{ displayFinanceAmount(balance.value.amount) }}
        {{ balance.value.currency }}
      </a-descriptions-item>
    </a-descriptions>
  </Drawer>
</template>
