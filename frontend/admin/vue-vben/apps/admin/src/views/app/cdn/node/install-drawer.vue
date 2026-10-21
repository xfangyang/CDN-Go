<script setup lang="ts">
import type { CdnInstallResult, CdnNodeRelease } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAreas,
  fetchCdnNodeReleases,
  PaginationQuery,
  useIssueCdnInstallToken,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

let generation = 0;
const result = ref<CdnInstallResult>();
const releases = ref<CdnNodeRelease[]>([]);
const configured = ref(false);
const error = ref('');
const issue = useIssueCdnInstallToken();
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'areaId',
      component: 'ApiSelect',
      label: $t('nodes.area'),
      rules: 'selectRequired',
      componentProps: {
        api: () =>
          fetchCdnAreas(
            new PaginationQuery({
              formValues: { enabled: true },
              orderBy: ['sort', 'id'],
            }),
          ),
        afterFetch: (data: any) =>
          data.items.map((item: any) => ({ label: item.name, value: item.id })),
        showSearch: true,
        filterOption: (input: string, option: any) =>
          option.label.includes(input),
        'data-testid': 'install-area',
      },
    },
    {
      fieldName: 'releaseVersion',
      component: 'Select',
      label: $t('nodes.release'),
      rules: 'selectRequired',
      componentProps: () => ({
        options: releases.value.map((item) => ({
          label: `${item.version} (${item.channel})`,
          value: item.version,
        })),
        'data-testid': 'install-release',
      }),
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    generation++;
    result.value = undefined;
    issue.reset();
    error.value = '';
    if (open) {
      void load();
    }
  },
});
async function load() {
  error.value = '';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    const data = await fetchCdnNodeReleases();
    releases.value = data.items || [];
    configured.value = Boolean(data.configured);
    drawer.setState({
      showConfirmButton: configured.value && releases.value.length > 0,
    });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('nodes.artifactsUnavailable');
  } finally {
    drawer.setState({ loading: false });
  }
}
async function save() {
  const active = generation;
  const validation = await form.validate();
  if (
    active !== generation ||
    result.value ||
    !configured.value ||
    !validation.valid
  )
    return;
  drawer.setState({ loading: true });
  try {
    const values = await form.getValues();
    const issued = await issue.mutateAsync({
      areaId: String(values.areaId),
      releaseVersion: values.releaseVersion,
    });
    if (active !== generation) return;
    result.value = issued;
    issue.reset();
    drawer.setState({ showConfirmButton: false });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('nodes.failed');
  } finally {
    issue.reset();
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    :title="$t('nodes.newInstallation')"
    :confirm-text="$t('nodes.issue')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="install-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }} </a-button>
      </template>
    </a-alert>
    <a-alert
      type="info"
      :message="$t('nodes.installationNotReady')"
      data-testid="installation-not-ready"
    />
    <a-alert
      v-if="!configured && !error"
      type="warning"
      :message="$t('nodes.artifactsUnconfigured')"
      data-testid="artifacts-unconfigured"
    />
    <template v-if="result">
      <a-alert type="warning" :message="$t('nodes.showOnce')" />
      <a-descriptions :column="1" bordered>
        <a-descriptions-item :label="$t('nodes.areaId')">
          {{ result.data?.areaId }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('nodes.release')">
          {{ result.data?.releaseVersion }}
        </a-descriptions-item>
        <a-descriptions-item
          :label="$t('nodes.expires')"
          data-testid="install-expires"
        >
          {{ result.data?.expiresAt }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('nodes.manifest')">
          {{ result.data?.manifestSha256 }}
        </a-descriptions-item>
      </a-descriptions>
      <a-input-password
        :value="result.token"
        readonly
        autocomplete="off"
        :aria-label="$t('nodes.token')"
        data-testid="install-token"
      />
      <a-list :data-source="result.data?.files">
        <template #renderItem="{ item }">
          <a-list-item>
            {{ item.component }}: {{ item.name }} /
            {{ item.sha256 }}
          </a-list-item>
        </template>
      </a-list>
    </template>
    <Form v-else />
  </Drawer>
</template>
