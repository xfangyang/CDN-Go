<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';

import { onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { sellerApi, useSellerAuth } from '#/api';
import { $t } from '#/locales';

const router = useRouter();
const store = useSellerAuth();
const image = ref('');
const captchaId = ref('');
const ticket = ref('');
const enrollment = ref('');
const changePassword = ref(false);
const busy = ref(false);
const error = ref('');
const [LoginForm, loginForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'username',
      componentProps: { 'data-testid': 'seller-username' },
      component: 'Input',
      label: $t('seller.username'),
      rules: 'required',
    },
    {
      fieldName: 'password',
      componentProps: { 'data-testid': 'seller-password' },
      component: 'InputPassword',
      label: $t('seller.password'),
      rules: 'required',
    },
    {
      fieldName: 'captchaValue',
      componentProps: { 'data-testid': 'seller-captcha-value' },
      component: 'Input',
      label: $t('seller.captcha'),
      rules: 'required',
    },
  ],
});
function verificationSchema(mustChange: boolean): VbenFormSchema[] {
  const fields: VbenFormSchema[] = [
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('seller.totp'),
      rules: 'required',
      componentProps: {
        maxlength: 6,
        autocomplete: 'one-time-code',
        'data-testid': 'seller-code',
      },
    },
  ];
  if (mustChange)
    fields.push({
      fieldName: 'newPassword',
      componentProps: { 'data-testid': 'seller-new-password' },
      component: 'InputPassword',
      label: $t('seller.newPassword'),
      rules: 'required',
    });
  return fields;
}
const [VerifyForm, verifyForm] = useVbenForm({
  showDefaultActions: false,
  schema: verificationSchema(false),
});
async function captcha() {
  const result = await sellerApi.sellerAuthService.Captcha({});
  captchaId.value = result.id || '';
  image.value = result.image || '';
}
async function submit() {
  busy.value = true;
  error.value = '';
  try {
    if (ticket.value) {
      const valid = await verifyForm.validate();
      if (!valid.valid) return;
      const value = await verifyForm.getValues();
      const result = await sellerApi.sellerAuthService.Verify({
        ticket: ticket.value,
        code: value.code,
        newPassword: changePassword.value ? value.newPassword : '',
      });
      if (!result.accessToken) throw new Error('UNAUTHENTICATED');
      store.setToken(result.accessToken);
      ticket.value = '';
      enrollment.value = '';
      await verifyForm.resetForm();
      store.profile = await sellerApi.sellerAuthService.Me({});
      notification.success({ message: $t('seller.success') });
      await router.replace('/seller/overview');
    } else {
      const valid = await loginForm.validate();
      if (!valid.valid) return;
      const value = await loginForm.getValues();
      const result = await sellerApi.sellerAuthService.Login({
        username: value.username,
        password: value.password,
        captchaId: captchaId.value,
        captchaValue: value.captchaValue,
      });
      await loginForm.resetForm();
      ticket.value = result.ticket || '';
      enrollment.value = result.enrollmentUri || '';
      changePassword.value = result.mustChangePassword ?? false;
      verifyForm.setState({ schema: verificationSchema(changePassword.value) });
    }
  } catch (error_) {
    console.error('[SellerAuth]', error_);
    error.value = $t('seller.authFailed');
    notification.error({ message: error.value });
    if (!ticket.value) await captcha();
  } finally {
    busy.value = false;
  }
}
onMounted(async () => {
  try {
    await captcha();
  } catch (error_) {
    console.error('[SellerCaptcha]', error_);
    error.value = $t('seller.failed');
  }
});
</script>
<template>
  <Page auto-content-height>
    <a-card
      class="mx-auto mt-12 max-w-lg"
      :title="$t('seller.login')"
      data-testid="seller-login"
    >
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        show-icon
        class="mb-4"
      />
      <template v-if="ticket">
        <a-alert
          v-if="changePassword"
          :message="$t('seller.passwordPolicy')"
          type="info"
          class="mb-4"
        />
        <a-alert
          v-if="enrollment"
          :message="$t('seller.enroll')"
          type="info"
          class="mb-4"
        />
        <a-qrcode v-if="enrollment" :value="enrollment" />
        <VerifyForm />
      </template>
      <template v-else>
        <LoginForm />
        <a-button @click="captcha">
          <img
            v-if="image"
            :src="image"
            :alt="$t('seller.captcha')"
            data-testid="seller-captcha"
          />
        </a-button>
      </template>
      <a-button
        type="primary"
        :loading="busy"
        data-testid="seller-submit"
        @click="submit"
      >
        {{ $t(ticket ? 'seller.verify' : 'seller.login') }}
      </a-button>
    </a-card>
  </Page>
</template>
