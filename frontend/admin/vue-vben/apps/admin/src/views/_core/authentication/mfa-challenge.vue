<script lang="ts" setup>
import type { VbenFormSchema } from '@vben/common-ui';

import { computed, onMounted } from 'vue';
import { useRoute } from 'vue-router';

import { AuthenticationLogin, z } from '@vben/common-ui';
import { AuthHeading } from '@vben/common-ui/auth';
import { $t } from '@vben/locales';
import { useAccessStore } from '@vben/stores';

import { router } from '#/router';
import { useAuthStore } from '#/stores';

defineOptions({ name: 'MfaChallenge' });

const authStore = useAuthStore();
const accessStore = useAccessStore();
const route = useRoute();

const formSchema = computed((): VbenFormSchema[] => {
  return [
    {
      component: 'VbenInput',
      componentProps: {
        placeholder: $t('authentication.mfaCodePlaceholder'),
        autocomplete: 'one-time-code',
        inputmode: 'numeric',
        maxlength: 6,
      },
      fieldName: 'totpCode',
      formItemClass: 'is-shield',
      hideLabel: false,
      label: $t('authentication.mfaCodeLabel'),
      rules: z
        .string()
        .min(1, { message: $t('authentication.mfaCodeRequired') })
        .regex(/^\d{6}$/, { message: $t('authentication.mfaCodeFormatError') }),
    },
  ];
});

async function handleSubmit(values: Record<string, any>) {
  if (!accessStore.mfaOperationId) {
    await router.push({ name: 'Login' });
    return;
  }
  // 验证成功后回到进入登录流程前的原目标页（由 store 登录分支透传）
  const redirect = (route.query.redirect as string) || '';
  const safeRedirect =
    redirect.startsWith('/') && !redirect.startsWith('//') ? redirect : '';
  // 有 redirect 才传 onSuccess（覆盖默认 homePath 跳转）；空时走默认跳转
  const result = await authStore.completeMfaChallenge(
    values.totpCode,
    safeRedirect
      ? async () => {
          await router.replace(safeRedirect);
        }
      : undefined,
  );
  if (!result && !accessStore.mfaOperationId) {
    // 这一步已经作废（错误已提示）：回登录页重新走流程。动态码输错时留在本页重试。
    await router.push({ name: 'Login' });
  }
}

async function handleCancel() {
  accessStore.mfaOperationId = null;
  await router.push({ name: 'Login' });
}

onMounted(() => {
  // 直接访问挑战页但无待验证状态时，回登录页
  if (!accessStore.mfaOperationId) {
    router.push({ name: 'Login' });
  }
});
</script>

<template>
  <AuthenticationLogin
    :form-schema="formSchema"
    :loading="authStore.loginLoading"
    :show-code-login="false"
    :show-forget-password="false"
    :show-qrcode-login="false"
    :show-register="false"
    :show-remember-me="false"
    :show-third-party-login="false"
    :submit-button-text="$t('authentication.mfaVerify')"
    @submit="handleSubmit"
  >
    <template #title>
      <AuthHeading
        :subtitle="$t('authentication.mfaDesc')"
        :title="$t('authentication.mfaTitle')"
      />
    </template>
    <!-- AuthenticationLogin 不原生提供取消按钮 -->
    <template #to-register>
      <button
        type="button"
        class="cdn-auth-secondary mt-2"
        @click="handleCancel"
      >
        {{ $t('authentication.mfaCancel') }}
      </button>
    </template>
  </AuthenticationLogin>
</template>
