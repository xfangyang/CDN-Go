<script setup lang="ts">
import { ref } from 'vue';

import { Page } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { useForgotPassword } from '#/api';
import { $t } from '#/locales';

const send = useForgotPassword();
const error = ref('');
const sent = ref(false);
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'email',
      component: 'Input',
      label: $t('registration.email'),
      rules: 'required',
      componentProps: { 'data-testid': 'forgot-email', autocomplete: 'email' },
    },
  ],
});
async function submit() {
  const checked = await form.validate();
  if (!checked.valid) return;
  error.value = '';
  try {
    const values = await form.getValues();
    await send.mutateAsync(values.email);
    sent.value = true;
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
      :title="$t('registration.forgot')"
      data-testid="user-forgot"
    >
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="forgot-error"
      />

      <a-alert
        v-if="sent"
        type="success"
        :message="$t('registration.forgotPending')"
        data-testid="forgot-sent"
      />

      <Form />

      <a-button
        type="primary"
        :loading="send.isPending.value"
        data-testid="forgot-submit"
        @click="submit"
      >
        {{ $t('registration.sendCode') }}
      </a-button>

      <router-link to="/auth/reset-password">
        {{ $t('registration.reset') }}
      </router-link>

      <router-link to="/auth/login">{{ $t('account.login') }}</router-link>
    </a-card>
  </Page>
</template>
