<script setup lang="ts">
import type { StoreSetting } from '#/api';

import { onMounted, ref } from 'vue';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, sellerApi, useSellerAuth } from '#/api';
import { $t } from '#/locales';

import { columnWidth } from '../columns';
import { formatCell } from './format';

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
const textRows: Record<string, number> = {
  description: 3,
  installationGuide: 8,
};
const [Form, form] = useVbenForm({
  // 标签放在控件上方，长标签不再挤成三行。 / Long labels sit above the control.
  layout: 'vertical',
  showDefaultActions: false,
  schema: names.map((field) => ({
    fieldName: field,
    component: componentFor(field),
    label: $t(`store.${field}`),
    rules: field === 'title' ? 'required' : undefined,
    componentProps: {
      disabled: !auth.can('cdn:license_store_setting:update'),
      'data-testid': `setting-${field}`,
      ...(textRows[field] ? { rows: textRows[field] } : {}),
      ...(field === 'smtpTlsMode'
        ? {
            options: ['SSL', 'START_TLS', 'NONE'].map((value) => ({
              value,
              label: $t(`store.smtpTls_${value}`),
            })),
          }
        : {}),
    },
  })),
});
const [TestForm, testForm] = useVbenForm({
  layout: 'vertical',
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
    maxHeight: 400,
    pagerConfig: { pageSize: 10 },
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
      minWidth: columnWidth(field),
      formatter: field.endsWith('At')
        ? 'formatDateTime'
        : ({ cellValue }: { cellValue: unknown }) =>
            formatCell(field, cellValue),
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
      <div class="max-w-3xl">
        <a-alert
          :message="
            $t(passwordSet ? 'store.passwordStored' : 'store.passwordMissing')
          "
          type="info"
          class="mb-4"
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
          {{ $t('seller.save') }}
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
      </div>
      <a-divider> {{ $t('store.mailDeliveries') }} </a-divider>
      <a-button class="mb-4" data-testid="mail-refresh" @click="grid.reload()">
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
      <Grid>
        <template #empty>
          <a-empty
            v-if="mailEmpty && !mailError"
            :description="$t('seller.empty')"
            data-testid="mail-empty"
          />
        </template>
      </Grid>
    </a-card>
  </Page>
</template>
