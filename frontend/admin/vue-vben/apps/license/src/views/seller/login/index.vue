<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';

import { h, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { AuthCaptcha, AuthHeading } from '@vben/common-ui/auth';
import { preferences } from '@vben/preferences';

import { Button, notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { sellerApi, useSellerAuth } from '#/api';
import TotpQr from '#/components/totp-qr.vue';
import AuthFrame from '#/components/ui/auth-frame.vue';
import { $t } from '#/locales';
import { afterLoginPath } from '#/router/navigation';
import { authErrorMessage } from '#/utils/auth-error';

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
function loginSchema(): VbenFormSchema[] {
  return [
    {
      fieldName: 'username',
      formItemClass: 'is-user',
      componentProps: {
        autocomplete: 'username',
        'data-testid': 'seller-username',
        placeholder: $t('cdnAuth.accountTip'),
      },
      component: 'Input',
      label: $t('seller.username'),
      rules: 'required',
    },
    {
      fieldName: 'password',
      formItemClass: 'is-lock',
      componentProps: {
        autocomplete: 'current-password',
        'data-testid': 'seller-password',
        placeholder: $t('cdnAuth.passwordTip'),
      },
      component: 'InputPassword',
      label: $t('seller.password'),
      rules: 'required',
    },
    {
      fieldName: 'captchaValue',
      formItemClass: 'is-shield',
      componentProps: {
        autocomplete: 'off',
        'data-testid': 'seller-captcha-value',
        placeholder: $t('cdnAuth.captchaTip'),
      },
      component: 'Input',
      label: $t('seller.captcha'),
      rules: 'required',
      suffix: () => renderCaptcha(),
    },
  ];
}
const [LoginForm, loginForm] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: loginSchema(),
});
function verificationSchema(mustChange: boolean): VbenFormSchema[] {
  const fields: VbenFormSchema[] = [
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('seller.totp'),
      rules: 'required',
      formItemClass: 'is-shield',
      componentProps: {
        placeholder: $t('cdnAuth.totpTip'),
        maxlength: 6,
        autocomplete: 'one-time-code',
        'data-testid': 'seller-code',
      },
    },
  ];
  if (mustChange)
    fields.push({
      fieldName: 'newPassword',
      formItemClass: 'is-lock',
      componentProps: {
        autocomplete: 'new-password',
        'data-testid': 'seller-new-password',
        placeholder: $t('cdnAuth.newPasswordTip'),
      },
      component: 'InputPassword',
      label: $t('seller.newPassword'),
      rules: 'required',
    });
  return fields;
}
const [VerifyForm, verifyForm] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: verificationSchema(false),
});
function renderCaptcha() {
  return h(
    AuthCaptcha,
    {
      alt: $t('seller.captcha'),
      image: image.value,
      testid: 'seller-captcha',
      onRefresh: captcha,
    },
    {
      default: () =>
        h(
          Button,
          {
            type: 'link',
            loading: captchaLoading.value,
            'data-testid': 'captcha-refresh',
            onClick: captcha,
          },
          () => $t('cdnAuth.captchaRefresh'),
        ),
    },
  );
}
// 切换语言后重新生成字段文案。
watch(
  () => preferences.app.locale,
  () => {
    loginForm.setState({ schema: loginSchema() });
    verifyForm.setState({ schema: verificationSchema(changePassword.value) });
  },
);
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
    error.value = authErrorMessage(error_, ticket.value ? 'totp' : 'account');
    notification.error({ message: error.value });
    if (!ticket.value) {
      loginForm.setFieldValue?.('captchaValue', '');
      await captcha();
    }
  } finally {
    busy.value = false;
  }
}
onMounted(captcha);
</script>
<template>
  <AuthFrame portal="seller">
    <div data-testid="seller-login">
      <AuthHeading :title="$t('seller.login')" />
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        show-icon
        data-testid="seller-auth-error"
      />
      <template v-if="ticket">
        <a-alert
          v-if="changePassword"
          :message="$t('seller.passwordPolicy')"
          type="info"
        />
        <a-alert v-if="enrollment" :message="$t('seller.enroll')" type="info" />
        <TotpQr v-if="enrollment" :uri="enrollment" />
        <VerifyForm />
      </template>
      <template v-else>
        <a-alert
          v-if="captchaFailed"
          type="error"
          :message="$t('seller.failed')"
          data-testid="captcha-error"
        />
        <LoginForm />
      </template>
      <a-button
        block
        type="primary"
        :loading="busy"
        :disabled="!ticket && (!captchaId || captchaLoading)"
        data-testid="seller-submit"
        @click="submit"
      >
        {{ $t(ticket ? 'seller.verify' : 'cdnAuth.signIn') }}
      </a-button>
    </div>
  </AuthFrame>
</template>
