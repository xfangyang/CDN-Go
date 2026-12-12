<script setup lang="ts">
import type { MyCertificate } from '#/api';

import { reactive, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { Form, FormItem, Input, Textarea } from 'ant-design-vue';

import { myCertificateApi } from '#/api';
import { $t } from '#/locales';

// M6-slice S7 / R-CERT-02: the key is write-only and never read back.
const original = ref<MyCertificate>();
const values = reactive({ certificatePem: '', name: '', privateKeyPem: '' });
const error = ref('');

const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) void load(drawer.getData<{ id?: string }>()?.id);
  },
});

async function load(id?: string) {
  error.value = '';
  Object.assign(values, { certificatePem: '', name: '', privateKeyPem: '' });
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    original.value = id ? await myCertificateApi.get(id) : undefined;
    values.name = original.value?.name ?? '';
    drawer.setState({ showConfirmButton: true });
  } catch {
    error.value = $t('site.loadFailed');
  } finally {
    drawer.setState({ loading: false });
  }
}

async function save() {
  error.value = '';
  const material = !!(
    values.certificatePem.trim() || values.privateKeyPem.trim()
  );
  if (!original.value && !material) {
    error.value = $t('site.certificateMaterialRequired');
    return;
  }
  drawer.setState({ loading: true });
  try {
    const data = {
      name: values.name.trim(),
      ...(material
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
    :title="$t(original ? 'site.editCertificate' : 'site.uploadCertificate')"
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
      <FormItem :label="$t('site.certificateName')">
        <Input v-model:value="values.name" :maxlength="100" />
      </FormItem>
      <FormItem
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
      <FormItem :label="$t('site.privateKeyPem')" :required="!original">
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
