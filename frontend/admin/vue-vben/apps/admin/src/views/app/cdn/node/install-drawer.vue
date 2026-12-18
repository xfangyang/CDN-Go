<script setup lang="ts">
import type { CdnInstallResult, CdnNodeRelease } from '#/api';

import { computed, onBeforeUnmount, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAreas,
  fetchCdnNodeReleases,
  nodeInstallationReason,
  nodeInstallCommand,
  nodeInstallExpired,
  PaginationQuery,
  useIssueCdnInstallToken,
  validNodeBootstrap,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

let generation = 0;
const result = ref<CdnInstallResult>();
const releases = ref<CdnNodeRelease[]>([]);
const configured = ref(false);
const error = ref('');
const reason = ref('');
const ready = ref(false);
const phase = ref<'loaded' | 'loading'>('loading');
const now = ref(Date.now());
let timer: ReturnType<typeof setInterval> | undefined;
const issue = useIssueCdnInstallToken();
const expired = computed(() =>
  result.value ? nodeInstallExpired(result.value, now.value) : false,
);
const command = computed(() => nodeInstallCommand(result.value, now.value));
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
    reset();
    if (open) {
      timer = setInterval(() => {
        now.value = Date.now();
        if (result.value && nodeInstallExpired(result.value, now.value)) {
          result.value.token = '';
        }
      }, 1000);
      void load();
    }
  },
});
function reset() {
  generation++;
  clearInterval(timer);
  timer = undefined;
  result.value = undefined;
  releases.value = [];
  configured.value = false;
  ready.value = false;
  reason.value = '';
  issue.reset();
  error.value = '';
}
onBeforeUnmount(reset);
async function load() {
  const active = ++generation;
  error.value = '';
  ready.value = false;
  configured.value = false;
  releases.value = [];
  phase.value = 'loading';
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    await form.resetForm();
    const data = await fetchCdnNodeReleases();
    if (active !== generation) return;
    releases.value = data.items || [];
    configured.value = Boolean(data.configured);
    ready.value = Boolean(
      data.installationReady &&
      !data.reason &&
      configured.value &&
      releases.value.length > 0 &&
      validNodeBootstrap(data.bootstrap),
    );
    reason.value = data.reason || '';
    drawer.setState({
      showConfirmButton: configured.value && releases.value.length > 0,
    });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (active !== generation) return;
    error.value = $t('nodes.artifactsUnavailable');
  } finally {
    if (active === generation) {
      phase.value = 'loaded';
      drawer.setState({ loading: false });
    }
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
    if (active !== generation) return;
    const issued = await issue.mutateAsync({
      areaId: String(values.areaId),
      releaseVersion: values.releaseVersion,
    });
    if (active !== generation) return;
    result.value = issued;
    now.value = Date.now();
    ready.value = Boolean(
      issued.installationReady &&
      !issued.reason &&
      validNodeBootstrap(issued.bootstrap),
    );
    reason.value = issued.reason || '';
    issue.reset();
    drawer.setState({ showConfirmButton: false });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (active !== generation) return;
    error.value = $t('nodes.failed');
  } finally {
    if (active === generation) {
      issue.reset();
      drawer.setState({ loading: false });
    }
  }
}
async function copy(value: string) {
  if (!value || expired.value) return;
  try {
    await navigator.clipboard.writeText(value);
    notification.success({ message: $t('nodes.copied') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({ message: $t('nodes.copyFailed') });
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
      :message="$t('nodes.installPrerequisites')"
      data-testid="install-prerequisites"
    />
    <a-alert
      v-if="phase === 'loading'"
      type="info"
      :message="$t('nodes.installLoading')"
      data-testid="install-loading"
    />
    <a-alert
      v-else-if="!error && !ready"
      type="warning"
      :message="$t(nodeInstallationReason(reason))"
      data-testid="installation-not-ready"
    />
    <a-alert
      v-else-if="!error"
      type="success"
      :message="$t('nodes.installationReady')"
      data-testid="installation-ready"
    />
    <a-alert
      v-if="phase === 'loaded' && !configured && !error"
      type="warning"
      :message="$t('nodes.artifactsUnconfigured')"
      data-testid="artifacts-unconfigured"
    />
    <a-empty
      v-if="phase === 'loaded' && configured && !error && releases.length === 0"
      :description="$t('nodes.installNoReleases')"
      data-testid="install-no-releases"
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
        v-if="!expired"
        :value="result.token"
        readonly
        autocomplete="off"
        :aria-label="$t('nodes.token')"
        data-testid="install-token"
      />
      <a-button
        v-if="!expired"
        data-testid="install-copy-token"
        @click="copy(result.token || '')"
      >
        {{ $t('nodes.copyToken') }}
      </a-button>
      <a-alert
        v-else
        type="warning"
        :message="$t('nodes.installExpired')"
        data-testid="install-expired"
      />
      <template v-if="command">
        <a-alert type="info" :message="$t('nodes.installTrustInstructions')" />
        <a-textarea
          :value="command"
          :rows="12"
          readonly
          :aria-label="$t('nodes.installCommand')"
          data-testid="install-command"
        />
        <a-button data-testid="install-copy-command" @click="copy(command)">
          {{ $t('nodes.copyCommand') }}
        </a-button>
      </template>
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
