<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';

import { ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { storeApi, useStoreAuth } from '#/api';
import { $t } from '#/locales';
import { afterLoginPath } from '#/router/navigation';

const mode = ref('login');
const busy = ref(false);
const error = ref(false);
const ticket = ref('');
const router = useRouter();
const route = useRoute();
const store = useStoreAuth();
function schema(): VbenFormSchema[] {
  let fields = ['email', 'password'];
  if (ticket.value) fields = ['code'];
  else if (mode.value !== 'login') fields.push('code');
  return fields.map((field) => ({
    fieldName: field,
    component: field === 'password' ? 'InputPassword' : 'Input',
    label: $t(`store.${field}`),
    rules: 'required',
    componentProps: {
      'data-testid': `store-${field}`,
      autocomplete: {
        password: mode.value === 'login' ? 'current-password' : 'new-password',
        code: 'one-time-code',
        email: 'email',
      }[field],
    },
  }));
}
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: schema(),
});
async function change(value: string) {
  ticket.value = '';
  mode.value = value;
  form.setState({ schema: schema() });
  await form.resetForm();
}
async function code() {
  busy.value = true;
  error.value = false;
  try {
    const value = await form.getValues();
    await storeApi.storeAuthService.SendCode({
      email: value.email,
      purpose: mode.value === 'reset' ? 'RESET_PASSWORD' : 'REGISTER',
    });
    notification.success({ message: $t('store.codeSent') });
  } catch (error_) {
    console.error('[StoreEmail]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
async function submit() {
  busy.value = true;
  error.value = false;
  try {
    const validation = await form.validate();
    if (!validation.valid) return;
    const value = await form.getValues();
    if (mode.value === 'login') {
      const result = ticket.value
        ? await storeApi.storeAuthService.Verify({
            ticket: ticket.value,
            code: value.code,
          })
        : await storeApi.storeAuthService.Login({
            email: value.email,
            password: value.password,
            code: '',
          });
      if (result.ticket) {
        ticket.value = result.ticket;
        form.setState({ schema: schema() });
        await form.resetForm();
        return;
      }
      if (!result.accessToken) throw new Error('UNAUTHENTICATED');
      store.setToken(result.accessToken);
      await form.resetForm();
      ticket.value = '';
      await router.replace(afterLoginPath('store', route.query.redirect));
    } else {
      const request = {
        email: value.email,
        password: value.password,
        code: value.code,
      };
      await (mode.value === 'register'
        ? storeApi.storeAuthService.Register(request)
        : storeApi.storeAuthService.ResetPassword(request));
      notification.success({ message: $t('seller.success') });
      await change('login');
    }
  } catch (error_) {
    console.error('[StoreAuth]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-card
      class="mx-auto mt-12 max-w-lg"
      :title="$t(`store.${mode}`)"
      data-testid="store-login"
    >
      <a-space class="mb-4">
        <a-button
          v-for="item in ['login', 'register', 'reset']"
          :key="item"
          :data-testid="`store-mode-${item}`"
          :type="mode === item ? 'primary' : 'default'"
          @click="change(item)"
        >
          {{ $t(`store.${item}`) }}
        </a-button>
      </a-space>
      <a-alert
        v-if="error"
        type="error"
        :message="$t('seller.authFailed')"
        data-testid="store-auth-error"
        class="mb-4"
      />
      <a-alert
        v-if="ticket"
        type="info"
        :message="$t('store.totpTicket')"
        class="mb-4"
      />
      <a-alert
        v-if="mode !== 'login'"
        type="info"
        :message="$t('seller.passwordPolicy')"
        class="mb-4"
      />
      <Form />
      <a-space>
        <a-button
          v-if="mode !== 'login'"
          :loading="busy"
          data-testid="store-send-code"
          @click="code"
        >
          {{ $t('store.sendCode') }}
        </a-button>
        <a-button
          type="primary"
          :loading="busy"
          data-testid="store-submit"
          @click="submit"
        >
          {{ $t('seller.confirm') }}
        </a-button>
        <RouterLink to="/">
          {{ $t('portal.home') }}
        </RouterLink>
      </a-space>
    </a-card>
  </Page>
</template>
