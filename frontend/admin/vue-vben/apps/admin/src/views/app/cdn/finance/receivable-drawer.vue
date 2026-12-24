<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type { CdnReceivable } from '#/api';

import { computed, ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { formatDateTime } from '@vben/utils';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useWriteReceivable } from '#/api';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';

import {
  displayFinanceAmount,
  financeActionKey,
  finishFinanceAction,
  reportFinanceError,
} from './display';
import {
  receivableCreateRequest,
  receivableSettlementNote,
} from './receivable-fields';

type Mode = 'create' | 'detail' | 'settle';
const emit = defineEmits<{ saved: [] }>();
const mode = ref<Mode>('detail');
const record = shallowRef<CdnReceivable>();
const canWrite = computed(
  () =>
    mode.value === 'create' ||
    (mode.value === 'settle' && !!record.value?.id && !record.value.settledAt),
);
const error = ref('');
const mutation = useWriteReceivable();
const dateTime = 'YYYY-MM-DD HH:mm:ss';
let epoch = 0;

const createFields: VbenFormSchema[] = [
  {
    component: 'CdnEntitySelect',
    componentProps: {
      load: fetchOwnerOptions,
      'data-testid': 'finance-receivable-user',
    },
    fieldName: 'userId',
    label: $t('finance.customer'),
    rules: 'required',
  },
  {
    component: 'Input',
    componentProps: {
      'data-testid': 'finance-receivable-amount',
      inputmode: 'decimal',
    },
    fieldName: 'amount',
    label: $t('finance.receivable.amount'),
    rules: 'required',
  },
  {
    component: 'DatePicker',
    componentProps: {
      format: dateTime,
      showTime: true,
      valueFormat: dateTime,
    },
    description: $t('finance.receivable.dueAtHint', {
      timeZone: import.meta.env.VITE_GLOB_TIME_ZONE || 'Asia/Shanghai',
    }),
    fieldName: 'dueAt',
    label: $t('finance.receivable.dueAt'),
    rules: 'required',
  },
  {
    component: 'Textarea',
    componentProps: { 'data-testid': 'finance-receivable-remark', rows: 3 },
    description: $t('finance.receivable.textLimit'),
    fieldName: 'remark',
    label: $t('finance.remark'),
  },
];
const settleFields: VbenFormSchema[] = [
  {
    component: 'Textarea',
    componentProps: { 'data-testid': 'finance-receivable-note', rows: 3 },
    description: $t('finance.receivable.textLimit'),
    fieldName: 'settlementNote',
    label: $t('finance.receivable.settlementNote'),
    rules: 'required',
  },
];
const [Form, form] = useVbenForm({
  schema: createFields,
  showDefaultActions: false,
});
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !drawer.store.state.confirmLoading,
  onConfirm: save,
  onOpenChange(open) {
    const current = ++epoch;
    if (!open) return;
    const selection = drawer.getData<{ mode: Mode; record?: CdnReceivable }>();
    mode.value = selection.mode;
    record.value = selection.record;
    error.value = '';
    drawer.setState({ loading: false, showConfirmButton: false });
    if (canWrite.value) void prepare(current);
  },
});
const loading = drawer.useStore((state) => state.loading);

async function prepare(current: number) {
  drawer.setState({ loading: true });
  try {
    await form.resetForm();
    if (current !== epoch) return;
    form.setState({
      schema: mode.value === 'create' ? createFields : settleFields,
    });
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    const message = reportFinanceError(error_, 'finance.loadFailed');
    if (current === epoch) error.value = message;
  } finally {
    if (current === epoch) drawer.setState({ loading: false });
  }
}

async function save() {
  if (!canWrite.value || drawer.store.state.confirmLoading) return;
  drawer.setState({ confirmLoading: true });
  error.value = '';
  let saved = false;
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    if (mode.value === 'create') {
      const request = receivableCreateRequest(values);
      await mutation.mutateAsync({
        key: financeActionKey('createReceivable', request),
        mode: 'create',
        request,
      });
      finishFinanceAction('createReceivable', request);
    } else {
      const id = record.value?.id;
      if (!id) return;
      const request = {
        id,
        settlementNote: receivableSettlementNote(values.settlementNote ?? ''),
      };
      await mutation.mutateAsync({
        key: financeActionKey('settleReceivable', request),
        mode: 'settle',
        request,
      });
      finishFinanceAction('settleReceivable', request);
    }
    notification.success({ message: $t('finance.saved') });
    emit('saved');
    saved = true;
  } catch (error_) {
    error.value = reportFinanceError(error_, 'finance.saveFailed');
  } finally {
    drawer.setState({ confirmLoading: false });
  }
  if (saved) drawer.close();
}
</script>

<template>
  <Drawer
    class="w-[min(680px,100vw)]"
    :confirm-text="
      $t(
        mode === 'settle'
          ? 'finance.receivable.confirmSettle'
          : 'finance.receivable.confirmCreate',
      )
    "
    :title="$t(`finance.receivable.${mode}`)"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      data-testid="finance-receivable-error"
      :message="error"
      type="error"
    />
    <a-descriptions
      v-if="record"
      bordered
      class="mb-4"
      size="small"
      :column="1"
    >
      <a-descriptions-item :label="$t('cdn.id')">
        {{ record.id }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.customer')">
        {{ record.userId }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.receivable.amount')">
        {{ displayFinanceAmount(record.amount) }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.receivable.dueAt')">
        <time :datetime="record.dueAt" data-testid="finance-receivable-due-at">
          {{ formatDateTime(record.dueAt ?? '') }}
        </time>
      </a-descriptions-item>
      <a-descriptions-item :label="$t('cdn.status')">
        {{
          $t(
            record.settledAt
              ? 'finance.receivable.settled'
              : 'finance.receivable.outstanding',
          )
        }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.receivable.source')">
        {{
          record.source === 'MANUAL'
            ? $t('finance.receivable.manual')
            : record.source || '—'
        }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.createdAt')">
        {{ formatDateTime(record.createdAt ?? '') }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('finance.receivable.createdBy')">
        {{ record.createdBy }}
      </a-descriptions-item>
      <a-descriptions-item v-if="record.remark" :label="$t('finance.remark')">
        <span class="whitespace-pre-wrap break-words">{{ record.remark }}</span>
      </a-descriptions-item>
      <template v-if="record.settledAt">
        <a-descriptions-item :label="$t('finance.receivable.settledAt')">
          <time :datetime="record.settledAt">
            {{ formatDateTime(record.settledAt) }}
          </time>
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.receivable.settledBy')">
          {{ record.settledBy }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('finance.receivable.settlementNote')">
          <span class="whitespace-pre-wrap break-words">
            {{ record.settlementNote }}
          </span>
        </a-descriptions-item>
      </template>
    </a-descriptions>
    <a-alert
      v-if="canWrite && !loading"
      class="mb-4"
      :message="
        $t(
          mode === 'settle'
            ? 'finance.receivable.settleHint'
            : 'finance.receivable.createHint',
        )
      "
      :type="mode === 'settle' ? 'warning' : 'info'"
    />
    <Form v-show="canWrite && !loading" />
  </Drawer>
</template>
