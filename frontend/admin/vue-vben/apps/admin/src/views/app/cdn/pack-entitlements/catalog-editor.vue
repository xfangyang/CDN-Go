<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type {
  EntitlementPack,
  PackKind,
} from '#/api/composables/package-entitlements';

import { ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchEntitlementPack,
  useSaveEntitlementPack,
} from '#/api/composables/package-entitlements';
import { fetchPackagePlans } from '#/api/composables/package-plan';
import { $t } from '#/locales';
import { PaginationQuery } from '#/transport/rest';

import {
  reportPackError,
  upgradePackTypes,
  upgradeTypeLabel,
} from './pack-display';
import { changedPackFields, editablePackFields } from './pack-fields';

const { kind } = defineProps<{ kind: PackKind }>();
const emit = defineEmits<{ saved: [] }>();
const id = ref<string>();
const original = shallowRef<EntitlementPack>();
const loadError = ref('');
const writeError = ref('');
const save = useSaveEntitlementPack(kind);
let loadGeneration = 0;

const upgradeSchema: VbenFormSchema[] = [
  {
    fieldName: 'type',
    component: 'Select',
    label: $t('upgradePack.type'),
    rules: 'selectRequired',
    componentProps: {
      options: upgradePackTypes.map((type) => ({
        label: upgradeTypeLabel(type),
        value: type,
      })),
      'data-testid': `${kind}-type`,
    },
  },
  {
    fieldName: 'quantity',
    component: 'Input',
    label: $t('upgradePack.quantity'),
    description: $t('upgradePack.quantityHint'),
    rules: 'required',
    componentProps: { inputmode: 'numeric', 'data-testid': `${kind}-quantity` },
  },
];
const trafficSchema: VbenFormSchema[] = [
  {
    fieldName: 'trafficBytes',
    component: 'Input',
    label: $t('trafficPack.trafficBytes'),
    rules: 'required',
    componentProps: {
      inputmode: 'numeric',
      'data-testid': `${kind}-trafficBytes`,
    },
  },
  {
    fieldName: 'validDays',
    component: 'InputNumber',
    label: $t('trafficPack.validDays'),
    description: $t('trafficPack.validDaysHint'),
    rules: 'required',
    componentProps: {
      class: 'w-full',
      max: 4_294_967_295,
      min: 1,
      precision: 0,
      'data-testid': `${kind}-validDays`,
    },
  },
];
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'name',
      component: 'Input',
      label: $t('cdn.name'),
      rules: 'required',
      componentProps: { maxlength: 128, 'data-testid': `${kind}-name` },
    },
    ...(kind === 'upgradePack' ? upgradeSchema : trafficSchema),
    {
      fieldName: 'price',
      component: 'Input',
      label: $t('upgradePack.price'),
      rules: 'required',
      componentProps: { inputmode: 'decimal', 'data-testid': `${kind}-price` },
    },
    {
      fieldName: 'planIds',
      component: 'Select',
      label: $t('upgradePack.plans'),
      description: $t('upgradePack.plansHint'),
      componentProps: {
        allowClear: true,
        mode: 'multiple',
        optionFilterProp: 'label',
        showSearch: true,
        'data-testid': `${kind}-planIds`,
      },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  closeOnClickModal: false,
  onBeforeClose: () => !drawer.store.state.confirmLoading,
  onConfirm: submit,
  onOpenChange(open) {
    if (open) {
      id.value = drawer.getData<{ id?: string }>().id;
      original.value = undefined;
      void load();
    } else {
      loadGeneration++;
    }
  },
});

async function load() {
  const generation = ++loadGeneration;
  const editId = id.value;
  loadError.value = '';
  writeError.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const [pack, plans] = await Promise.all([
      editId ? fetchEntitlementPack(kind, editId) : undefined,
      fetchPackagePlans(
        new PaginationQuery({ fieldMask: 'id,name', orderBy: ['name', 'id'] }),
      ),
    ]);
    if (generation !== loadGeneration) return;
    if (editId && (!pack?.id || !pack.revision)) {
      throw new Error('PACK_EDITOR_REVISION_MISSING');
    }
    await form.resetForm();
    if (generation !== loadGeneration) return;
    form.updateSchema([
      {
        fieldName: 'planIds',
        componentProps: {
          options: (plans.items ?? []).flatMap(({ id, name }) =>
            id ? [{ label: `${name ?? ''} (#${id})`, value: id }] : [],
          ),
        },
      },
    ]);
    await form.setValues(editablePackFields(kind, pack));
    if (generation === loadGeneration) {
      original.value = pack;
      drawer.setState({ showConfirmButton: true });
    }
  } catch (error) {
    const message = reportPackError(error, $t(`${kind}.loadEditorFailed`));
    if (generation === loadGeneration) loadError.value = message;
  } finally {
    if (generation === loadGeneration) drawer.setState({ loading: false });
  }
}

async function submit() {
  if (
    drawer.store.state.confirmLoading ||
    !drawer.store.state.showConfirmButton
  ) {
    return;
  }
  drawer.setState({ confirmLoading: true });
  writeError.value = '';
  let close = false;
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = editablePackFields(kind, await form.getValues());
    const pack = original.value;
    if (pack?.id && pack.revision) {
      const changes = changedPackFields(editablePackFields(kind, pack), values);
      if (Object.keys(changes).length > 0) {
        await save.mutateAsync({
          key: { id: pack.id, revision: pack.revision },
          values: changes,
        });
        notification.success({ message: $t('cdn.saved') });
        emit('saved');
      }
    } else {
      await save.mutateAsync({ values });
      notification.success({ message: $t('cdn.saved') });
      emit('saved');
    }
    close = true;
  } catch (error) {
    writeError.value = reportPackError(error, $t('cdn.failed'));
  } finally {
    drawer.setState({ confirmLoading: false });
  }
  if (close) drawer.close();
}
</script>

<template>
  <Drawer
    :confirm-text="$t('cdn.save')"
    :description="id ? undefined : $t(`${kind}.createHint`)"
    :title="$t(`${kind}.${id ? 'edit' : 'create'}`)"
  >
    <a-alert
      v-if="loadError"
      class="mb-4"
      type="error"
      :message="loadError"
      :data-testid="`${kind}-editor-load-error`"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="writeError"
      class="mb-4"
      type="error"
      :message="writeError"
      :data-testid="`${kind}-editor-write-error`"
    />
    <Form v-show="!loadError" />
  </Drawer>
</template>
