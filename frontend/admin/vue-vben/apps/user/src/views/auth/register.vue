<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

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
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'username',
      component: 'Input',
      label: $t('registration.username'),
      rules: 'required',
      componentProps: {
        'data-testid': 'register-username',
        autocomplete: 'username',
      },
    },
    {
      fieldName: 'nickname',
      component: 'Input',
      label: $t('registration.nickname'),
      componentProps: { 'data-testid': 'register-nickname' },
    },
    {
      fieldName: 'email',
      component: 'Input',
      label: $t('registration.email'),
      rules: 'required',
      componentProps: {
        'data-testid': 'register-email',
        autocomplete: 'email',
      },
    },
    {
      fieldName: 'password',
      component: 'InputPassword',
      label: $t('account.password'),
      rules: 'required',
      componentProps: {
        'data-testid': 'register-password',
        autocomplete: 'new-password',
      },
    },
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('registration.code'),
      rules: 'required',
      componentProps: {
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
  <Page auto-content-height>
    <a-card
      class="mx-auto mt-12 max-w-lg"
      :title="$t('registration.register')"
      data-testid="user-register"
    >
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

        <a-button
          :loading="send.isPending.value"
          data-testid="register-send-code"
          @click="sendCode"
        >
          {{ $t('registration.sendCode') }}
        </a-button>

        <a-button
          type="primary"
          :loading="register.isPending.value"
          data-testid="register-submit"
          @click="submit"
        >
          {{ $t('registration.register') }}
        </a-button>
      </template>

      <router-link to="/auth/login">{{ $t('account.login') }}</router-link>
    </a-card>
  </Page>
</template>
