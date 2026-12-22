<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { storeApi, useStoreAuth } from '#/api';
import TotpQr from '#/components/totp-qr.vue';
import PageHeader from '#/components/ui/page-header.vue';
import { $t } from '#/locales';

const auth = useStoreAuth();
const router = useRouter();
const uri = ref('');
const busy = ref(false);
const error = ref(false);
const [Form, form] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'password',
      component: 'InputPassword',
      label: $t('store.password'),
      rules: 'required',
      componentProps: { 'data-testid': 'store-security-password' },
    },
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('store.totp'),
      rules: 'required',
      componentProps: { 'data-testid': 'store-security-code', maxlength: 6 },
    },
  ],
});
async function enroll() {
  busy.value = true;
  error.value = false;
  try {
    const result = await storeApi.storeAuthService.EnrollTOTP({});
    uri.value = result.enrollmentUri || '';
  } catch (error_) {
    console.error('[StoreTOTPEnroll]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
async function save(enabled: boolean) {
  const validation = await form.validate();
  if (!validation.valid) return;
  busy.value = true;
  error.value = false;
  try {
    const v = await form.getValues();
    await storeApi.storeAuthService.SetTOTP({
      enabled,
      password: v.password,
      code: v.code,
    });
    uri.value = '';
    await form.resetForm();
    auth.clear();
    notification.success({ message: $t('store.loginAgain') });
    await router.replace('/account/login');
  } catch (error_) {
    console.error('[StoreTOTP]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <Page auto-content-height>
    <div data-testid="store-security">
      <PageHeader :title="$t('store.security')" :note="$t('store.totpInfo')" />
      <div class="lc-sheet max-w-xl">
        <a-alert
          v-if="error"
          type="error"
          :message="$t('seller.failed')"
          data-testid="security-error"
          class="mb-4"
        />
        <a-spin v-if="busy" :spinning="true" data-testid="security-loading" />
        <a-button
          v-if="!auth.profile?.totpEnabled && !uri"
          :loading="busy"
          class="mb-4"
          data-testid="store-totp-enroll"
          @click="enroll"
        >
          {{ $t('store.enableTOTP') }}
        </a-button>
        <TotpQr v-if="uri" :uri="uri" data-testid="store-totp-qr" />
        <Form />
        <a-popconfirm
          :ok-text="$t('seller.confirm')"
          :cancel-text="$t('seller.cancel')"
          :title="$t('store.totpConfirm')"
          @confirm="save(!auth.profile?.totpEnabled)"
        >
          <a-button
            :loading="busy"
            :disabled="!auth.profile?.totpEnabled && !uri"
            data-testid="store-totp-save"
          >
            {{
              $t(
                auth.profile?.totpEnabled
                  ? 'store.disableTOTP'
                  : 'store.enableTOTP',
              )
            }}
          </a-button>
        </a-popconfirm>
      </div>
    </div>
  </Page>
</template>
