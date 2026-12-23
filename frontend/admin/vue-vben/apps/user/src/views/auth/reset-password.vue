<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { AuthHeading } from '@vben/common-ui/auth';

import { useVbenForm } from '#/adapter/form';
import { useResetPassword } from '#/api';
import { $t } from '#/locales';
import { authErrorMessage } from '#/utils/auth-error';

const reset = useResetPassword();
const router = useRouter();
const error = ref('');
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
        'data-testid': 'reset-email',
        autocomplete: 'email',
      },
    },
    {
      fieldName: 'code',
      formItemClass: 'is-shield',
      component: 'Input',
      label: $t('registration.code'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.codeTip'),
        'data-testid': 'reset-code',
        autocomplete: 'one-time-code',
      },
    },
    {
      fieldName: 'newPassword',
      formItemClass: 'is-lock',
      component: 'InputPassword',
      label: $t('account.newPassword'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.newPasswordTip'),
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
    error.value = authErrorMessage(error_);
  }
}
</script>

<template>
  <div data-testid="user-reset">
    <AuthHeading :title="$t('registration.reset')" />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="reset-error"
    />

    <Form />

    <a-button
      type="primary"
      block
      :loading="reset.isPending.value"
      data-testid="reset-submit"
      @click="submit"
    >
      {{ $t('registration.reset') }}
    </a-button>

    <div class="cdn-auth-foot">
      <router-link to="/auth/forgot-password">
        {{ $t('registration.forgot') }}
      </router-link>
      <router-link to="/auth/login">{{ $t('account.login') }}</router-link>
    </div>
  </div>
</template>
