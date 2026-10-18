<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { useInitialPassword } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';
import { encryptPassword } from '#/utils/crypto';

const auth = useUserAuth();
const router = useRouter();
const mutation = useInitialPassword();
const error = ref('');
const [PasswordForm, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'password',
      component: 'InputPassword',
      label: $t('account.newPassword'),
      rules: 'required',
      componentProps: {
        autocomplete: 'new-password',
        'data-testid': 'user-initial-password',
      },
    },
    {
      fieldName: 'confirm',
      component: 'InputPassword',
      label: $t('account.confirmPassword'),
      rules: 'required',
      componentProps: {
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
    error.value =
      error_ instanceof Error ? error_.message : $t('account.failed');
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-card
      class="mx-auto mt-12 max-w-lg"
      :title="$t('account.initialPassword')"
      data-testid="user-initial"
    >
      <a-alert class="mb-4" type="info" :message="$t('account.initialHint')" />
      <a-alert v-if="error" type="error" :message="error" />
      <PasswordForm /><a-button
        type="primary"
        :loading="mutation.isPending.value"
        data-testid="user-initial-submit"
        @click="submit"
      >
        {{ $t('account.save') }}
      </a-button>
    </a-card>
  </Page>
</template>
