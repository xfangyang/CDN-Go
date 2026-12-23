<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { AuthHeading } from '@vben/common-ui/auth';

import { useVbenForm } from '#/adapter/form';
import { cdnApiClient } from '#/api/cdn-client';
import { $t } from '#/locales';
import { useAuthStore } from '#/stores';
import { encryptPassword } from '#/utils';
import { authErrorMessage } from '#/utils/auth-error';

const auth = useAuthStore();
const router = useRouter();
const busy = ref(false);
const error = ref('');
const [PasswordForm, form] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'password',
      formItemClass: 'is-lock',
      component: 'InputPassword',
      label: $t('authentication.initialNewPassword'),
      rules: 'required',
      componentProps: {
        autocomplete: 'new-password',
        'data-testid': 'admin-initial-password',
      },
    },
    {
      fieldName: 'confirm',
      formItemClass: 'is-lock',
      component: 'InputPassword',
      label: $t('authentication.initialConfirmPassword'),
      rules: 'required',
      componentProps: {
        autocomplete: 'new-password',
        'data-testid': 'admin-initial-confirm',
      },
    },
  ],
});
async function submit() {
  const validation = await form.validate();
  if (!validation.valid) return;
  busy.value = true;
  error.value = '';
  try {
    const values = await form.getValues();
    if (values.password !== values.confirm)
      throw new Error($t('authentication.initialPasswordMismatch'));
    await cdnApiClient.accountSecurityService.CompleteInitialPassword({
      ticket: auth.initialPasswordTicket,
      newPassword: encryptPassword(values.password),
    });
    await form.resetForm();
    auth.initialPasswordTicket = '';
    await router.replace('/auth/login');
  } catch (error_) {
    console.error('[InitialPassword]', error_);
    error.value = authErrorMessage(error_, $t('authentication.loginFailed'));
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <div data-testid="admin-initial">
    <AuthHeading :title="$t('authentication.initialPassword')" />
    <a-alert
      class="mb-4"
      type="info"
      :message="$t('authentication.initialPasswordHint')"
    />
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="admin-initial-error"
    />
    <PasswordForm /><a-button
      block
      type="primary"
      :loading="busy"
      data-testid="admin-initial-submit"
      @click="submit"
    >
      {{ $t('ui.button.save') }}
    </a-button>
  </div>
</template>
