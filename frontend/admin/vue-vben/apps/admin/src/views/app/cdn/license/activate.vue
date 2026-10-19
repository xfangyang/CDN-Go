<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useActivateMasterLicense } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const emit = defineEmits<{ changed: [] }>();
const activate = useActivateMasterLicense();
const failure = ref(false);
let alive = true;
const [ActivationForm, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'activationCode',
      component: 'InputPassword',
      label: $t('license.activationCode'),
      rules: 'required',
      componentProps: {
        autocomplete: 'off',
        maxlength: 128,
        'data-testid': 'license-activation-code',
      },
    },
  ],
});
onBeforeUnmount(() => {
  alive = false;
  activate.reset();
  void form.resetForm();
});
async function submit() {
  const { valid } = await form.validate();
  if (!valid) return;
  const values = await form.getValues();
  const code = String(values.activationCode || '');
  await form.resetForm();
  failure.value = false;
  try {
    await activate.mutateAsync(code);
    if (alive) {
      notification.success({ message: $t('license.activated') });
      emit('changed');
    }
  } catch (error) {
    console.warn('License activation failed', safeCdnRequestError(error));
    if (alive) {
      failure.value = true;
      notification.error({ message: $t('license.failed') });
      emit('changed');
    }
  } finally {
    activate.reset();
  }
}
</script>
<template>
  <a-alert type="info" :message="$t('license.activationHint')" />
  <a-alert
    v-if="failure"
    type="error"
    :message="$t('license.failed')"
    data-testid="license-activation-error"
  />
  <ActivationForm />
  <a-button
    type="primary"
    :loading="activate.isPending.value"
    data-testid="license-activate"
    @click="submit"
  >
    {{ $t('license.activate') }}
  </a-button>
</template>
