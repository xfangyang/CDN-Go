<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { AuthHeading } from '@vben/common-ui/auth';

import { useVbenForm } from '#/adapter/form';
import {
  useRegisterCustomer,
  useRegistrationCode,
  useRegistrationConfiguration,
} from '#/api';
import { $t } from '#/locales';

const router = useRouter();
const configuration = useRegistrationConfiguration();
const send = useRegistrationCode();
const register = useRegisterCustomer();
const error = ref('');
const sent = ref(false);
const [Form, form] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'username',
      formItemClass: 'is-user',
      component: 'Input',
      label: $t('registration.username'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.usernameTip'),
        'data-testid': 'register-username',
        autocomplete: 'username',
      },
    },
    {
      fieldName: 'nickname',
      formItemClass: 'is-user',
      component: 'Input',
      label: $t('registration.nickname'),
      componentProps: { 'data-testid': 'register-nickname' },
    },
    {
      fieldName: 'email',
      formItemClass: 'is-mail',
      component: 'Input',
      label: $t('registration.email'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.emailTip'),
        'data-testid': 'register-email',
        autocomplete: 'email',
      },
    },
    {
      fieldName: 'password',
      formItemClass: 'is-lock',
      component: 'InputPassword',
      label: $t('account.password'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.newPasswordTip'),
        'data-testid': 'register-password',
        autocomplete: 'new-password',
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
        'data-testid': 'register-code',
        autocomplete: 'one-time-code',
      },
    },
  ],
});
async function sendCode() {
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
async function submit() {
  const checked = await form.validate();
  if (!checked.valid) return;
  error.value = '';
  try {
    await register.mutateAsync(await form.getValues());
    await form.resetForm();
    await router.replace({ path: '/auth/login', query: { registered: '1' } });
  } catch (error_) {
    console.error(error_);
    error.value =
      error_ instanceof Error ? error_.message : $t('account.failed');
  }
}
</script>

<template>
  <div data-testid="user-register">
    <AuthHeading :title="$t('registration.register')" />
    <a-spin
      v-if="configuration.isPending.value"
      data-testid="registration-loading"
    />

    <a-alert
      v-else-if="configuration.isError.value"
      type="error"
      :message="$t('registration.configurationFailed')"
      data-testid="registration-load-error"
    >
      <template #action>
        <a-button
          data-testid="registration-retry"
          @click="configuration.refetch()"
        >
          {{ $t('registration.retry') }}
        </a-button>
      </template>
    </a-alert>

    <a-alert
      v-else-if="!configuration.data.value?.enabled"
      type="info"
      :message="$t('registration.closed')"
      data-testid="registration-closed"
    />

    <template v-else>
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="registration-error"
      />

      <a-alert
        v-if="sent"
        type="success"
        :message="$t('registration.mailPending')"
        data-testid="registration-mail-pending"
      />

      <Form />

      <div class="cdn-auth-actions">
        <a-button
          block
          :loading="send.isPending.value"
          data-testid="register-send-code"
          @click="sendCode"
        >
          {{ $t('registration.sendCode') }}
        </a-button>

        <a-button
          type="primary"
          block
          :loading="register.isPending.value"
          data-testid="register-submit"
          @click="submit"
        >
          {{ $t('registration.register') }}
        </a-button>
      </div>
    </template>

    <div class="cdn-auth-foot">
      <router-link to="/auth/login">{{ $t('account.login') }}</router-link>
    </div>
  </div>
</template>
