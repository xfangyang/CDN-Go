<script setup lang="ts">
import { ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { Modal } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  useBindCustomerEmail,
  useBindingCode,
  useCustomerProfile,
} from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

const profile = useCustomerProfile();
const send = useBindingCode();
const bind = useBindCustomerEmail();
const auth = useUserAuth();
const router = useRouter();
const error = ref('');
const sent = ref(false);
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'email',
      component: 'Input',
      label: $t('registration.newEmail'),
      rules: 'required',
      componentProps: { 'data-testid': 'binding-email', autocomplete: 'email' },
    },
    {
      fieldName: 'currentPassword',
      component: 'InputPassword',
      label: $t('account.password'),
      rules: 'required',
      componentProps: {
        'data-testid': 'binding-password',
        autocomplete: 'current-password',
      },
    },
    {
      fieldName: 'code',
      component: 'Input',
      label: $t('registration.code'),
      rules: 'required',
      componentProps: {
        'data-testid': 'binding-code',
        autocomplete: 'one-time-code',
      },
    },
  ],
});
async function sendCode() {
  error.value = '';
  try {
    const values = await form.getValues();
    await send.mutateAsync(values.email);
    sent.value = true;
  } catch (error_) {
    console.error(error_);
    error.value =
      error_ instanceof Error ? error_.message : $t('account.failed');
  }
}
async function save() {
  error.value = '';
  try {
    await bind.mutateAsync(await form.getValues());
    await form.resetForm();
    auth.clear();
    await router.replace({ path: '/auth/login', query: { bound: '1' } });
  } catch (error_) {
    console.error(error_);
    error.value =
      error_ instanceof Error ? error_.message : $t('account.failed');
  }
}
async function submit() {
  const checked = await form.validate();
  if (!checked.valid) return;
  Modal.confirm({
    title: $t('registration.confirmBinding'),
    content: $t('registration.bindingWarning'),
    onOk: save,
  });
}
</script>

<template>
  <Page auto-content-height>
    <a-card :title="$t('registration.profile')" data-testid="user-profile">
      <a-spin v-if="profile.isPending.value" data-testid="profile-loading" />

      <a-alert
        v-else-if="profile.isError.value"
        type="error"
        :message="$t('registration.profileFailed')"
        data-testid="profile-error"
      >
        <template #action>
          <a-button data-testid="profile-retry" @click="profile.refetch()">
            {{ $t('registration.retry') }}
          </a-button>
        </template>
      </a-alert>

      <template v-else-if="profile.data.value">
        <a-descriptions bordered :column="1">
          <a-descriptions-item :label="$t('registration.username')">
            {{ profile.data.value.username }}
          </a-descriptions-item>

          <a-descriptions-item :label="$t('registration.email')">
            <a-space>
              <a-typography-text data-testid="profile-email">
                {{ profile.data.value.email }}
              </a-typography-text>

              <a-tag data-testid="profile-verified">
                {{
                  $t(
                    profile.data.value.emailVerified
                      ? 'registration.verified'
                      : 'registration.unverified',
                  )
                }}
              </a-tag>
            </a-space>
          </a-descriptions-item>
        </a-descriptions>

        <a-alert
          class="my-4"
          type="info"
          :message="$t('registration.bindingWarning')"
        />

        <a-alert
          v-if="error"
          type="error"
          :message="error"
          data-testid="binding-error"
        />

        <a-alert
          v-if="sent"
          type="success"
          :message="$t('registration.mailPending')"
        />

        <Form />

        <a-space wrap>
          <a-button
            :loading="send.isPending.value"
            data-testid="binding-send-code"
            @click="sendCode"
          >
            {{ $t('registration.sendCode') }}
          </a-button>

          <a-button
            type="primary"
            :loading="bind.isPending.value"
            data-testid="binding-submit"
            @click="submit"
          >
            {{ $t('registration.saveEmail') }}
          </a-button>
        </a-space>
      </template>

      <a-empty v-else />
    </a-card>
  </Page>
</template>
