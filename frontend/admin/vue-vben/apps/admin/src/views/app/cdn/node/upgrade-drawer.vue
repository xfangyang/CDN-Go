<script setup lang="ts">
import type { CdnNodeRelease } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import { fetchCdnNodeReleases, useCreateNodeUpgrade } from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const emit = defineEmits<{ submitted: [id: string] }>();
const nodes = ref<string[]>([]);
const releases = ref<CdnNodeRelease[]>([]);
const error = ref('');
const submitted = ref(false);
const loaded = ref(false);
let generation = 0;
let requestId = '';
let saving = false;
const create = useCreateNodeUpgrade();
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  // The label is long: keep it on one line and let the list use the rest of the row.
  commonConfig: { labelWidth: 180 },
  schema: [
    {
      fieldName: 'version',
      component: 'Select',
      label: $t('upgrade.version'),
      rules: 'selectRequired',
      componentProps: () => ({
        options: releases.value.map((r) => ({
          label: `${r.version} / ${r.minimumUpgradeVersion ?? '—'}`,
          value: r.version,
        })),
        'data-testid': 'upgrade-version',
        class: 'w-full',
      }),
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    generation++;
    saving = false;
    error.value = '';
    submitted.value = false;
    loaded.value = false;
    create.reset();
    if (open) {
      nodes.value = [...drawer.getData<{ nodeIds: string[] }>().nodeIds];
      requestId = crypto.randomUUID();
      void load();
    }
  },
});
async function load() {
  const active = generation;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    await form.resetForm();
    const data = await fetchCdnNodeReleases();
    if (active !== generation) return;
    releases.value = data.items ?? [];
    loaded.value = Boolean(data.configured);
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (active === generation) error.value = $t('upgrade.loadFailed');
  } finally {
    if (active === generation) drawer.setState({ loading: false });
  }
}
async function save() {
  const active = generation;
  const validation = await form.validate();
  if (
    !validation.valid ||
    active !== generation ||
    saving ||
    submitted.value ||
    create.isPending.value ||
    !loaded.value ||
    nodes.value.length === 0
  )
    return;
  saving = true;
  const fixedNodes = [...nodes.value];
  const fixedRequestId = requestId;
  drawer.setState({ loading: true });
  try {
    const values = await form.getValues();
    if (active !== generation) return;
    const result = await create.mutateAsync({
      requestId: fixedRequestId,
      version: values.version,
      nodeIds: fixedNodes,
    });
    if (active !== generation) return;
    submitted.value = true;
    emit('submitted', result.id ?? '');
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (active === generation) error.value = $t('upgrade.submitFailed');
  } finally {
    if (active === generation) drawer.setState({ loading: false });
    if (active === generation) saving = false;
  }
}
</script>
<template>
  <Drawer :title="$t('upgrade.title')">
    <a-alert type="warning" :message="$t('upgrade.rules')" class="mb-4" />
    <a-alert
      type="info"
      :message="$t('upgrade.edgeUnsupported')"
      class="mb-4"
      data-testid="upgrade-edge-unsupported"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="upgrade-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <a-descriptions :column="1" class="my-4">
      <a-descriptions-item :label="$t('upgrade.targets')">
        <span data-testid="upgrade-fixed-targets">{{ nodes.join(', ') }}</span>
      </a-descriptions-item>
    </a-descriptions>
    <a-empty
      v-if="loaded && releases.length === 0"
      :description="$t('upgrade.noRelease')"
      data-testid="upgrade-no-release"
    />
    <Form v-else />
    <a-popconfirm :title="$t('upgrade.confirm')" @confirm="save">
      <a-button
        type="primary"
        :disabled="
          !loaded || releases.length === 0 || nodes.length === 0 || submitted
        "
        :loading="create.isPending.value"
        data-testid="upgrade-submit"
      >
        {{ $t('upgrade.confirm') }}
      </a-button>
    </a-popconfirm>
  </Drawer>
</template>
