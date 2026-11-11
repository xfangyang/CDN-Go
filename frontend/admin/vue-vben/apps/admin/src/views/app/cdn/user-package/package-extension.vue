<script setup lang="ts">
import type {
  CdnAdminPackagePurchaseResult,
  CdnAdminUserPackage,
  CdnPackageExtendRequest,
} from '#/api';

import { ref, shallowRef } from 'vue';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useExtendUserPackage } from '#/api';
import { $t } from '#/locales';

import { purchaseErrorReason, reportPurchaseError } from './purchase-display';
import PurchaseResult from './purchase-result.vue';

const props = defineProps<{ record: CdnAdminUserPackage }>();
const emit = defineEmits<{
  extended: [record: CdnAdminUserPackage];
  reload: [];
  saving: [active: boolean];
}>();
const editing = ref(false);
const request = shallowRef<CdnPackageExtendRequest>();
const result = shallowRef<CdnAdminPackagePurchaseResult>();
const error = ref('');
const stale = ref(false);
const busy = ref(false);
const extend = useExtendUserPackage();

const [Form, form] = useVbenForm({
  schema: [
    {
      component: 'Input',
      componentProps: {
        inputmode: 'numeric',
        maxlength: 10,
        'data-testid': 'package-extend-days',
      },
      fieldName: 'days',
      label: $t('package-purchase.days'),
      rules: 'required',
    },
  ],
  showDefaultActions: false,
});

async function start() {
  result.value = undefined;
  error.value = '';
  try {
    await form.resetForm();
    editing.value = true;
  } catch (error_) {
    error.value = reportPurchaseError(error_);
  }
}

function cancel() {
  editing.value = false;
  request.value = undefined;
  error.value = '';
  stale.value = false;
}

async function review() {
  const { id } = props.record.package ?? {};
  const { revision } = props.record;
  if (!id || !revision || busy.value) return;
  error.value = '';
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const raw = String(values.days ?? '').trim();
    const days = Number(raw);
    if (!/^\d+$/.test(raw) || days < 1 || days > 4_294_967_295) {
      error.value = $t('package-purchase.invalidDays');
      return;
    }
    request.value = { days, id, revision };
  } catch (error_) {
    error.value = reportPurchaseError(error_);
  }
}

function edit() {
  request.value = undefined;
  error.value = '';
}

async function submit() {
  if (!request.value || busy.value || stale.value) return;
  error.value = '';
  busy.value = true;
  emit('saving', true);
  try {
    const updated = await extend.mutateAsync(request.value);
    result.value = updated;
    cancel();
    if (updated.package) emit('extended', updated.package);
    notification.success({ message: $t('package-purchase.extendSuccess') });
  } catch (error_) {
    stale.value =
      purchaseErrorReason(error_) === 'USER_PACKAGE_CONFLICT_REVISION';
    error.value = reportPurchaseError(error_);
  } finally {
    busy.value = false;
    emit('saving', false);
  }
}
</script>

<template>
  <div class="my-4 space-y-3">
    <PurchaseResult v-if="result" mode="extend" :result="result" />
    <a-alert
      v-if="error"
      data-testid="package-extend-error"
      :message="error"
      type="error"
    >
      <template v-if="stale" #action>
        <a-button @click="emit('reload')">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <a-button
      v-if="!editing"
      data-testid="package-extend-open"
      @click="start()"
    >
      {{ $t('package-purchase.extend') }}
    </a-button>
    <a-alert
      v-if="editing"
      :message="$t('package-purchase.extendHint')"
      type="info"
    />
    <Form v-show="editing && !request" />
    <a-space v-if="editing && !request">
      <a-button @click="cancel()">{{ $t('ui.button.cancel') }}</a-button>
      <a-button type="primary" @click="review()">
        {{ $t('package-purchase.review') }}
      </a-button>
    </a-space>
    <template v-if="request">
      <a-alert
        data-testid="package-extend-review"
        :message="
          $t('package-purchase.extendConfirmHint', { days: request.days })
        "
        type="warning"
      />
      <a-space>
        <a-button :disabled="busy || stale" @click="edit()">
          {{ $t('package-purchase.edit') }}
        </a-button>
        <a-button
          :disabled="stale"
          :loading="busy"
          type="primary"
          @click="submit()"
        >
          {{ $t('package-purchase.confirmExtend') }}
        </a-button>
      </a-space>
    </template>
  </div>
</template>
