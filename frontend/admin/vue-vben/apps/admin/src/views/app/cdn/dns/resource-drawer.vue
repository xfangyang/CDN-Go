<script setup lang="ts">
import type { CdnDNSAccount, CdnRootDomain } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  dnsCredentialFields,
  dnsCredentialKeys,
  dnsCredentialsInput,
  dnsProviders,
  fetchDNSAccount,
  fetchDNSAccounts,
  fetchRootDomain,
  PaginationQuery,
  useCreateDNSAccount,
  useCreateRootDomain,
  useUpdateDNSAccount,
  useUpdateRootDomain,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

type Row = Partial<CdnDNSAccount & CdnRootDomain>;
const selected = ref<Row>();
const original = ref<Row>();
const kind = ref<'account' | 'root'>('account');
const error = ref('');
const createAccount = useCreateDNSAccount();
const updateAccount = useUpdateDNSAccount();
const createRoot = useCreateRootDomain();
const updateRoot = useUpdateRootDomain();
const [Form, form] = useVbenForm({ showDefaultActions: false, schema: [] });
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) {
      const data = drawer.getData<{ kind: 'account' | 'root'; row?: Row }>();
      kind.value = data.kind;
      selected.value = data.row;
      void load();
    } else {
      void clearSecrets();
      original.value = undefined;
    }
  },
});
async function clearSecrets() {
  await form.setValues(
    Object.fromEntries(dnsCredentialFields.map((key) => [key, ''])),
  );
  createAccount.reset();
  updateAccount.reset();
}
async function load() {
  error.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    const schema =
      kind.value === 'account'
        ? [
            {
              fieldName: 'name',
              component: 'Input' as const,
              label: $t('cdn.name'),
              rules: 'required',
              componentProps: { 'data-testid': 'dns-name', maxlength: 100 },
            },
            {
              fieldName: 'provider',
              component: 'Select' as const,
              label: $t('dns.provider'),
              rules: 'selectRequired',
              componentProps: {
                options: dnsProviders.map((value) => ({
                  value,
                  label: $t(`dns.providerLabel.${value}`),
                })),
                'data-testid': 'dns-provider',
              },
            },
            {
              fieldName: 'ttl',
              component: 'InputNumber' as const,
              label: $t('dns.ttl'),
              rules: 'required',
              componentProps: {
                min: 1,
                max: 4_294_967_295,
                precision: 0,
                'data-testid': 'dns-ttl',
              },
            },
            {
              fieldName: 'replaceCredentials',
              component: 'Switch' as const,
              label: $t('dns.replaceCredentials'),
              defaultValue: !selected.value,
              componentProps: { 'data-testid': 'dns-replace-credentials' },
            },
            {
              fieldName: 'authMode',
              component: 'Select' as const,
              label: $t('dns.authMode'),
              defaultValue: 'tc',
              componentProps: {
                options: [
                  { value: 'tc', label: $t('dns.authTC') },
                  { value: 'token', label: $t('dns.authToken') },
                ],
                'data-testid': 'dns-auth-mode',
              },
              dependencies: {
                triggerFields: ['provider', 'replaceCredentials'],
                if: (values: Record<string, any>) =>
                  values.provider === 'dnspod' && values.replaceCredentials,
              },
            },
            ...dnsCredentialFields.map((key) => ({
              fieldName: key,
              component:
                key === 'contact_email'
                  ? ('Input' as const)
                  : ('InputPassword' as const),
              label: $t(`dns.keys.${key}`),
              componentProps: {
                autocomplete: 'new-password',
                'data-testid': `dns-key-${key}`,
              },
              dependencies: {
                triggerFields: ['provider', 'authMode', 'replaceCredentials'],
                if: (values: Record<string, any>) =>
                  !!values.replaceCredentials &&
                  dnsCredentialKeys(values.provider, values.authMode).includes(
                    key,
                  ),
              },
            })),
          ]
        : [
            {
              fieldName: 'domain',
              component: 'Input' as const,
              label: $t('dns.domain'),
              rules: 'required',
              componentProps: { 'data-testid': 'dns-domain', maxlength: 253 },
            },
            {
              fieldName: 'dnsAccountId',
              component: 'ApiSelect' as const,
              label: $t('dns.account'),
              rules: 'selectRequired',
              componentProps: {
                api: () => fetchDNSAccounts(new PaginationQuery({})),
                afterFetch: (response: { items?: CdnDNSAccount[] }) =>
                  (response.items || []).map((row) => ({
                    label: `${row.name} (${row.provider})`,
                    value: row.id,
                  })),
                showSearch: true,
                filterOption: true,
                'data-testid': 'dns-account',
              },
            },
          ];
    form.setState({
      schema: [
        ...schema,
        {
          fieldName: 'enabled',
          component: 'Switch',
          label: $t('nodes.enabled'),
          defaultValue: true,
          componentProps: { 'data-testid': 'dns-enabled' },
        },
        {
          fieldName: 'remark',
          component: 'Textarea',
          label: $t('dns.remark'),
          componentProps: { maxlength: 2000, 'data-testid': 'dns-remark' },
        },
      ],
    });
    original.value = undefined;
    if (selected.value?.id) {
      original.value =
        kind.value === 'account'
          ? await fetchDNSAccount(selected.value.id)
          : await fetchRootDomain(selected.value.id);
    }
    await form.setValues(
      original.value
        ? {
            ...original.value,
            credentialsJson: undefined,
            replaceCredentials: false,
            authMode: original.value.credentialsLastFour?.login_token
              ? 'token'
              : 'tc',
          }
        : {
            provider: 'cloudflare',
            enabled: true,
            replaceCredentials: true,
            authMode: 'tc',
          },
    );
    await clearSecrets();
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('dns.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function save() {
  const valid = await form.validate();
  if (!valid.valid) return;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const values = await form.getValues();
    const fields =
      kind.value === 'account'
        ? ['name', 'provider', 'ttl', 'enabled', 'remark']
        : ['domain', 'dnsAccountId', 'enabled', 'remark'];
    const data: Record<string, any> = Object.fromEntries(
      fields.map((key) => [key, values[key]]),
    );
    if (
      kind.value === 'account' &&
      (!original.value ||
        values.replaceCredentials ||
        values.provider !== original.value.provider)
    )
      data.credentialsJson = dnsCredentialsInput(
        values.provider,
        values.authMode,
        values,
      );
    if (original.value?.id && original.value.revision) {
      const row = original.value;
      const changed = Object.fromEntries(
        Object.entries(data).filter(
          ([key, value]) =>
            key === 'credentialsJson' || value !== row[key as keyof Row],
        ),
      );
      if (Object.keys(changed).length > 0) {
        const input = { id: row.id!, revision: row.revision!, values: changed };
        await (kind.value === 'account'
          ? updateAccount.mutateAsync(input)
          : updateRoot.mutateAsync(input));
      }
    } else if (!selected.value) {
      await (kind.value === 'account'
        ? createAccount.mutateAsync(data)
        : createRoot.mutateAsync(data));
    }
    notification.success({ message: $t('dns.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error && error_.message === 'DNS_CREDENTIALS_REQUIRED'
        ? $t('dns.requiredCredentials')
        : $t('dns.failed');
  } finally {
    await clearSecrets();
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    :title="
      $t(
        kind === 'account'
          ? selected
            ? 'dns.editAccount'
            : 'dns.createAccount'
          : selected
            ? 'dns.editRoot'
            : 'dns.createRoot',
      )
    "
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="dns-drawer-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="kind === 'account'"
      type="info"
      :message="$t('dns.credentialsHint')"
      class="mb-4"
    />
    <Form />
  </Drawer>
</template>
