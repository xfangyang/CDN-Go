<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type { AuthStep } from '#/utils/auth-error';

import { ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { AuthHeading } from '@vben/common-ui/auth';
import { preferences } from '@vben/preferences';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { storeApi, useStoreAuth } from '#/api';
import AuthFrame from '#/components/ui/auth-frame.vue';
import { $t } from '#/locales';
import { afterLoginPath } from '#/router/navigation';
import { authErrorMessage } from '#/utils/auth-error';

const mode = ref<'login' | 'register' | 'reset'>('login');
const modes = ['login', 'register', 'reset'] as const;
const busy = ref(false);
const error = ref('');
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
    formItemClass: { code: 'is-shield', email: 'is-mail', password: 'is-lock' }[
      field
    ],
    component: field === 'password' ? 'InputPassword' : 'Input',
    label: $t(`store.${field}`),
    rules: 'required',
    componentProps: {
      'data-testid': `store-${field}`,
      placeholder: $t(
        `cdnAuth.${
          field === 'password' && mode.value !== 'login'
            ? 'newPasswordTip'
            : `${field}Tip`
        }`,
      ),
      autocomplete: {
        password: mode.value === 'login' ? 'current-password' : 'new-password',
        code: 'one-time-code',
        email: 'email',
      }[field],
    },
  }));
}
const [Form, form] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: schema(),
});
// 切换语言后重新生成字段文案。
watch(
  () => preferences.app.locale,
  () => form.setState({ schema: schema() }),
);
const submitKey = {
  login: 'cdnAuth.signIn',
  register: 'cdnAuth.register',
  reset: 'cdnAuth.resetPassword',
};
async function change(value: 'login' | 'register' | 'reset') {
  ticket.value = '';
  mode.value = value;
  form.setState({ schema: schema() });
  await form.resetForm();
}
async function code() {
  busy.value = true;
  error.value = '';
  try {
    const value = await form.getValues();
    await storeApi.storeAuthService.SendCode({
      email: value.email,
      purpose: mode.value === 'reset' ? 'RESET_PASSWORD' : 'REGISTER',
    });
    notification.success({ message: $t('store.codeSent') });
  } catch (error_) {
    console.error('[StoreEmail]', error_);
    error.value = authErrorMessage(error_, 'emailCode');
  } finally {
    busy.value = false;
  }
}
async function submit() {
  busy.value = true;
  error.value = '';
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
    let step: AuthStep = 'emailCode';
    if (mode.value === 'login') step = ticket.value ? 'totp' : 'email';
    error.value = authErrorMessage(error_, step);
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <AuthFrame portal="store">
    <div data-testid="store-login">
      <AuthHeading
        :subtitle="$t('cdnAuth.welcomeHint')"
        :title="$t('cdnAuth.welcome')"
      />
      <div class="cdn-auth-tabs">
        <button
          v-for="item in modes"
          :key="item"
          type="button"
          :class="{ 'is-current': mode === item }"
          :data-testid="`store-mode-${item}`"
          :aria-pressed="mode === item"
          @click="change(item)"
        >
          {{ $t(`store.${item}`) }}
        </button>
      </div>
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="store-auth-error"
      />
      <a-alert v-if="ticket" type="info" :message="$t('store.totpTicket')" />
      <a-alert
        v-if="mode !== 'login'"
        type="info"
        :message="$t('seller.passwordPolicy')"
      />
      <Form />
      <div class="cdn-auth-actions">
        <a-button
          v-if="mode !== 'login'"
          block
          :loading="busy"
          data-testid="store-send-code"
          @click="code"
        >
          {{ $t('store.sendCode') }}
        </a-button>
        <a-button
          type="primary"
          block
          :loading="busy"
          data-testid="store-submit"
          @click="submit"
        >
          {{ $t(ticket ? 'seller.verify' : submitKey[mode]) }}
        </a-button>
      </div>
      <div class="cdn-auth-foot">
        <RouterLink to="/">{{ $t('cdnAuth.home') }}</RouterLink>
      </div>
    </div>
  </AuthFrame>
</template>
