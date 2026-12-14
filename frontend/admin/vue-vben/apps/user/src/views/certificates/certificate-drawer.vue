<script setup lang="ts">
import type { MyCertificate } from '#/api';

import { computed, reactive, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import {
  Checkbox,
  Form,
  FormItem,
  Input,
  Select,
  Textarea,
} from 'ant-design-vue';

import { myCertificateApi, myDNSAPIApi } from '#/api';
import { $t } from '#/locales';

// M6-slice S7 / R-CERT-02: the key is write-only and never read back.
const original = ref<MyCertificate>();
const values = reactive({ certificatePem: '', name: '', privateKeyPem: '' });
const error = ref('');
// M6-06 §13: ACME certificates are issued in the background from a domain list.
// An empty DNS API means HTTP validation through the nodes; a DNS API also
// allows wildcards (decision 0008).
const acme = reactive({
  autoRenew: true,
  dnsApiId: undefined as string | undefined,
  domains: '',
  type: 'CERTIFICATE_TYPE_UPLOAD',
});
const dnsApiOptions = ref<{ label: string; value: string }[]>([]);
const isAcme = computed(
  () => !original.value && acme.type !== 'CERTIFICATE_TYPE_UPLOAD',
);
const typeOptions = [
  'CERTIFICATE_TYPE_UPLOAD',
  'CERTIFICATE_TYPE_LETSENCRYPT',
  'CERTIFICATE_TYPE_ZEROSSL',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));

const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) void load(drawer.getData<{ id?: string }>()?.id);
  },
});

async function load(id?: string) {
  error.value = '';
  Object.assign(acme, {
    autoRenew: true,
    dnsApiId: undefined,
    domains: '',
    type: 'CERTIFICATE_TYPE_UPLOAD',
  });
  Object.assign(values, { certificatePem: '', name: '', privateKeyPem: '' });
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    original.value = id ? await myCertificateApi.get(id) : undefined;
    if (!id) void loadDNSAPIs();
    values.name = original.value?.name ?? '';
    drawer.setState({ showConfirmButton: true });
  } catch {
    error.value = $t('site.loadFailed');
  } finally {
    drawer.setState({ loading: false });
  }
}

async function loadDNSAPIs() {
  dnsApiOptions.value = [];
  try {
    const rows = await myDNSAPIApi.listAll();
    dnsApiOptions.value = rows.map((row) => ({
      label: `${row.name} (${$t(`dnsApi.provider.${row.provider}`)})`,
      value: row.id ?? '',
    }));
  } catch {
    // HTTP validation stays available without the list.
  }
}

async function save() {
  error.value = '';
  const material = !!(
    values.certificatePem.trim() || values.privateKeyPem.trim()
  );
  if (isAcme.value && !acme.domains.trim()) {
    error.value = $t('site.certificateDomainsRequired');
    return;
  }
  if (!original.value && !material && !isAcme.value) {
    error.value = $t('site.certificateMaterialRequired');
    return;
  }
  drawer.setState({ loading: true });
  try {
    const data = {
      name: values.name.trim(),
      ...(isAcme.value
        ? {
            autoRenew: acme.autoRenew,
            domains: [acme.domains],
            type: acme.type,
            ...(acme.dnsApiId
              ? { dnsApiRef: `user_dns_api:${acme.dnsApiId}` }
              : {}),
          }
        : {}),
      ...(material && !isAcme.value
        ? {
            certificatePem: values.certificatePem,
            privateKeyPem: values.privateKeyPem,
          }
        : {}),
    } as MyCertificate;
    if (original.value) {
      const paths = ['name', ...(material ? ['material'] : [])];
      await myCertificateApi.update(original.value, data, paths);
    } else {
      await myCertificateApi.create(data);
    }
    drawer.close();
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  } finally {
    values.privateKeyPem = '';
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[640px]"
    :title="$t(original ? 'site.editCertificate' : 'site.addCertificate')"
    :confirm-text="$t('site.save')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="certificate-drawer-error"
    />
    <Form layout="vertical">
      <FormItem v-if="!original" :label="$t('site.certificateType')">
        <Select
          v-model:value="acme.type"
          :options="typeOptions"
          data-testid="certificate-type"
        />
      </FormItem>
      <FormItem :label="$t('site.certificateName')">
        <Input v-model:value="values.name" :maxlength="100" />
      </FormItem>
      <template v-if="isAcme">
        <FormItem
          :extra="$t('site.certificateDomainsHelp')"
          :label="$t('site.domains')"
          required
        >
          <Textarea
            v-model:value="acme.domains"
            :auto-size="{ minRows: 3, maxRows: 8 }"
            data-testid="certificate-domains"
          />
        </FormItem>
        <FormItem
          :extra="$t('site.certificateDnsApiHelp')"
          :label="$t('site.certificateDnsApi')"
        >
          <Select
            v-model:value="acme.dnsApiId"
            allow-clear
            :options="dnsApiOptions"
            :placeholder="$t('site.certificateHttpValidation')"
            data-testid="certificate-dns-api"
          />
        </FormItem>
        <Checkbox v-model:checked="acme.autoRenew">
          {{ $t('site.certificateAutoRenew') }}
        </Checkbox>
      </template>
      <FormItem
        v-if="!isAcme"
        :label="$t('site.certificatePem')"
        :extra="original ? $t('site.certificateReplaceHelp') : undefined"
        :required="!original"
      >
        <Textarea
          v-model:value="values.certificatePem"
          :auto-size="{ minRows: 4, maxRows: 10 }"
          data-testid="certificate-pem"
        />
      </FormItem>
      <FormItem
        v-if="!isAcme"
        :label="$t('site.privateKeyPem')"
        :required="!original"
      >
        <Textarea
          v-model:value="values.privateKeyPem"
          :auto-size="{ minRows: 4, maxRows: 10 }"
          autocomplete="off"
          spellcheck="false"
          data-testid="certificate-key"
        />
      </FormItem>
    </Form>
  </Drawer>
</template>
