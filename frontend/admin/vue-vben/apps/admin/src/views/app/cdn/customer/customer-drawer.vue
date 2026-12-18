<script setup lang="ts">
import type { CdnCustomer } from '#/api';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { Modal } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  customerStatusOptions,
  fetchCdnCustomer,
  fetchCdnGroups,
  PaginationQuery,
  useCreateCdnCustomer,
  useUpdateCdnCustomer,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const create = useCreateCdnCustomer();
const update = useUpdateCdnCustomer();
const state = ref<{ create: boolean; row?: CdnCustomer }>({ create: true });
const original = ref<CdnCustomer>();
const error = ref('');
const ready = ref(false);
const title = computed(() =>
  $t(state.value.create ? 'cdn.createCustomer' : 'cdn.editCustomer'),
);
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'username',
      component: 'Input',
      label: $t('cdn.username'),
      rules: 'required',
      componentProps: { 'data-testid': 'customer-username' },
    },
    {
      fieldName: 'nickname',
      component: 'Input',
      label: $t('cdn.nickname'),
      componentProps: { 'data-testid': 'customer-nickname' },
    },
    {
      fieldName: 'email',
      component: 'Input',
      label: $t('cdn.email'),
      rules: 'required',
      componentProps: { 'data-testid': 'customer-email' },
    },
    {
      fieldName: 'password',
      component: 'InputPassword',
      label: $t('cdn.password'),
      help: $t('cdn.passwordRule'),
      rules: 'required',
      componentProps: {
        'data-testid': 'customer-password',
        autocomplete: 'new-password',
      },
    },
    {
      fieldName: 'userGroupId',
      component: 'ApiSelect',
      label: $t('cdn.group'),
      componentProps: {
        api: async (params?: { query?: string }) => {
          const result = await fetchCdnGroups(
            new PaginationQuery({
              paging: { page: 1, pageSize: 100 },
              formValues: { name: params?.query },
            }),
          );
          return result.items;
        },
        labelField: 'name',
        valueField: 'id',
        showSearch: true,
        filterOption: false,
        allowClear: true,
        onSearch: (query: string) =>
          form.updateSchema([
            { fieldName: 'userGroupId', componentProps: { params: { query } } },
          ]),
        'data-testid': 'customer-group',
      },
    },
    {
      fieldName: 'status',
      component: 'Select',
      label: $t('cdn.status'),
      defaultValue: 'CUSTOMER_STATUS_ACTIVE',
      rules: 'selectRequired',
      componentProps: {
        options: customerStatusOptions,
        'data-testid': 'customer-status',
      },
    },
    {
      fieldName: 'remark',
      component: 'Textarea',
      label: $t('cdn.remark'),
      componentProps: { 'data-testid': 'customer-remark' },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: confirm,
  onOpenChange(open) {
    if (open) {
      state.value = drawer.getData();
      void load();
    }
  },
});
async function load() {
  error.value = '';
  ready.value = false;
  drawer.setState({ loading: true });
  try {
    await form.resetForm();
    original.value = undefined;
    const row = state.value.create
      ? undefined
      : await fetchCdnCustomer(state.value.row?.id || '');
    original.value = row;
    await form.updateSchema([
      {
        fieldName: 'username',
        componentProps: { disabled: !state.value.create },
      },
      {
        fieldName: 'password',
        rules: state.value.create ? 'required' : '',
        componentProps: { disabled: !state.value.create },
      },
    ]);
    await form.setValues(
      row
        ? {
            username: row.username,
            nickname: row.nickname,
            email: row.email,
            userGroupId: row.userGroupId,
            status: row.status,
            remark: row.remark,
            password: '',
          }
        : { status: 'CUSTOMER_STATUS_ACTIVE', password: '' },
    );
    ready.value = true;
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function persist() {
  const checked = await form.validate();
  if (!checked.valid) return;
  error.value = '';
  const values = await form.getValues();
  try {
    drawer.setState({ loading: true });
    if (state.value.create) {
      await create.mutateAsync(values);
    } else {
      const row = original.value;
      if (!row?.id || !row.revision) return;
      const fields = ['nickname', 'email', 'userGroupId', 'status', 'remark'];
      const changed = Object.fromEntries(
        fields
          .filter(
            (key) =>
              String(values[key] ?? '') !==
              String(row[key as keyof CdnCustomer] ?? ''),
          )
          .map((key) => [key, values[key] ?? '']),
      );
      if (Object.keys(changed).length > 0)
        await update.mutateAsync({
          id: row.id,
          revision: row.revision,
          values: changed,
        });
    }
    await form.resetForm();
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = error_ instanceof Error ? error_.message : $t('cdn.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function confirm() {
  const checked = await form.validate();
  if (!checked.valid) return;
  const values = await form.getValues();
  if (
    !state.value.create &&
    (values.email !== original.value?.email ||
      values.status === 'CUSTOMER_STATUS_DISABLED')
  ) {
    Modal.confirm({
      title: $t('cdn.confirmChange'),
      content: $t('cdn.revokeWarning'),
      onOk: persist,
    });
  } else await persist();
}
</script>

<template>
  <Drawer :title="title" :confirm-text="$t('cdn.save')">
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="customer-drawer-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>

    <a-alert class="mb-4" type="info" :message="$t('cdn.emailTrust')" />

    <div v-show="ready" data-testid="customer-form">
      <Form />
    </div>
  </Drawer>
</template>
