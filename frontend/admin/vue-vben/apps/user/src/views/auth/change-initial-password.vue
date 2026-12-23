<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { AuthHeading } from '@vben/common-ui/auth';

import { useVbenForm } from '#/adapter/form';
import { useInitialPassword } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';
import { authErrorMessage } from '#/utils/auth-error';
import { encryptPassword } from '#/utils/crypto';

const auth = useUserAuth();
const router = useRouter();
const mutation = useInitialPassword();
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
      label: $t('account.newPassword'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.newPasswordTip'),
        autocomplete: 'new-password',
        'data-testid': 'user-initial-password',
      },
    },
    {
      fieldName: 'confirm',
      formItemClass: 'is-lock',
      component: 'InputPassword',
      label: $t('account.confirmPassword'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.confirmTip'),
        autocomplete: 'new-password',
        'data-testid': 'user-initial-confirm',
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
    if (values.password !== values.confirm)
      throw new Error($t('account.passwordMismatch'));
    await mutation.mutateAsync({
      ticket: auth.initialTicket,
      newPassword: await encryptPassword(values.password),
    });
    await form.resetForm();
    auth.clear();
    await router.replace('/auth/login');
  } catch (error_) {
    error.value = authErrorMessage(error_);
  }
}
</script>
<template>
  <div data-testid="user-initial">
    <AuthHeading :title="$t('account.initialPassword')" />
    <a-alert type="info" :message="$t('account.initialHint')" />
    <a-alert v-if="error" type="error" :message="error" />
    <PasswordForm />
    <a-button
      type="primary"
      block
      :loading="mutation.isPending.value"
      data-testid="user-initial-submit"
      @click="submit"
    >
      {{ $t('account.save') }}
    </a-button>
  </div>
</template>
