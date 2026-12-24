<script setup lang="ts">
import type { CdnCertificate, CdnDNSAccount } from '#/api';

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

import {
  createCdnCertificate,
  fetchCdnCertificate,
  fetchDNSAccounts,
  PaginationQuery,
  updateCdnCertificate,
} from '#/api';
import EntitySelect from '#/components/entity-select.vue';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

// M6-slice S7 / R-CERT-02: the key is write-only and never read back.
const original = ref<CdnCertificate>();
const values = reactive({
  certificatePem: '',
  name: '',
  privateKeyPem: '',
  userId: '',
});
const error = ref('');
// M6-06 §13: ACME certificates are issued in the background from a domain list.
// An empty DNS account means HTTP-01 through the nodes; a DNS account
// allows wildcards (decision 0008).
const acme = reactive({
  autoRenew: true,
  dnsAccountId: undefined as string | undefined,
  domains: '',
  type: 'CERTIFICATE_TYPE_UPLOAD',
});
const dnsAccountOptions = ref<{ label: string; value: string }[]>([]);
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
    dnsAccountId: undefined,
    domains: '',
    type: 'CERTIFICATE_TYPE_UPLOAD',
  });
  Object.assign(values, {
    certificatePem: '',
    name: '',
    privateKeyPem: '',
    userId: '',
  });
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    original.value = id ? await fetchCdnCertificate(id) : undefined;
    if (!id) void loadDNSAccounts();
    values.name = original.value?.name ?? '';
    values.userId = original.value?.userId ?? '';
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('site.loadFailed');
  } finally {
    drawer.setState({ loading: false });
  }
}

// Without DNS permission the list stays empty and HTTP-01 remains available.
async function loadDNSAccounts() {
  dnsAccountOptions.value = [];
  try {
    const accounts = await fetchDNSAccounts(new PaginationQuery({}));
    dnsAccountOptions.value = (accounts.items || [])
      .filter((row: CdnDNSAccount) => row.enabled)
      .map((row: CdnDNSAccount) => ({
        label: `${row.name} (${row.provider})`,
        value: row.id ?? '',
      }));
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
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
            ...(acme.dnsAccountId
              ? { dnsApiRef: `dns_account:${acme.dnsAccountId}` }
              : {}),
          }
        : {}),
      ...(material && !isAcme.value
        ? {
            certificatePem: values.certificatePem,
            privateKeyPem: values.privateKeyPem,
          }
        : {}),
    } as CdnCertificate;
    if (original.value) {
      const paths = ['name', ...(material ? ['material'] : [])];
      await updateCdnCertificate(original.value, data, paths);
    } else {
      await createCdnCertificate({ ...data, userId: values.userId.trim() });
    }
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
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
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="certificate-drawer-error"
    />
    <Form layout="vertical">
      <FormItem :label="$t('site.userId')" required>
        <EntitySelect
          :disabled="!!original"
          :load="fetchOwnerOptions"
          :value="values.userId"
          data-testid="certificate-user-id"
          @update:value="values.userId = $event ?? ''"
        />
      </FormItem>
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
          :extra="$t('site.certificateDnsAccountHelp')"
          :label="$t('site.certificateDnsAccount')"
        >
          <Select
            v-model:value="acme.dnsAccountId"
            allow-clear
            :options="dnsAccountOptions"
            :placeholder="$t('site.certificateHttpValidation')"
            data-testid="certificate-dns-account"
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
