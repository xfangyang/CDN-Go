<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { AuthHeading } from '@vben/common-ui/auth';

import { useVbenForm } from '#/adapter/form';
import { useUserMfa } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';
import { authErrorMessage } from '#/utils/auth-error';

const auth = useUserAuth();
const router = useRouter();
const mutation = useUserMfa();
const error = ref('');
const [MfaForm, form] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'code',
      formItemClass: 'is-shield',
      component: 'Input',
      label: $t('account.totp'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.totpTip'),
        maxlength: 6,
        autocomplete: 'one-time-code',
        'data-testid': 'user-mfa-code',
      },
    },
  ],
});
async function submit() {
  const validation = await form.validate();
  if (!validation.valid) return;
  error.value = '';
  try {
    const values = await form.getValues();
    const result = await mutation.mutateAsync({
      operationId: auth.mfaOperation,
      totpCode: values.code,
    });
    await form.resetForm();
    await router.replace(auth.accept(result));
  } catch (error_) {
    error.value = authErrorMessage(error_);
  }
}
async function cancel() {
  auth.clear();
  await router.replace('/auth/login');
}
</script>
<template>
  <div data-testid="user-mfa">
    <AuthHeading :title="$t('account.mfa')" />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="user-auth-error"
    />
    <MfaForm />
    <div class="cdn-auth-actions">
      <a-button
        type="primary"
        block
        :loading="mutation.isPending.value"
        data-testid="user-mfa-submit"
        @click="submit"
      >
        {{ $t('account.verify') }}
      </a-button>
      <a-button block @click="cancel">
        {{ $t('account.back') }}
      </a-button>
    </div>
  </div>
</template>
