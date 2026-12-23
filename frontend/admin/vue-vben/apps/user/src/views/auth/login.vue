<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';

import { AuthCaptcha, AuthHeading } from '@vben/common-ui/auth';

import { Button } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { userApi, useUserLogin } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';
import { setCaptchaHeaders } from '#/transport/rest/client';
import { authErrorMessage } from '#/utils/auth-error';
import { encryptPassword } from '#/utils/crypto';

const router = useRouter();
const auth = useUserAuth();
const mutation = useUserLogin();
const image = ref('');
const captchaId = ref('');
const loading = ref(false);
const error = ref('');
const [LoginForm, form] = useVbenForm({
  commonConfig: { hideRequiredMark: true },
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'username',
      formItemClass: 'is-user',
      component: 'Input',
      label: $t('account.username'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.usernameTip'),
        autocomplete: 'username',
        'data-testid': 'user-username',
      },
    },
    {
      fieldName: 'password',
      formItemClass: 'is-lock',
      component: 'InputPassword',
      label: $t('account.password'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.passwordTip'),
        autocomplete: 'current-password',
        'data-testid': 'user-password',
      },
    },
    {
      fieldName: 'captcha',
      formItemClass: 'is-shield',
      component: 'Input',
      label: $t('account.captcha'),
      rules: 'required',
      componentProps: {
        placeholder: $t('cdnAuth.captchaTip'),
        autocomplete: 'off',
        'data-testid': 'user-captcha-value',
      },
      suffix: () => renderCaptcha(),
    },
  ],
});
// 图片放在“换一张”按钮之外：固定高度的按钮会把它裁掉（S9 D1）。
function renderCaptcha() {
  return h(
    AuthCaptcha,
    {
      alt: $t('account.captcha'),
      image: image.value,
      testid: 'user-captcha',
      onRefresh: captcha,
    },
    {
      default: () =>
        h(
          Button,
          {
            type: 'link',
            loading: loading.value,
            'data-testid': 'user-captcha-refresh',
            onClick: captcha,
          },
          () => $t('cdnAuth.captchaRefresh'),
        ),
    },
  );
}
async function captcha() {
  loading.value = true;
  captchaId.value = '';
  try {
    const value = await userApi.userAuthService.Captcha({});
    captchaId.value = value.captchaId || '';
    image.value = value.imageBase64 || '';
    error.value = '';
  } catch {
    image.value = '';
    error.value = $t('account.captchaFailed');
  } finally {
    loading.value = false;
  }
}
async function submit() {
  const validation = await form.validate();
  if (!validation.valid) return;
  error.value = '';
  try {
    const values = await form.getValues();
    setCaptchaHeaders(captchaId.value, values.captcha);
    const response = await mutation.mutateAsync({
      username: values.username,
      password: await encryptPassword(values.password),
      grant_type: 'password',
    });
    await form.resetForm();
    const target = auth.accept(response);
    const redirect = router.currentRoute.value.query.redirect;
    const safeRedirect =
      typeof redirect === 'string' &&
      redirect.startsWith('/') &&
      !redirect.startsWith('//') &&
      !redirect.includes('\\') &&
      router.resolve(redirect).meta.portal === 'user';
    await router.replace(
      target === '/account/security' && safeRedirect ? redirect : target,
    );
  } catch (error_) {
    // 验证码用一次就作废：换一张图，同时清掉已经填的内容。
    form.setFieldValue?.('captcha', '');
    await captcha();
    error.value = authErrorMessage(error_);
  }
}
onMounted(captcha);
</script>

<template>
  <div data-testid="user-login">
    <AuthHeading
      :subtitle="$t('cdnAuth.signInHint')"
      :title="$t('cdnAuth.signIn')"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="user-auth-error"
    />
    <a-alert
      v-if="$route.query.registered || $route.query.reset || $route.query.bound"
      type="success"
      :message="$t('registration.signInAgain')"
      data-testid="user-auth-success"
    />

    <LoginForm />

    <a-button
      type="primary"
      block
      :loading="mutation.isPending.value"
      :disabled="!captchaId || loading"
      data-testid="user-login-submit"
      @click="submit"
    >
      {{ $t('cdnAuth.signIn') }}
    </a-button>

    <div class="cdn-auth-foot">
      <span>
        {{ $t('cdnAuth.noAccount') }}
        <router-link to="/auth/register" data-testid="user-register-link">
          {{ $t('registration.register') }}
        </router-link>
      </span>
      <router-link to="/auth/forgot-password" data-testid="user-forgot-link">
        {{ $t('registration.forgot') }}
      </router-link>
    </div>
  </div>
</template>
