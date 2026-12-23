<script lang="ts" setup>
import type { VbenFormSchema } from '@vben/common-ui';

import { computed, h, onMounted, ref } from 'vue';

import { AuthenticationLogin, z } from '@vben/common-ui';
import { AuthCaptcha, AuthHeading } from '@vben/common-ui/auth';
import { $t } from '@vben/locales';

import { fetchGenerateCaptcha } from '#/api/composables';
import { useAuthStore } from '#/stores';

defineOptions({ name: 'Login' });

const authStore = useAuthStore();

const loginRef = ref<InstanceType<typeof AuthenticationLogin>>();
// 验证码状态
const captchaId = ref('');
const captchaImage = ref('');
const captchaLoading = ref(false);

async function refreshCaptcha() {
  captchaLoading.value = true;
  try {
    const resp = await fetchGenerateCaptcha();
    captchaId.value = resp.captchaId ?? '';
    captchaImage.value = resp.imageBase64 ?? '';
  } catch {
    // 验证码获取失败不阻断页面
  } finally {
    captchaLoading.value = false;
  }
}

onMounted(() => {
  refreshCaptcha();
});

// 验证码图片与“换一张”（响应式读取 captchaImage / captchaLoading）
// 作为函数式组件传入 suffix，由 VbenRenderContent 通过 h() 渲染
function reload() {
  if (!captchaLoading.value) refreshCaptcha();
}
const renderCaptcha = () =>
  h(
    AuthCaptcha,
    { alt: 'captcha', image: captchaImage.value, onRefresh: reload },
    {
      default: () =>
        h(
          'button',
          { type: 'button', onClick: reload },
          $t('cdnAuth.captchaRefresh'),
        ),
    },
  );

const formSchema = computed((): VbenFormSchema[] => {
  return [
    {
      component: 'VbenInput',
      componentProps: {
        placeholder: $t('authentication.usernameTip'),
        autocomplete: 'username',
      },
      fieldName: 'username',
      formItemClass: 'is-user',
      hideLabel: false,
      label: $t('authentication.username'),
      rules: z.string().min(1, { message: $t('authentication.usernameTip') }),
    },
    {
      component: 'VbenInputPassword',
      componentProps: {
        placeholder: $t('authentication.password'),
        autocomplete: 'current-password',
      },
      fieldName: 'password',
      formItemClass: 'is-lock',
      hideLabel: false,
      label: $t('authentication.password'),
      rules: z.string().min(1, { message: $t('authentication.passwordTip') }),
    },
    {
      component: 'VbenInput',
      componentProps: {
        placeholder: $t('authentication.captchaTip'),
        autocomplete: 'off',
        class: 'w-auto flex-1 min-w-0',
      },
      fieldName: 'captchaValue',
      formItemClass: 'is-shield',
      hideLabel: false,
      label: $t('authentication.captcha'),
      rules: z.string().min(1, { message: $t('authentication.captchaTip') }),
      suffix: renderCaptcha,
    },
  ];
});

// 包装 authLogin：提交时把 captchaId 一并传入
async function handleSubmit(values: Record<string, any>) {
  const result = await authStore.authLogin({
    ...values,
    captchaId: captchaId.value,
  });
  // 登录失败时刷新验证码：旧的已经作废，填过的内容一起清掉。
  if (!result?.userInfo) {
    loginRef.value?.getFormApi().setFieldValue('captchaValue', '');
    refreshCaptcha();
  }
}
</script>

<template>
  <AuthenticationLogin
    ref="loginRef"
    :form-schema="formSchema"
    :loading="authStore.loginLoading"
    :show-code-login="false"
    :show-forget-password="false"
    :show-qrcode-login="false"
    :show-register="false"
    :show-third-party-login="false"
    @submit="handleSubmit"
  >
    <template #title>
      <AuthHeading
        :subtitle="$t('cdnAuth.signInHint')"
        :title="$t('cdnAuth.signIn')"
      />
    </template>
  </AuthenticationLogin>
</template>
