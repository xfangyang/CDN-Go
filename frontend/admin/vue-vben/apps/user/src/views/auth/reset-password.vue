<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { useResetPassword } from '#/api';
import { $t } from '#/locales';

const reset = useResetPassword();
const router = useRouter();
const error = ref('');
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'email',
      component: 'Input',
      label: $t('registration.email'),
      rules: 'required',
      componentProps: { 'data-testid': 'reset-email', autocomplete: 'email' },
    },
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('registration.code'),
      rules: 'required',
      componentProps: {
        'data-testid': 'reset-code',
        autocomplete: 'one-time-code',
      },
    },
    {
      fieldName: 'newPassword',
      component: 'InputPassword',
      label: $t('account.newPassword'),
      rules: 'required',
      componentProps: {
        'data-testid': 'reset-password',
        autocomplete: 'new-password',
      },
    },
  ],
});
async function submit() {
  const checked = await form.validate();
  if (!checked.valid) return;
  error.value = '';
  try {
    await reset.mutateAsync(await form.getValues());
    await form.resetForm();
    await router.replace({ path: '/auth/login', query: { reset: '1' } });
  } catch (error_) {
    console.error(error_);
    error.value =
      error_ instanceof Error ? error_.message : $t('account.failed');
  }
}
</script>

<template>
  <Page auto-content-height>
    <a-card
      class="mx-auto mt-12 max-w-lg"
      :title="$t('registration.reset')"
      data-testid="user-reset"
    >
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="reset-error"
      />

      <Form />

      <a-button
        type="primary"
        :loading="reset.isPending.value"
        data-testid="reset-submit"
        @click="submit"
      >
        {{ $t('registration.reset') }}
      </a-button>

      <router-link to="/auth/forgot-password">
        {{ $t('registration.forgot') }}
      </router-link>
    </a-card>
  </Page>
</template>
