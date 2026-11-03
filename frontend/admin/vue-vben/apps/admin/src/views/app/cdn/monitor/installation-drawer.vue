<script setup lang="ts">
import type { CdnMonitorInstallation, CdnMonitorPoint } from '#/api';

import { computed, ref, watch } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchMonitorInstallation,
  fetchMonitorPoint,
  useIssueMonitorInstallation,
  useMasterLicense,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const point = ref<CdnMonitorPoint>();
const preview = ref<CdnMonitorInstallation>();
const issued = ref<CdnMonitorInstallation>();
const error = ref('');
const issuing = ref(false);
const loading = ref(false);
let version = 0;
const access = useAccess();
const license = useMasterLicense();
const editable = computed(
  () =>
    access.hasAccessByCodes(['cdn:monitor:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const issue = useIssueMonitorInstallation();
const [Form, form] = useVbenForm({
  commonConfig: { componentProps: { class: 'w-full' }, disabled: true },
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'version',
      component: 'Select',
      label: $t('monitor.version'),
      rules: 'selectRequired',
      componentProps: { 'data-testid': 'monitor-install-version', options: [] },
    },
    {
      fieldName: 'validForSeconds',
      component: 'InputNumber',
      label: $t('monitor.validForSeconds'),
      rules: 'required',
      componentProps: {
        min: 1,
        max: 86_400,
        precision: 0,
        'data-testid': 'monitor-install-lifetime',
      },
    },
  ],
});
const [Secret, secret] = useVbenForm({
  commonConfig: { componentProps: { class: 'w-full' } },
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'token',
      component: 'InputPassword',
      label: $t('monitor.tokenOnce'),
      componentProps: {
        readonly: true,
        autocomplete: 'off',
        'data-testid': 'monitor-install-token',
      },
    },
  ],
});
const formDisabled = computed(
  () =>
    !editable.value ||
    loading.value ||
    !preview.value?.ready ||
    issuing.value ||
    issue.isPending.value ||
    !!issued.value,
);
watch(
  formDisabled,
  (disabled) => form.setState({ commonConfig: { disabled } }),
  { immediate: true },
);
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    version++;
    issued.value = undefined;
    issue.reset();
    if (secret.isMounted) void secret.setValues({ token: '' });
    if (open) void load();
    else {
      point.value = undefined;
      preview.value = undefined;
      error.value = '';
    }
  },
});
async function load() {
  const current = ++version;
  loading.value = true;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const id = drawer.getData<{ id: string }>().id;
    const [row, ready] = await Promise.all([
      fetchMonitorPoint(id),
      fetchMonitorInstallation(id),
    ]);
    if (current !== version) return;
    point.value = row;
    preview.value = ready;
    await form.resetForm();
    form.updateSchema([
      {
        fieldName: 'version',
        componentProps: {
          options: (ready.availableVersions || []).map((value) => ({
            value,
            label: value,
          })),
        },
      },
    ]);
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === version) error.value = $t('monitor.failed');
  } finally {
    if (current === version) {
      loading.value = false;
      drawer.setState({ loading: false });
    }
  }
}
async function issueToken() {
  const current = version;
  const row = point.value;
  if (
    !editable.value ||
    !row?.id ||
    !row.revision ||
    !preview.value?.ready ||
    issuing.value ||
    issue.isPending.value ||
    issued.value
  )
    return;
  // Serialize the validation and request, including the time before mutation pending is observable.
  issuing.value = true;
  drawer.setState({ loading: true });
  error.value = '';
  issue.reset();
  try {
    const validation = await form.validate();
    if (!validation.valid || current !== version) return;
    const values = await form.getValues();
    if (current !== version) return;
    const result = await issue.mutateAsync({
      id: row.id,
      revision: row.revision,
      version: values.version,
      validForSeconds: values.validForSeconds,
    });
    if (current !== version) {
      issue.reset();
      return;
    }
    preview.value = {
      ...result,
      installToken: undefined,
      expiresAt: undefined,
    };
    if (result.ready && result.installToken) {
      issued.value = result;
      await secret.setValues({ token: result.installToken });
      if (current !== version) {
        issued.value = undefined;
        issue.reset();
        await secret.setValues({ token: '' });
      }
    }
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === version) error.value = $t('monitor.failed');
  } finally {
    issuing.value = false;
    if (current === version) drawer.setState({ loading: false });
  }
}

async function copy(value?: string) {
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    notification.success({ message: $t('monitor.copied') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({ message: $t('monitor.failed') });
  }
}
</script>
<template>
  <Drawer :title="$t('monitor.installation')" class="w-[800px]">
    <a-alert
      type="info"
      :message="$t('monitor.installationHint')"
      class="mb-4"
    />
    <a-alert
      type="warning"
      :message="$t('monitor.uninstallHint')"
      class="mb-4"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="monitor-install-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('monitor.retry') }}</a-button>
      </template>
    </a-alert>
    <a-descriptions :column="1" bordered class="mb-4">
      <a-descriptions-item :label="$t('monitor.fields.id')">
        {{ point?.id }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('monitor.fields.name')">
        {{ point?.name }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('monitor.communicationUrl')">
        {{ preview?.communicationUrl }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('monitor.caSha256')">
        {{ preview?.caSha256 }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('monitor.blockedReasons')">
        {{ preview?.blockedReasons?.join(', ') || '—' }}
      </a-descriptions-item>
    </a-descriptions>
    <a-alert
      v-if="preview"
      :type="preview.ready ? 'success' : 'warning'"
      :message="
        $t(
          preview.ready
            ? 'monitor.installationReady'
            : 'monitor.installationBlocked',
        )
      "
      class="mb-4"
      data-testid="monitor-install-readiness"
    />
    <a-textarea
      v-if="preview?.command && !issued"
      :value="preview.command"
      readonly
      :rows="8"
      :aria-label="$t('monitor.command')"
      data-testid="monitor-install-preview-command"
      class="mb-4"
    />
    <template v-if="editable">
      <Form />
      <a-button
        type="primary"
        :disabled="
          !preview?.ready || !!issued || issuing || issue.isPending.value
        "
        data-testid="monitor-install-issue"
        @click="issueToken"
      >
        {{ $t('monitor.issueInstallation') }}
      </a-button>
    </template>
    <a-alert v-else type="warning" :message="$t('monitor.readonly')" />
    <a-space
      v-show="issued"
      direction="vertical"
      class="mt-4 w-full"
      data-testid="monitor-install-once"
    >
      <Secret />
      <a-button
        data-testid="monitor-install-copy-token"
        @click="copy(issued?.installToken)"
      >
        {{ $t('monitor.copyToken') }}
      </a-button>
      <a-descriptions :column="1">
        <a-descriptions-item :label="$t('monitor.expiresAt')">
          {{ issued?.expiresAt }}
        </a-descriptions-item>
      </a-descriptions>
      <a-textarea
        :value="issued?.command"
        readonly
        :rows="10"
        :aria-label="$t('monitor.command')"
        data-testid="monitor-install-command"
      />
      <a-button
        data-testid="monitor-install-copy"
        @click="copy(issued?.command)"
      >
        {{ $t('monitor.copyCommand') }}
      </a-button>
    </a-space>
  </Drawer>
</template>
