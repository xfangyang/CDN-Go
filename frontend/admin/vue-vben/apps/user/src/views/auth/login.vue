<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { userApi, useUserLogin } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';
import { setCaptchaHeaders } from '#/transport/rest/client';
import { encryptPassword } from '#/utils/crypto';

const router = useRouter();
const auth = useUserAuth();
const mutation = useUserLogin();
const image = ref('');
const captchaId = ref('');
const loading = ref(false);
const error = ref('');
const [LoginForm, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'username',
      component: 'Input',
      label: $t('account.username'),
      rules: 'required',
      componentProps: {
        autocomplete: 'username',
        'data-testid': 'user-username',
      },
    },
    {
      fieldName: 'password',
      component: 'InputPassword',
      label: $t('account.password'),
      rules: 'required',
      componentProps: {
        autocomplete: 'current-password',
        'data-testid': 'user-password',
      },
    },
    {
      fieldName: 'captcha',
      component: 'Input',
      label: $t('account.captcha'),
      rules: 'required',
      componentProps: { 'data-testid': 'user-captcha-value' },
    },
  ],
});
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
    await captcha();
    error.value =
      error_ instanceof Error ? error_.message : $t('account.failed');
  }
}
onMounted(captcha);
</script>

<template>
  <Page auto-content-height>
    <a-card
      class="mx-auto mt-12 max-w-lg"
      :title="$t('account.login')"
      data-testid="user-login"
    >
      <a-alert
        v-if="error"
        class="mb-4"
        type="error"
        :message="error"
        data-testid="user-auth-error"
      />

      <LoginForm />

      <a-alert
        v-if="
          $route.query.registered || $route.query.reset || $route.query.bound
        "
        type="success"
        :message="$t('registration.signInAgain')"
        data-testid="user-auth-success"
      />

      <!-- D1：验证码图片放在固定高度的按钮之外，避免撑出卡片。 -->
      <div class="mb-4 flex flex-wrap items-center gap-3">
        <img
          v-if="image"
          :src="image"
          :alt="$t('account.captcha')"
          class="h-20 max-w-full rounded"
          data-testid="user-captcha"
        />
        <a-button
          type="link"
          :loading="loading"
          data-testid="user-captcha-refresh"
          @click="captcha"
        >
          {{ $t('account.refreshCaptcha') }}
        </a-button>
      </div>

      <a-button
        type="primary"
        block
        :loading="mutation.isPending.value"
        :disabled="!captchaId || loading"
        data-testid="user-login-submit"
        @click="submit"
      >
        {{ $t('account.login') }}
      </a-button>

      <a-space class="mt-4">
        <router-link to="/auth/register" data-testid="user-register-link">
          {{ $t('registration.register') }}
        </router-link>

        <router-link to="/auth/forgot-password" data-testid="user-forgot-link">
          {{ $t('registration.forgot') }}
        </router-link>
      </a-space>
    </a-card>
  </Page>
</template>
