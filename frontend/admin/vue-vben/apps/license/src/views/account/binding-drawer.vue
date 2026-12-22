<script setup lang="ts">
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  changeStoreBindingIP,
  clearStoreBindingMachine,
  useStoreBinding,
} from '#/api';
import { $t } from '#/locales';

const emit = defineEmits<{ changed: [] }>();
const id = ref('');
const busy = ref(false);
const { data, isFetching, isError, refetch } = useStoreBinding(id);
let pending: { action: string; key: string; target: string } | undefined;
const [IPForm, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'targetIp',
      component: 'Input',
      label: $t('store.binding.targetIp'),
      rules: 'required',
      componentProps: { 'data-testid': 'binding-target-ip', maxlength: 45 },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  title: $t('store.binding.title'),
  footer: false,
  onOpenChange: async (open) => {
    if (open) return;
    id.value = '';
    pending = undefined;
    await form.resetForm();
  },
});
function open(licenseId: string) {
  id.value = licenseId;
  pending = undefined;
  drawer.open();
}
defineExpose({ open });
async function change(action: 'ip' | 'machine') {
  if (!id.value || busy.value) return;
  busy.value = true;
  try {
    let target = '';
    if (action === 'ip') {
      const validation = await form.validate();
      if (!validation.valid) return;
      const values = await form.getValues();
      target = values.targetIp;
    }
    if (pending?.action !== action || pending.target !== target) {
      pending = { action, target, key: crypto.randomUUID() };
    }
    await (action === 'ip'
      ? changeStoreBindingIP(id.value, target, pending.key)
      : clearStoreBindingMachine(id.value, pending.key));
    pending = undefined;
    await refetch();
    emit('changed');
    notification.success({ message: $t('seller.success') });
  } catch (error) {
    console.error('[StoreBindingChange]', error);
    notification.error({ message: $t('seller.failed') });
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Drawer>
    <a-space direction="vertical" class="w-full" data-testid="store-binding">
      <a-alert type="info" :message="$t('store.binding.quotaRule')" />
      <a-button :loading="isFetching" @click="refetch()">
        {{ $t('seller.refresh') }}
      </a-button>
      <a-spin v-if="isFetching" data-testid="binding-loading" />
      <a-alert
        v-else-if="isError"
        type="error"
        :message="$t('seller.failed')"
        data-testid="binding-error"
      />
      <template v-else-if="data">
        <a-descriptions :column="1" bordered data-testid="binding-details">
          <a-descriptions-item :label="$t('store.binding.boundIp')">
            {{ data.boundIp || $t('store.binding.unbound') }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('store.binding.pendingIp')">
            {{ data.pendingIp || $t('store.binding.none') }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('store.binding.generation')">
            {{ data.generation || '0' }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('store.binding.ipRemaining')">
            <p data-testid="binding-ip-remaining">
              {{ data.ipChangesRemaining ?? 0 }}
            </p>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('store.binding.machineRemaining')">
            <p data-testid="binding-machine-remaining">
              {{ data.machineResetsRemaining ?? 0 }}
            </p>
          </a-descriptions-item>
        </a-descriptions>
        <a-alert
          v-if="!data.bound"
          type="info"
          :message="$t('store.binding.unbound')"
          data-testid="binding-empty"
        />
        <a-alert
          v-else-if="data.unavailableReason"
          type="warning"
          :message="$t('store.binding.unavailable')"
          data-testid="binding-unavailable"
        />
        <a-alert
          v-if="data.bound && !data.machineRecorded"
          type="info"
          :message="$t('store.binding.awaitMachine')"
          data-testid="binding-await-machine"
        />
      </template>
      <IPForm />
      <a-popconfirm
        :title="$t('store.binding.confirmIP')"
        :ok-text="$t('seller.confirm')"
        :cancel-text="$t('seller.cancel')"
        @confirm="change('ip')"
      >
        <a-button
          danger
          :disabled="isFetching || isError || !data?.canChangeIp"
          :loading="busy"
          data-testid="binding-change-ip"
        >
          {{ $t('store.binding.changeIP') }}
        </a-button>
      </a-popconfirm>
      <a-popconfirm
        :title="$t('store.binding.confirmMachine')"
        :ok-text="$t('seller.confirm')"
        :cancel-text="$t('seller.cancel')"
        @confirm="change('machine')"
      >
        <a-button
          danger
          :disabled="isFetching || isError || !data?.canClearMachine"
          :loading="busy"
          data-testid="binding-clear-machine"
        >
          {{ $t('store.binding.clearMachine') }}
        </a-button>
      </a-popconfirm>
    </a-space>
  </Drawer>
</template>
