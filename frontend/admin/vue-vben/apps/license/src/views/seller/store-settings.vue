<script setup lang="ts">
import type { StoreSetting } from '#/api';

import { onMounted, ref } from 'vue';

import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import { PaginationQuery, sellerApi, useSellerAuth } from '#/api';
import PageHeader from '#/components/ui/page-header.vue';
import StatusChip from '#/components/ui/status-chip.vue';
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
  // 商店内容占整行，SMTP 各项两两并排。 / Text spans the row, SMTP pairs up.
  wrapperClass: 'grid-cols-1 md:grid-cols-2 gap-x-4',
  schema: names.map((field) => ({
    fieldName: field,
    formItemClass: field.startsWith('smtp') ? '' : 'md:col-span-2',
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
      ...(field === 'status' ? { slots: { default: 'status' } } : {}),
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
    <div data-testid="seller-store-settings">
      <PageHeader
        :title="$t('seller.store-settings')"
        :note="$t('seller.note_store-settings')"
      >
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
      </PageHeader>
      <a-spin v-if="busy" :spinning="true" data-testid="settings-loading" />
      <a-alert
        v-if="error"
        type="error"
        class="mb-4"
        :message="$t('seller.failed')"
        data-testid="settings-error"
      >
        <template #action>
          <a-button @click="load">
            {{ $t('seller.retry') }}
          </a-button>
        </template>
      </a-alert>
      <div class="lc-settings">
        <section class="lc-sheet">
          <p class="lc-sheet-note">
            {{
              $t(passwordSet ? 'store.passwordStored' : 'store.passwordMissing')
            }}
          </p>
          <Form v-show="!busy && !error" />
        </section>
        <section class="lc-sheet">
          <h2 class="lc-sheet-title">{{ $t('store.testMail') }}</h2>
          <TestForm />
          <a-button
            v-if="auth.can('cdn:license_store_setting:update')"
            :loading="busy"
            data-testid="smtp-test-send"
            @click="testMail"
          >
            {{ $t('store.testMail') }}
          </a-button>
        </section>
      </div>
      <section class="lc-sheet mt-4">
        <div class="lc-toolbar justify-between">
          <h2 class="lc-sheet-title">{{ $t('store.mailDeliveries') }}</h2>
          <a-button data-testid="mail-refresh" @click="grid.reload()">
            {{ $t('seller.refresh') }}
          </a-button>
        </div>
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
          <template #status="{ row }">
            <StatusChip
              :value="row.status"
              :label="formatCell('status', row.status)"
            />
          </template>
          <template #empty>
            <a-empty
              v-if="mailEmpty && !mailError"
              :description="$t('seller.empty')"
              data-testid="mail-empty"
            />
          </template>
        </Grid>
      </section>
    </div>
  </Page>
</template>
<style scoped>
.lc-settings {
  display: grid;
  grid-template-columns: minmax(0, 2fr) minmax(280px, 1fr);
  gap: 16px;
  align-items: start;
}

.lc-settings .lc-sheet {
  margin: 0;
}

@media (max-width: 1100px) {
  html .lc-settings {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
