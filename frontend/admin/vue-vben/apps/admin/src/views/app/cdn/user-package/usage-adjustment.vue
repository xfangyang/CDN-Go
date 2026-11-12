<script setup lang="ts">
import type {
  CdnAdjustUserPackageUsageRequest,
  CdnAdminUserPackage,
} from '#/api';

import { ref, shallowRef } from 'vue';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useAdjustUserPackageUsage } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import { normalizeTargetUsedBytes, normalizeUsageReason } from './usage-fields';

const props = defineProps<{ record: CdnAdminUserPackage }>();
const emit = defineEmits<{
  cancel: [];
  reload: [];
  saved: [];
  saving: [active: boolean];
}>();
const adjustment = useAdjustUserPackageUsage();
const review = shallowRef<{
  currentUsedBytes: string;
  request: CdnAdjustUserPackageUsageRequest;
}>();
const error = ref('');
const stale = ref(false);
const busy = ref(false);

const [Form, form] = useVbenForm({
  schema: [
    {
      component: 'Input',
      componentProps: {
        'data-testid': 'package-usage-target',
        inputmode: 'numeric',
      },
      fieldName: 'targetUsedBytes',
      label: $t('soldPackages.usage.target'),
      rules: 'required',
    },
    {
      component: 'Textarea',
      componentProps: { 'data-testid': 'package-usage-reason', rows: 3 },
      description: $t('soldPackages.usage.reasonLimit'),
      fieldName: 'reason',
      label: $t('soldPackages.usage.reason'),
      rules: 'required',
    },
  ],
  showDefaultActions: false,
});

async function prepareReview() {
  const { id, usedBytes } = props.record.package ?? {};
  const { revision } = props.record;
  if (!id || !revision || busy.value) return;
  error.value = '';
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const targetUsedBytes = normalizeTargetUsedBytes(values.targetUsedBytes);
    if (!targetUsedBytes) {
      error.value = $t('soldPackages.usage.invalidTarget');
      return;
    }
    const reason = normalizeUsageReason(values.reason);
    if (!reason) {
      error.value = $t('soldPackages.usage.invalidReason');
      return;
    }
    review.value = {
      currentUsedBytes: usedBytes ?? '0',
      request: { id, reason, revision, targetUsedBytes },
    };
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('soldPackages.usage.saveFailed');
  }
}

function edit() {
  review.value = undefined;
  error.value = '';
}

async function submit() {
  if (!review.value || busy.value || stale.value) return;
  error.value = '';
  busy.value = true;
  emit('saving', true);
  try {
    await adjustment.mutateAsync(review.value.request);
    notification.success({ message: $t('soldPackages.usage.saved') });
    emit('saved');
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    stale.value =
      !!error_ &&
      typeof error_ === 'object' &&
      'reason' in error_ &&
      error_.reason === 'USER_PACKAGE_CONFLICT_REVISION';
    error.value = $t(
      stale.value
        ? 'soldPackages.usage.stale'
        : 'soldPackages.usage.saveFailed',
    );
  } finally {
    busy.value = false;
    emit('saving', false);
  }
}
</script>

<template>
  <div class="my-4 space-y-3">
    <a-alert
      v-if="error"
      data-testid="package-usage-error"
      :message="error"
      type="error"
    >
      <template v-if="stale" #action>
        <a-button @click="emit('reload')">
          {{ $t('soldPackages.usage.reload') }}
        </a-button>
      </template>
    </a-alert>
    <Form v-show="!review" />
    <a-alert
      v-if="review"
      data-testid="package-usage-review"
      :message="
        $t('soldPackages.usage.reviewValues', {
          current: review.currentUsedBytes,
          target: review.request.targetUsedBytes,
        })
      "
      type="warning"
    >
      <template #description>
        <p class="whitespace-pre-wrap break-words">
          <strong class="me-1">{{ $t('soldPackages.usage.reason') }}</strong>
          {{ review.request.reason }}
        </p>
        <p>{{ $t('soldPackages.usage.effect') }}</p>
      </template>
    </a-alert>
    <a-space>
      <a-button :disabled="busy" @click="emit('cancel')">
        {{ $t('soldPackages.usage.back') }}
      </a-button>
      <a-button
        v-if="!review"
        data-testid="package-usage-prepare"
        type="primary"
        @click="prepareReview()"
      >
        {{ $t('soldPackages.usage.review') }}
      </a-button>
      <template v-else>
        <a-button :disabled="busy || stale" @click="edit()">
          {{ $t('soldPackages.usage.edit') }}
        </a-button>
        <a-button
          :disabled="stale"
          :loading="busy"
          data-testid="package-usage-confirm"
          type="primary"
          @click="submit()"
        >
          {{ $t('soldPackages.usage.confirm') }}
        </a-button>
      </template>
    </a-space>
  </div>
</template>
