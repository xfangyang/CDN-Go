<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';

import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { sellerApi, useSellerAuth } from '#/api';
import TotpQr from '#/components/totp-qr.vue';
import AuthFrame from '#/components/ui/auth-frame.vue';
import { $t } from '#/locales';
import { afterLoginPath } from '#/router/navigation';

const router = useRouter();
const route = useRoute();
const store = useSellerAuth();
const image = ref('');
const captchaId = ref('');
const captchaLoading = ref(false);
const captchaFailed = ref(false);
const ticket = ref('');
const enrollment = ref('');
const changePassword = ref(false);
const busy = ref(false);
const error = ref('');
const [LoginForm, loginForm] = useVbenForm({
  layout: 'vertical',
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
  layout: 'vertical',
  showDefaultActions: false,
  schema: verificationSchema(false),
});
async function captcha() {
  captchaLoading.value = true;
  captchaFailed.value = false;
  try {
    const result = await sellerApi.sellerAuthService.Captcha({});
    captchaId.value = result.id || '';
    image.value = result.image || '';
  } catch (error_) {
    console.error('[SellerCaptcha]', error_);
    captchaId.value = '';
    image.value = '';
    captchaFailed.value = true;
  } finally {
    captchaLoading.value = false;
  }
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
      await router.replace(afterLoginPath('seller', route.query.redirect));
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
onMounted(captcha);
</script>
<template>
  <AuthFrame :title="$t('seller.brand')" :note="$t('portal.sellerNote')">
    <div data-testid="seller-login">
      <h2 class="lc-serif lc-form-title">{{ $t('seller.login') }}</h2>
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        show-icon
        class="mb-4"
        data-testid="seller-auth-error"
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
        <TotpQr v-if="enrollment" :uri="enrollment" />
        <VerifyForm />
      </template>
      <template v-else>
        <a-alert
          v-if="captchaFailed"
          type="error"
          :message="$t('seller.failed')"
          class="mb-4"
          data-testid="captcha-error"
        />
        <LoginForm />
        <!-- 验证码单独成行：放在按钮里会被按钮高度裁到卡片外。 -->
        <div class="mb-6 flex flex-wrap items-center gap-3">
          <img
            v-if="image"
            class="border-border h-14 max-w-full cursor-pointer rounded border bg-white"
            :src="image"
            :alt="$t('seller.captcha')"
            data-testid="seller-captcha"
            @click="captcha"
          />
          <a-button
            type="link"
            :loading="captchaLoading"
            data-testid="captcha-refresh"
            @click="captcha"
          >
            {{ $t('seller.refreshCaptcha') }}
          </a-button>
        </div>
      </template>
      <a-button
        block
        size="large"
        type="primary"
        :loading="busy"
        :disabled="!ticket && (!captchaId || captchaLoading)"
        data-testid="seller-submit"
        @click="submit"
      >
        {{ $t(ticket ? 'seller.verify' : 'seller.login') }}
      </a-button>
    </div>
  </AuthFrame>
</template>
<style scoped>
.lc-form-title {
  margin: 0 0 20px;
  font-size: 22px;
}
</style>
