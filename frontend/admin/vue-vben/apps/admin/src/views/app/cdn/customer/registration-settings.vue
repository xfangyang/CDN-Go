<script setup lang="ts">
import { ref, watch } from 'vue';

import { Page } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import {
  useCdnMailSetting,
  useCdnRegistrationSetting,
  useTestCdnMail,
  useUpdateCdnMail,
  useUpdateCdnRegistration,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const props = defineProps<{ section?: 'mail' | 'user' }>();
const registration = useCdnRegistrationSetting();
const mail = useCdnMailSetting();
const saveRegistration = useUpdateCdnRegistration();
const saveMail = useUpdateCdnMail();
const testMail = useTestCdnMail();
const error = ref('');
const success = ref('');
const [RegistrationForm, registrationForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'enabled',
      component: 'Switch',
      label: $t('cdn.registrationEnabled'),
      componentProps: { 'data-testid': 'registration-enabled' },
    },
  ],
});
const [MailForm, mailForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'host',
      component: 'Input',
      label: $t('cdn.smtpHost'),
      rules: 'required',
      componentProps: { 'data-testid': 'smtp-host' },
    },
    {
      fieldName: 'port',
      component: 'InputNumber',
      label: $t('cdn.smtpPort'),
      rules: 'required',
      componentProps: { min: 1, max: 65_535, 'data-testid': 'smtp-port' },
    },
    {
      fieldName: 'tlsMode',
      component: 'Select',
      label: $t('cdn.smtpTls'),
      rules: 'selectRequired',
      componentProps: {
        options: [
          { value: 'NONE', label: 'NONE' },
          { value: 'START_TLS', label: 'STARTTLS' },
          { value: 'SSL', label: 'TLS' },
        ],
        'data-testid': 'smtp-tls',
      },
    },
    {
      fieldName: 'username',
      component: 'Input',
      label: $t('cdn.smtpUser'),
      componentProps: { 'data-testid': 'smtp-username', autocomplete: 'off' },
    },
    {
      fieldName: 'from',
      component: 'Input',
      label: $t('cdn.smtpFrom'),
      rules: 'required',
      componentProps: { 'data-testid': 'smtp-from' },
    },
    {
      fieldName: 'password',
      component: 'InputPassword',
      label: $t('cdn.smtpPassword'),
      componentProps: {
        'data-testid': 'smtp-password',
        autocomplete: 'new-password',
      },
    },
  ],
});
const [TestForm, testForm] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'email',
      component: 'Input',
      label: $t('cdn.testEmail'),
      rules: 'required',
      componentProps: { 'data-testid': 'smtp-test-email' },
    },
  ],
});
watch(
  registration.data,
  (data) => {
    if (data) void registrationForm.setValues({ enabled: data.enabled });
  },
  { immediate: true },
);
watch(
  mail.data,
  (data) => {
    if (data)
      void mailForm.setValues({
        host: data.host,
        port: data.port,
        tlsMode: data.tlsMode || 'START_TLS',
        username: data.username,
        from: data.from,
        password: '',
      });
  },
  { immediate: true },
);
async function persistRegistration() {
  error.value = '';
  success.value = '';
  try {
    const values = await registrationForm.getValues();
    await saveRegistration.mutateAsync({
      enabled: !!values.enabled,
      revision: registration.data.value?.revision || '',
    });
    await registration.refetch();
    success.value = $t('cdn.saved');
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  }
}
async function persistMail() {
  const checked = await mailForm.validate();
  if (!checked.valid) return;
  error.value = '';
  success.value = '';
  try {
    const values = await mailForm.getValues();
    const before = mail.data.value;
    const changed = Object.fromEntries(
      ['host', 'port', 'tlsMode', 'username', 'from']
        .filter(
          (key) =>
            String(values[key] ?? '') !==
            String(before?.[key as keyof typeof before] ?? ''),
        )
        .map((key) => [key, values[key] ?? '']),
    );
    if (values.password) changed.password = values.password;
    if (Object.keys(changed).length > 0)
      await saveMail.mutateAsync({
        values: changed,
        revision: before?.revision || '',
      });
    await mailForm.setFieldValue('password', '');
    await mail.refetch();
    success.value = $t('cdn.saved');
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  }
}
async function sendTest() {
  const checked = await testForm.validate();
  if (!checked.valid) return;
  error.value = '';
  success.value = '';
  try {
    const values = await testForm.getValues();
    await testMail.mutateAsync(values.email);
    success.value = $t('cdn.mailQueued');
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  }
}
</script>

<template>
  <Page auto-content-height>
    <a-card :title="$t('cdn.settings')" data-testid="cdn-settings">
      <a-spin
        v-if="registration.isPending.value || mail.isPending.value"
        data-testid="settings-loading"
      />
      <a-alert
        v-else-if="registration.isError.value || mail.isError.value"
        type="error"
        :message="$t('cdn.failed')"
        data-testid="settings-load-error"
      >
        <template #action>
          <a-button
            data-testid="settings-retry"
            @click="
              registration.refetch();
              mail.refetch();
            "
          >
            {{ $t('cdn.retry') }}
          </a-button>
        </template>
      </a-alert>
      <template v-else>
        <a-alert
          v-if="error"
          type="error"
          :message="error"
          data-testid="settings-error"
        />
        <a-alert
          v-if="success"
          type="success"
          :message="success"
          data-testid="settings-success"
        />
        <a-card
          v-if="!props.section || props.section === 'user'"
          :title="$t('cdn.registration')"
          class="mb-4"
        >
          <a-alert
            type="info"
            class="mb-4"
            :message="$t('cdn.registrationHint')"
          />
          <RegistrationForm />
          <div class="mb-4">
            <a-typography-text>
              {{ $t('cdn.defaultGroupId') }}：
              {{ registration.data.value?.defaultUserGroupId }}
            </a-typography-text>
            <router-link class="ml-4" to="/cdn/user-groups">
              {{ $t('cdn.groups') }}
            </router-link>
          </div>
          <a-button
            type="primary"
            :loading="saveRegistration.isPending.value"
            data-testid="registration-save"
            @click="persistRegistration"
          >
            {{ $t('cdn.save') }}
          </a-button>
        </a-card>
        <a-card
          v-if="!props.section || props.section === 'mail'"
          :title="$t('cdn.mail')"
        >
          <a-alert
            v-if="!mail.data.value?.configured"
            type="info"
            class="mb-4"
            :message="$t('cdn.mailNotConfigured')"
            data-testid="smtp-unconfigured"
          />
          <a-typography-text v-else data-testid="smtp-configured">
            {{ $t('cdn.configured') }}
          </a-typography-text>
          <a-typography-text
            v-if="mail.data.value?.hasPassword"
            data-testid="smtp-password-set"
          >
            {{ $t('cdn.passwordSet') }}: {{ mail.data.value.passwordLastFour }}
          </a-typography-text>
          <a-alert type="info" class="mb-4" :message="$t('cdn.passwordHint')" />
          <MailForm />
          <a-button
            type="primary"
            :loading="saveMail.isPending.value"
            data-testid="smtp-save"
            @click="persistMail"
          >
            {{ $t('cdn.save') }}
          </a-button>
          <a-divider />
          <TestForm />
          <a-button
            :loading="testMail.isPending.value"
            data-testid="smtp-test"
            @click="sendTest"
          >
            {{ $t('cdn.sendTest') }}
          </a-button>
        </a-card>
      </template>
    </a-card>
  </Page>
</template>
