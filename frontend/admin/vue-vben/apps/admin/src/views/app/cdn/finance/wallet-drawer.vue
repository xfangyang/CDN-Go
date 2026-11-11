<script setup lang="ts">
import type { CdnFinanceWallet } from '#/api/composables/finance';

import { ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchFinanceWallet,
  useSaveFinanceWallet,
} from '#/api/composables/finance';
import { $t } from '#/locales';

import { reportFinanceError } from './display';
import LoadError from './load-error.vue';

const emit = defineEmits<{ saved: [] }>();
const id = ref<string>();
const original = shallowRef<CdnFinanceWallet>();
const loaded = ref(false);
const loadError = ref('');
const saveError = ref('');
const mutation = useSaveFinanceWallet();
let epoch = 0;

const [Form, form] = useVbenForm({
  schema: [
    {
      component: 'Input',
      componentProps: { maxlength: 200, 'data-testid': 'finance-wallet-name' },
      fieldName: 'name',
      label: $t('cdn.name'),
      rules: 'required',
    },
    {
      component: 'Input',
      componentProps: {
        autocomplete: 'off',
        maxlength: 34,
        spellcheck: false,
        'data-testid': 'finance-wallet-address',
      },
      fieldName: 'address',
      label: $t('finance.address'),
      rules: 'required',
    },
  ],
  showDefaultActions: false,
});

const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !drawer.store.state.confirmLoading,
  onConfirm: save,
  onOpenChange(open) {
    epoch++;
    if (open) {
      id.value = drawer.getData<{ id?: string }>().id;
      void load();
    } else {
      loaded.value = false;
    }
  },
});

async function load() {
  const current = ++epoch;
  loaded.value = false;
  original.value = undefined;
  loadError.value = '';
  saveError.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    if (current !== epoch) return;
    if (id.value) {
      const wallet = await fetchFinanceWallet(id.value);
      if (current !== epoch) return;
      if (!wallet.id || !wallet.revision)
        throw new Error('WALLET_REVISION_MISSING');
      await form.setValues({
        address: wallet.address,
        name: wallet.name,
      });
      original.value = wallet;
    }
    if (current === epoch) loaded.value = true;
  } catch (error) {
    const message = reportFinanceError(error, 'finance.loadFailed');
    if (current === epoch) loadError.value = message;
  } finally {
    if (current === epoch) {
      drawer.setState({ loading: false, showConfirmButton: loaded.value });
    }
  }
}

async function save() {
  if (!loaded.value || drawer.store.state.confirmLoading) return;
  saveError.value = '';
  drawer.setState({ confirmLoading: true });
  let close = false;
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const address = values.address.trim();
    const name = values.name.trim();
    const wallet = original.value;
    const data = wallet
      ? {
          ...(address === wallet.address ? {} : { address }),
          ...(name === wallet.name ? {} : { name }),
        }
      : { address, enabled: false, name };
    if (Object.keys(data).length > 0) {
      await mutation.mutateAsync({
        data,
        id: wallet?.id,
        revision: wallet?.revision,
      });
      notification.success({ message: $t('finance.saved') });
      emit('saved');
    }
    close = true;
  } catch (error) {
    saveError.value = reportFinanceError(error, 'finance.saveFailed');
  } finally {
    drawer.setState({ confirmLoading: false });
  }
  if (close) drawer.close();
}
</script>

<template>
  <Drawer
    :confirm-text="$t('cdn.save')"
    :title="$t(id ? 'finance.editWallet' : 'finance.createWallet')"
  >
    <LoadError :message="loadError" @retry="load()" />
    <a-alert
      v-if="saveError"
      class="mb-4"
      :message="saveError"
      type="error"
      data-testid="finance-wallet-save-error"
    />
    <a-alert
      class="mb-4"
      :message="$t(id ? 'finance.walletEditHelp' : 'finance.walletHelp')"
      type="info"
    />
    <Form v-show="loaded" />
  </Drawer>
</template>
