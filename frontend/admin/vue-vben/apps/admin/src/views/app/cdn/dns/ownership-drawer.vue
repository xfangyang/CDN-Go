<script setup lang="ts">
import type { CdnDNSOwnershipPreview, CdnDNSRecordState } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { Checkbox, notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useConfirmDNSOwnership, usePreviewDNSOwnership } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const selected = ref<CdnDNSRecordState>();
const preview = ref<CdnDNSOwnershipPreview>();
const confirmed = ref(false);
const error = ref('');
const read = usePreviewDNSOwnership();
const confirm = useConfirmDNSOwnership();
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'providerRecordId',
      component: 'Input',
      label: $t('dns.recordID'),
      rules: 'required',
      componentProps: { 'data-testid': 'dns-ownership-id' },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    preview.value = undefined;
    confirmed.value = false;
    error.value = '';
    if (open) {
      selected.value = drawer.getData<{ row: CdnDNSRecordState }>().row;
    }
    void form.resetForm();
  },
});
async function load() {
  const valid = await form.validate();
  if (!valid.valid || !selected.value?.id) return;
  drawer.setState({ loading: true });
  preview.value = undefined;
  confirmed.value = false;
  error.value = '';
  try {
    const values = await form.getValues();
    preview.value = await read.mutateAsync({
      id: selected.value.id,
      providerRecordId: String(values.providerRecordId),
    });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('dns.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function save() {
  const values = await form.getValues();
  if (
    !preview.value ||
    !confirmed.value ||
    values.providerRecordId !== preview.value.providerRecordId
  ) {
    error.value = $t('dns.previewAgain');
    return;
  }
  drawer.setState({ loading: true });
  try {
    await confirm.mutateAsync({
      id: preview.value.id,
      expectedGeneration: preview.value.expectedGeneration,
      intentGeneration: preview.value.intentGeneration,
      providerRecordId: preview.value.providerRecordId,
      objectDigest: preview.value.objectDigest,
      confirmed: true,
    });
    notification.success({ message: $t('dns.ownershipDone') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    preview.value = undefined;
    confirmed.value = false;
    error.value = $t('dns.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
function pretty(raw?: string) {
  if (!raw) return '';
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw; /* Pure local display fallback; no remote error or credentials. */
  }
}
</script>
<template>
  <Drawer
    :title="$t('dns.ownership')"
    :confirm-text="$t('dns.ownership')"
    class="w-[720px]"
  >
    <a-alert
      type="warning"
      :message="$t('dns.ownershipWarning')"
      class="mb-4"
    />
    <a-descriptions :column="1" bordered class="mb-4">
      <a-descriptions-item :label="$t('dns.fqdn')">
        {{ selected?.fqdn }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('dns.provider')">
        {{ selected?.provider }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('dns.zone')">
        {{ selected?.zoneId }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('dns.account')">
        {{ selected?.dnsAccountId }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('dns.desired')">
        {{ preview?.expectedGeneration ?? selected?.desiredGeneration }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('dns.intentGeneration')">
        {{ preview?.intentGeneration ?? selected?.intentGeneration }}
      </a-descriptions-item>
    </a-descriptions>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="dns-ownership-error"
    />
    <Form />
    <a-button data-testid="dns-ownership-preview" @click="load">
      {{ $t('dns.preview') }}
    </a-button>
    <a-space
      v-if="preview"
      direction="vertical"
      class="mt-4 w-full"
      data-testid="dns-ownership-object"
    >
      <div>{{ $t('dns.object') }}</div>
      <a-textarea :value="pretty(preview.objectJson)" readonly :rows="10" />
      <div>{{ $t('dns.intent') }}</div>
      <a-textarea :value="pretty(preview.intentJson)" readonly :rows="6" />
      <div>{{ $t('dns.currentDesired') }}</div>
      <a-textarea :value="pretty(preview.desiredJson)" readonly :rows="6" />
      <a-typography-text code>{{ preview.objectDigest }}</a-typography-text>
      <Checkbox v-model:checked="confirmed" data-testid="dns-ownership-confirm">
        {{ $t('dns.ownershipAck') }}
      </Checkbox>
    </a-space>
  </Drawer>
</template>
