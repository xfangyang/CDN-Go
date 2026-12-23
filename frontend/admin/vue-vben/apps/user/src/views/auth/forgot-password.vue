<script setup lang="ts">
import { ref } from 'vue';

import { AuthHeading } from '@vben/common-ui/auth';

import { useVbenForm } from '#/adapter/form';
import { useForgotPassword } from '#/api';
import { $t } from '#/locales';
import { authErrorMessage } from '#/utils/auth-error';

const send = useForgotPassword();
const error = ref('');
const sent = ref(false);
const [Form, form] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'email',
      formItemClass: 'is-mail',
      component: 'Input',
      label: $t('registration.email'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.emailTip'),
        'data-testid': 'forgot-email',
        autocomplete: 'email',
      },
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
    error.value = authErrorMessage(error_);
  }
}
</script>

<template>
  <div data-testid="user-forgot">
    <AuthHeading :title="$t('registration.forgot')" />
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
      block
      :loading="send.isPending.value"
      data-testid="forgot-submit"
      @click="submit"
    >
      {{ $t('registration.sendCode') }}
    </a-button>

    <div class="cdn-auth-foot">
      <router-link to="/auth/reset-password">
        {{ $t('registration.reset') }}
      </router-link>
      <router-link to="/auth/login">{{ $t('account.login') }}</router-link>
    </div>
  </div>
</template>
