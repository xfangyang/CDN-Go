<script setup lang="ts">
import type { MyDNSAPI } from '#/api';

import { computed, reactive, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { Form, FormItem, Input, InputPassword, Select } from 'ant-design-vue';

import {
  isOptionalDNSCredential,
  myDNSAPIApi,
  userDNSCredentialKeys,
  userDNSCredentialsJson,
  userDNSProviders,
} from '#/api';
import { $t } from '#/locales';

// M6-06 / decision 0008: credentials are verified by the server and never
// read back; editing leaves them unchanged unless new values are typed.
const original = ref<MyDNSAPI>();
const values = reactive({ mode: 'api', name: '', provider: 'cloudflare' });
const secrets = reactive<Record<string, string>>({});
const error = ref('');
const keys = computed(() =>
  userDNSCredentialKeys(values.provider, values.mode),
);
const providerOptions = userDNSProviders.map((value) => ({
  label: $t(`dnsApi.provider.${value}`),
  value,
}));
const modeOptions = ['api', 'token'].map((value) => ({
  label: $t(`dnsApi.mode.${value}`),
  value,
}));

const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) void load(drawer.getData<{ id?: string }>()?.id);
  },
});

function clearSecrets() {
  for (const key of Object.keys(secrets)) delete secrets[key];
}

async function load(id?: string) {
  error.value = '';
  clearSecrets();
  Object.assign(values, { mode: 'api', name: '', provider: 'cloudflare' });
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    original.value = id ? await myDNSAPIApi.get(id) : undefined;
    if (original.value) {
      values.name = original.value.name ?? '';
      values.provider = original.value.provider ?? 'cloudflare';
      if (original.value.credentialsLastFour?.login_token)
        values.mode = 'token';
    }
    drawer.setState({ showConfirmButton: true });
  } catch {
    error.value = $t('site.loadFailed');
  } finally {
    drawer.setState({ loading: false });
  }
}

function placeholder(key: string) {
  const suffix = original.value?.credentialsLastFour?.[key];
  return suffix ? $t('dnsApi.keepSecret', [suffix]) : '';
}

async function save() {
  error.value = '';
  const row = original.value;
  const typed = keys.value.some((key) => secrets[key]?.trim());
  const providerChanged = !!row && row.provider !== values.provider;
  let credentialsJson: string | undefined;
  if (!row || typed || providerChanged) {
    try {
      credentialsJson = userDNSCredentialsJson(
        values.provider,
        values.mode,
        secrets,
      );
    } catch {
      error.value = $t('dnsApi.credentialsRequired');
      return;
    }
  }
  drawer.setState({ loading: true });
  try {
    const data = {
      name: values.name.trim(),
      provider: values.provider,
      ...(credentialsJson ? { credentialsJson } : {}),
    } as MyDNSAPI;
    if (row) {
      const paths = [
        'name',
        ...(providerChanged ? ['provider'] : []),
        ...(credentialsJson ? ['credentials_json'] : []),
      ];
      await myDNSAPIApi.update(row, data, paths);
    } else {
      await myDNSAPIApi.create(data);
    }
    drawer.close();
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  } finally {
    clearSecrets();
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[560px]"
    :title="$t(original ? 'dnsApi.edit' : 'dnsApi.add')"
    :confirm-text="$t('site.save')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="dns-api-drawer-error"
    />
    <Form layout="vertical">
      <FormItem :label="$t('dnsApi.name')" required>
        <Input
          v-model:value="values.name"
          :maxlength="100"
          data-testid="dns-api-name"
        />
      </FormItem>
      <FormItem :label="$t('dnsApi.providerLabel')" required>
        <Select
          v-model:value="values.provider"
          :options="providerOptions"
          data-testid="dns-api-provider"
        />
      </FormItem>
      <FormItem
        v-if="values.provider === 'dnspod'"
        :label="$t('dnsApi.modeLabel')"
      >
        <Select v-model:value="values.mode" :options="modeOptions" />
      </FormItem>
      <FormItem
        v-for="key in keys"
        :key="`${values.provider}-${values.mode}-${key}`"
        :label="$t(`dnsApi.field.${key}`)"
        :required="!original && !isOptionalDNSCredential(key)"
      >
        <Input
          v-if="key === 'contact_email'"
          v-model:value="secrets[key]"
          :placeholder="placeholder(key)"
        />
        <InputPassword
          v-else
          v-model:value="secrets[key]"
          autocomplete="new-password"
          :placeholder="placeholder(key)"
          :data-testid="`dns-api-${key}`"
        />
      </FormItem>
    </Form>
  </Drawer>
</template>
