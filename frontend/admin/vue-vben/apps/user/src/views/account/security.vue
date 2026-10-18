<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { Modal, notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useAccountSecurity, userApi } from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';
import { encryptPassword } from '#/utils/crypto';

const status = useAccountSecurity();
const auth = useUserAuth();
const router = useRouter();
const busy = ref(false);
const error = ref('');
const enrollment = ref<{
  operationId: string;
  secret: string;
  url: string;
} | null>(null);
const [PasswordForm, passwordForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'current',
      component: 'InputPassword',
      label: $t('account.currentPassword'),
      rules: 'required',
      componentProps: {
        autocomplete: 'current-password',
        'data-testid': 'user-current-password',
      },
    },
    {
      fieldName: 'password',
      component: 'InputPassword',
      label: $t('account.newPassword'),
      rules: 'required',
      componentProps: {
        autocomplete: 'new-password',
        'data-testid': 'user-new-password',
      },
    },
  ],
});
const [CodeForm, codeForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('account.totp'),
      rules: 'required',
      componentProps: {
        maxlength: 6,
        autocomplete: 'one-time-code',
        'data-testid': 'user-security-code',
      },
    },
  ],
});
const [RemovalForm, removalForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'current',
      component: 'InputPassword',
      label: $t('account.currentPassword'),
      rules: 'required',
      componentProps: {
        autocomplete: 'current-password',
        'data-testid': 'user-mfa-current-password',
      },
    },
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('account.totp'),
      rules: 'required',
      componentProps: {
        maxlength: 6,
        autocomplete: 'one-time-code',
        'data-testid': 'user-mfa-removal-code',
      },
    },
  ],
});
async function run(action: () => Promise<void>) {
  error.value = '';
  busy.value = true;
  try {
    await action();
    notification.success({ message: $t('account.success') });
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('account.failed');
  } finally {
    busy.value = false;
  }
}
async function changePassword() {
  const validation = await passwordForm.validate();
  if (!validation.valid) return;
  Modal.confirm({
    title: $t('account.confirmChange'),
    onOk: () =>
      run(async () => {
        const values = await passwordForm.getValues();
        await userApi.userAccountService.ChangePassword({
          oldPassword: await encryptPassword(values.current),
          newPassword: await encryptPassword(values.password),
        });
        await passwordForm.resetForm();
        auth.clear();
        await router.replace('/auth/login');
      }),
  });
}
async function start() {
  await run(async () => {
    const value = await userApi.userAccountService.StartEnroll({
      method: 'TOTP',
    });
    enrollment.value = {
      operationId: value.operationId || '',
      secret: value.totp?.secret || '',
      url: value.totp?.qrCodeDataUri || '',
    };
  });
}
async function confirm() {
  const validation = await codeForm.validate();
  if (!validation.valid || !enrollment.value) return;
  await run(async () => {
    const values = await codeForm.getValues();
    const result = await userApi.userAccountService.ConfirmEnroll({
      method: 'TOTP',
      operationId: enrollment.value?.operationId,
      totpCode: values.code,
    });
    if (!result.success) throw new Error($t('account.invalidCode'));
    enrollment.value = null;
    await codeForm.resetForm();
    await status.refetch();
  });
}
async function disable() {
  const validation = await removalForm.validate();
  if (!validation.valid) return;
  const values = await removalForm.getValues();
  Modal.confirm({
    title: $t('account.confirmDisable'),
    onOk: () =>
      run(async () => {
        await userApi.userAccountService.DisableMfa({
          method: 'TOTP',
          currentPassword: await encryptPassword(values.current),
          totpCode: values.code,
        });
        await removalForm.resetForm();
        await status.refetch();
      }),
  });
}
</script>
<template>
  <Page auto-content-height>
    <a-card
      :title="$t('account.security')"
      class="mx-auto max-w-2xl"
      data-testid="user-security"
    >
      <a-alert
        v-if="error"
        class="mb-4"
        type="error"
        :message="error"
        data-testid="user-security-error"
      />
      <a-spin :spinning="status.isLoading.value">
        <a-alert
          v-if="status.isError.value"
          type="error"
          :message="$t('account.failed')"
        >
          <template #action>
            <a-button @click="status.refetch()">
              {{ $t('account.retry') }}
            </a-button>
          </template>
        </a-alert>
        <template v-else-if="status.data.value">
          <PasswordForm />
          <a-button
            :loading="busy"
            data-testid="user-change-password"
            @click="changePassword"
          >
            {{ $t('account.changePassword') }}
          </a-button>
          <p class="my-4" data-testid="user-mfa-status">
            {{
              $t(
                status.data.value.enabled
                  ? 'account.enabled'
                  : 'account.disabled',
              )
            }}
          </p>
          <template v-if="enrollment">
            <a-alert type="info" :message="$t('account.enrollHint')" />
            <img :src="enrollment.url" :alt="$t('account.mfa')" />
            <code data-testid="user-enroll-secret">{{
              enrollment.secret
            }}</code>
            <CodeForm />
            <a-button
              :loading="busy"
              data-testid="user-enroll-confirm"
              @click="confirm"
            >
              {{ $t('account.verify') }}
            </a-button>
            <a-button @click="enrollment = null">
              {{ $t('account.cancel') }}
            </a-button>
          </template>
          <template v-else-if="status.data.value.enabled">
            <RemovalForm />
            <a-button
              danger
              :loading="busy"
              data-testid="user-mfa-disable"
              @click="disable"
            >
              {{ $t('account.disableMfa') }}
            </a-button>
          </template>
          <a-button
            v-else
            :loading="busy"
            data-testid="user-enroll-start"
            @click="start"
          >
            {{ $t('account.enableMfa') }}
          </a-button>
        </template>
      </a-spin>
    </a-card>
  </Page>
</template>
