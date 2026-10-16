<script setup lang="ts">
import type { StoreSetting } from '#/api';

import { onMounted, ref } from 'vue';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, sellerApi, useSellerAuth } from '#/api';
import { $t } from '#/locales';

const auth = useSellerAuth();
const busy = ref(true);
const error = ref(false);
const mailError = ref(false);
const mailEmpty = ref(false);
const revision = ref('0');
const passwordSet = ref(false);
const names = [
  'title',
  'description',
  'installationGuide',
  'smtpHost',
  'smtpPort',
  'smtpUsername',
  'smtpPassword',
  'smtpFrom',
  'smtpTlsMode',
];
function componentFor(field: string) {
  if (field === 'smtpPassword') return 'InputPassword';
  if (field === 'smtpPort') return 'InputNumber';
  if (field === 'smtpTlsMode') return 'Select';
  return ['description', 'installationGuide'].includes(field)
    ? 'Textarea'
    : 'Input';
}
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: names.map((field) => ({
    fieldName: field,
    component: componentFor(field),
    label: $t(`store.${field}`),
    rules: field === 'title' ? 'required' : undefined,
    componentProps: {
      disabled: !auth.can('cdn:license_store_setting:update'),
      'data-testid': `setting-${field}`,
      ...(field === 'smtpTlsMode'
        ? {
            options: ['SSL', 'START_TLS', 'NONE'].map((value) => ({
              value,
              label: value,
            })),
          }
        : {}),
    },
  })),
});
const [TestForm, testForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'email',
      component: 'Input',
      label: $t('store.testRecipient'),
      rules: 'required',
      componentProps: { 'data-testid': 'smtp-test-email' },
    },
  ],
});
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    height: 350,
    pagerConfig: { pageSize: 10 },
    toolbarConfig: { refresh: true },
    columns: [
      'id',
      'status',
      'attempts',
      'nextAttemptAt',
      'expiresAt',
      'lastError',
    ].map((field) => ({
      field,
      title: $t(`store.${field}`),
      minWidth: 140,
      ...(field.endsWith('At') ? { formatter: 'formatDateTime' } : {}),
    })),
    proxyConfig: {
      ajax: {
        query: async ({
          page,
        }: {
          page: { currentPage: number; pageSize: number };
        }) => {
          mailError.value = false;
          try {
            const result = await sellerApi.storeSettingService.ListMail(
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                orderBy: ['-id'],
              }).toRawParams(),
            );
            mailEmpty.value = !result.items?.length;
            return result;
          } catch (error_) {
            console.error('[StoreMailList]', error_);
            mailError.value = true;
            throw error_;
          }
        },
      },
    },
  },
});
async function load() {
  busy.value = true;
  error.value = false;
  try {
    const d = await sellerApi.storeSettingService.Get({});
    revision.value = d.revision || '0';
    passwordSet.value = !!d.smtpPasswordSet;
    await form.setValues({ ...d, smtpPassword: '' });
  } catch (error_) {
    console.error('[StoreSettingsLoad]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
async function save() {
  const validation = await form.validate();
  if (!validation.valid) return;
  busy.value = true;
  try {
    const v = await form.getValues();
    await sellerApi.storeSettingService.Save({
      ...v,
      revision: revision.value,
    } as StoreSetting);
    await load();
    notification.success({ message: $t('seller.success') });
  } catch (error_) {
    console.error('[StoreSettingsSave]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
async function testMail() {
  const validation = await testForm.validate();
  if (!validation.valid) return;
  busy.value = true;
  try {
    const v = await testForm.getValues();
    await sellerApi.storeSettingService.TestMail({ email: v.email });
    notification.success({ message: $t('store.mailQueued') });
    await grid.reload();
  } catch (error_) {
    console.error('[StoreTestMail]', error_);
    error.value = true;
  } finally {
    busy.value = false;
  }
}
onMounted(load);
</script>
<template>
  <Page auto-content-height>
    <a-card
      :title="$t('seller.store-settings')"
      data-testid="seller-store-settings"
    >
      <a-spin v-if="busy" :spinning="true" data-testid="settings-loading" />
      <a-alert
        v-if="error"
        type="error"
        :message="$t('seller.failed')"
        data-testid="settings-error"
      >
        <template #action>
          <a-button @click="load">
            {{ $t('seller.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-alert
        :message="
          $t(passwordSet ? 'store.passwordStored' : 'store.passwordMissing')
        "
        type="info"
      />
      <Form v-show="!busy && !error" />
      <a-button
        v-if="auth.can('cdn:license_store_setting:update')"
        :loading="busy"
        :disabled="error"
        type="primary"
        data-testid="save-store-settings"
        @click="save"
      >
        {{ $t('seller.confirm') }}
      </a-button>
      <a-divider />
      <TestForm />
      <a-button
        v-if="auth.can('cdn:license_store_setting:update')"
        :loading="busy"
        data-testid="smtp-test-send"
        @click="testMail"
      >
        {{ $t('store.testMail') }}
      </a-button>
      <a-divider> {{ $t('store.mailDeliveries') }} </a-divider>
      <a-button data-testid="mail-refresh" @click="grid.reload()">
        {{ $t('seller.refresh') }}
      </a-button>
      <a-alert
        v-if="mailError"
        type="error"
        :message="$t('seller.failed')"
        data-testid="mail-error"
      >
        <template #action>
          <a-button @click="grid.reload()">
            {{ $t('seller.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-empty
        v-if="mailEmpty && !mailError"
        :description="$t('seller.empty')"
        data-testid="mail-empty"
      />
      <Grid />
    </a-card>
  </Page>
</template>
