<script setup lang="ts">
import type { CdnMonitorNotificationRule, CdnMonitorSettings } from '#/api';

import { computed, ref, watch } from 'vue';

import { useAccess } from '@vben/access';
import { Page, useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListUsers,
  makeUpdateMask,
  monitorBooleanColor,
  monitorBooleanFormValue,
  monitorBooleanFromForm,
  monitorBooleanName,
  monitorNotificationEventName,
  monitorNotificationEvents,
  PaginationQuery,
  useMasterLicense,
  useMonitorSettings,
  useUpdateMonitorSettings,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const query = useMonitorSettings();
const update = useUpdateMonitorSettings();
const access = useAccess();
const license = useMasterLicense();
const editable = computed(
  () =>
    access.hasAccessByCodes(['cdn:settings:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const error = ref('');
const gateReady = ref(false);
const ruleReady = ref(false);
let gateVersion = 0;
let ruleVersion = 0;
const original = ref<CdnMonitorSettings>();
const selectedIndex = ref<number>();
type RuleRow = {
  _index: number;
  _revision: string;
} & CdnMonitorNotificationRule;
const [GateForm, gateForm] = useVbenForm({
  commonConfig: { componentProps: { class: 'w-full' }, disabled: true },
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'dnsAutoSwitchEnabled',
      component: 'Select',
      label: $t('monitor.fields.dnsAutoSwitchEnabled'),
      rules: 'selectRequired',
      componentProps: {
        'data-testid': 'monitor-gate-value',
        options: [
          { value: 'ENABLED', label: $t('monitor.enabled') },
          { value: 'DISABLED', label: $t('monitor.disabled') },
        ],
      },
    },
  ],
});
const [Gate, gate] = useVbenDrawer({
  showConfirmButton: false,
  async onOpenChange(open) {
    const current = ++gateVersion;
    gateReady.value = false;
    if (open) {
      original.value = query.data.value;
      error.value = '';
      gate.setState({ loading: true });
      try {
        await gateForm.resetForm();
        await gateForm.setValues({
          dnsAutoSwitchEnabled: monitorBooleanFormValue(
            original.value?.dnsAutoSwitchEnabled,
          ),
        });
        if (current === gateVersion) gateReady.value = true;
      } catch (error_) {
        console.error(safeCdnRequestError(error_));
        if (current === gateVersion) error.value = $t('monitor.failed');
      } finally {
        if (current === gateVersion) gate.setState({ loading: false });
      }
    } else original.value = undefined;
  },
});
const [RuleForm, ruleForm] = useVbenForm({
  commonConfig: { componentProps: { class: 'w-full' }, disabled: true },
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'event',
      component: 'Select',
      label: $t('monitor.fields.event'),
      rules: 'selectRequired',
      componentProps: {
        'data-testid': 'monitor-notify-event',
        options: monitorNotificationEvents.map((value) => ({
          value,
          label: monitorNotificationEventName(value),
        })),
      },
    },
    {
      fieldName: 'adminIds',
      component: 'ApiSelect',
      label: $t('monitor.fields.adminIds'),
      rules: 'selectRequired',
      componentProps: {
        'data-testid': 'monitor-notify-admins',
        mode: 'multiple',
        api: () => fetchListUsers(new PaginationQuery({ orderBy: ['id'] })),
        afterFetch: (r: {
          items?: {
            id?: number;
            status?: string;
            username?: string;
            userType?: string;
          }[];
        }) =>
          (r.items || [])
            .filter((x) => x.userType === 'ADMIN' && x.status === 'NORMAL')
            .map((x) => ({
              label: `${x.username} (${x.id})`,
              value: String(x.id),
            })),
      },
    },
    {
      fieldName: 'channels',
      component: 'Select',
      label: $t('monitor.channels'),
      componentProps: {
        'data-testid': 'monitor-notify-channels',
        mode: 'multiple',
        options: [
          { value: 'email', label: $t('monitor.email') },
          { value: 'sms', label: $t('monitor.sms') },
        ],
      },
    },
    {
      fieldName: 'subject',
      component: 'Input',
      label: $t('monitor.fields.subject'),
      rules: 'required',
      dependencies: {
        triggerFields: ['channels'],
        if: (v) => (v.channels || []).includes('email'),
      },
      componentProps: {
        'data-testid': 'monitor-notify-subject',
        maxlength: 200,
      },
    },
    {
      fieldName: 'content',
      component: 'Textarea',
      label: $t('monitor.fields.content'),
      rules: 'required',
      dependencies: {
        triggerFields: ['channels'],
        if: (v) => (v.channels || []).includes('email'),
      },
      componentProps: { 'data-testid': 'monitor-notify-content', rows: 5 },
    },
    {
      fieldName: 'smsTemplateId',
      component: 'Input',
      label: $t('monitor.fields.smsTemplateId'),
      rules: 'required',
      dependencies: {
        triggerFields: ['channels'],
        if: (v) => (v.channels || []).includes('sms'),
      },
      componentProps: { 'data-testid': 'monitor-notify-template' },
    },
  ],
});
const [Rule, rule] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    if (!open) {
      ruleVersion++;
      ruleReady.value = false;
      original.value = undefined;
      selectedIndex.value = undefined;
    }
  },
});
watch(
  [editable, gateReady, update.isPending],
  ([canEdit, loaded, pending]) =>
    gateForm.setState({
      commonConfig: { disabled: !canEdit || !loaded || pending },
    }),
  { immediate: true },
);
watch(
  [editable, ruleReady, update.isPending],
  ([canEdit, loaded, pending]) =>
    ruleForm.setState({
      commonConfig: { disabled: !canEdit || !loaded || pending },
    }),
  { immediate: true },
);
const [Rules, rules] = useVbenVxeGrid({
  gridOptions: {
    pagerConfig: { enabled: false },
    rowConfig: { keyField: '_index' },
    columns: [
      {
        field: 'event',
        title: $t('monitor.fields.event'),
        minWidth: 150,
        slots: { default: 'event' },
      },
      {
        field: 'adminIds',
        title: $t('monitor.fields.adminIds'),
        minWidth: 150,
        slots: { default: 'admins' },
      },
      {
        field: 'email',
        title: $t('monitor.email'),
        width: 100,
        slots: { default: 'email' },
      },
      {
        field: 'sms',
        title: $t('monitor.sms'),
        width: 100,
        slots: { default: 'sms' },
      },
      { field: 'subject', title: $t('monitor.fields.subject'), minWidth: 180 },
      {
        field: 'smsTemplateId',
        title: $t('monitor.fields.smsTemplateId'),
        minWidth: 150,
      },
      {
        field: 'actions',
        title: $t('cdn.actions'),
        width: 150,
        slots: { default: 'actions' },
      },
    ],
  },
});
watch(
  query.data,
  (data) => {
    if (data)
      rules.setGridOptions({
        data: (data.notifications || []).map((row, index) => ({
          ...row,
          _index: index,
          _revision: data.revision || '',
        })),
      });
  },
  { immediate: true },
);
async function openRule(row?: RuleRow) {
  const current = ++ruleVersion;
  ruleReady.value = false;
  original.value = query.data.value;
  selectedIndex.value = row?._index;
  error.value = '';
  rule.open();
  rule.setState({ loading: true });
  try {
    await ruleForm.resetForm();
    if (row)
      await ruleForm.setValues({
        ...row,
        channels: [
          ...(row.email ? ['email'] : []),
          ...(row.sms ? ['sms'] : []),
        ],
      });
    if (current === ruleVersion) ruleReady.value = true;
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === ruleVersion) error.value = $t('monitor.failed');
  } finally {
    if (current === ruleVersion) rule.setState({ loading: false });
  }
}
async function saveGate() {
  if (!editable.value || !gateReady.value || !original.value?.revision) return;
  const validation = await gateForm.validate();
  if (!validation.valid) return;
  gate.setState({ loading: true });
  error.value = '';
  try {
    const values = await gateForm.getValues();
    const value = monitorBooleanFromForm(values.dnsAutoSwitchEnabled);
    await update.mutateAsync({
      revision: original.value.revision,
      data: { dnsAutoSwitchEnabled: value } as CdnMonitorSettings,
      updateMask: makeUpdateMask(['dnsAutoSwitchEnabled'], false),
    });
    await query.refetch();
    gate.close();
    notification.success({ message: $t('monitor.saved') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('monitor.failed');
  } finally {
    gate.setState({ loading: false });
  }
}
async function saveRule() {
  if (!editable.value || !ruleReady.value || !original.value?.revision) return;
  const validation = await ruleForm.validate();
  if (!validation.valid) return;
  rule.setState({ loading: true });
  error.value = '';
  try {
    const values = await ruleForm.getValues();
    const channels = values.channels || [];
    const row: CdnMonitorNotificationRule = {
      event: values.event,
      adminIds: values.adminIds || [],
      email: channels.includes('email'),
      sms: channels.includes('sms'),
      subject: channels.includes('email') ? values.subject : '',
      content: channels.includes('email') ? values.content : '',
      smsTemplateId: channels.includes('sms') ? values.smsTemplateId : '',
    };
    const rows = [...(original.value.notifications || [])];
    if (selectedIndex.value === undefined) rows.push(row);
    else rows[selectedIndex.value] = row;
    await update.mutateAsync({
      revision: original.value.revision,
      data: { notifications: rows } as CdnMonitorSettings,
      updateMask: makeUpdateMask(['notifications'], false),
    });
    await query.refetch();
    rule.close();
    notification.success({ message: $t('monitor.notificationSaved') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('monitor.failed');
  } finally {
    rule.setState({ loading: false });
  }
}
async function removeRule(row: RuleRow) {
  if (
    !editable.value ||
    !query.data.value?.revision ||
    row._revision !== query.data.value.revision
  ) {
    notification.error({ message: $t('monitor.failed') });
    return;
  }
  try {
    const rows = (query.data.value.notifications || []).filter(
      (_, i) => i !== row._index,
    );
    await update.mutateAsync({
      revision: row._revision,
      data: { notifications: rows } as CdnMonitorSettings,
      updateMask: makeUpdateMask(['notifications'], false),
    });
    await query.refetch();
    notification.success({ message: $t('monitor.notificationSaved') });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({ message: $t('monitor.failed') });
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert type="info" :message="$t('monitor.gateHint')" class="mb-4" />
    <a-spin
      v-if="query.isPending.value"
      :spinning="true"
      data-testid="monitor-settings-loading"
    />
    <a-alert
      v-else-if="query.isError.value"
      type="error"
      :message="$t('monitor.failed')"
      data-testid="monitor-settings-error"
    >
      <template #action>
        <a-button @click="query.refetch()">
          {{ $t('monitor.retry') }}
        </a-button>
      </template>
    </a-alert>
    <template v-else-if="query.data.value">
      <a-alert
        v-if="!editable"
        type="warning"
        :message="$t('monitor.settingsReadonly')"
        class="mb-4"
        data-testid="monitor-settings-readonly"
      />
      <a-descriptions :column="1" bordered class="mb-4">
        <a-descriptions-item :label="$t('monitor.fields.dnsAutoSwitchEnabled')">
          <a-tag
            :color="monitorBooleanColor(query.data.value.dnsAutoSwitchEnabled)"
            data-testid="monitor-gate-state"
          >
            {{ monitorBooleanName(query.data.value.dnsAutoSwitchEnabled) }}
          </a-tag>
        </a-descriptions-item>
        <a-descriptions-item :label="$t('monitor.fields.enabledAt')">
          {{ query.data.value.enabledAt || '—' }}
        </a-descriptions-item>
      </a-descriptions>
      <a-button
        v-if="editable"
        type="primary"
        class="mb-4"
        data-testid="monitor-gate-edit"
        @click="gate.open()"
      >
        {{ $t('monitor.edit') }}
      </a-button>
      <a-alert
        type="info"
        :message="$t('monitor.notificationHint')"
        class="mb-4"
      />
      <Rules
        :table-title="$t('monitor.notifications')"
        data-testid="monitor-notifications"
      >
        <template #toolbar-tools>
          <a-button
            v-if="editable"
            data-testid="monitor-notify-add"
            @click="openRule()"
          >
            {{ $t('monitor.addNotification') }}
          </a-button>
        </template>
        <template #event="{ row }">
          {{ monitorNotificationEventName(row.event) }}
        </template>
        <template #admins="{ row }">
          {{ row.adminIds?.join(', ') || '—' }}
        </template>
        <template #email="{ row }">
          {{ row.email ? $t('monitor.yes') : $t('monitor.no') }}
        </template>
        <template #sms="{ row }">
          {{ row.sms ? $t('monitor.yes') : $t('monitor.no') }}
        </template>
        <template #actions="{ row }">
          <a-button
            v-if="editable"
            type="link"
            data-testid="monitor-notify-edit"
            @click="openRule(row)"
          >
            {{ $t('monitor.edit') }}
          </a-button>
          <a-popconfirm
            v-if="editable"
            :title="$t('monitor.notificationDelete')"
            @confirm="removeRule(row)"
          >
            <a-button type="link" danger data-testid="monitor-notify-delete">
              {{ $t('monitor.delete') }}
            </a-button>
          </a-popconfirm>
        </template>
      </Rules>
    </template>
    <Gate :title="$t('monitor.fields.dnsAutoSwitchEnabled')">
      <a-alert
        type="warning"
        :message="$t('monitor.gateConfirm')"
        class="mb-4"
      />
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="monitor-gate-error"
      />
      <GateForm />
      <template #footer>
        <a-button @click="gate.close()">{{ $t('ui.button.cancel') }}</a-button>
        <a-popconfirm
          v-if="editable"
          :title="$t('monitor.gateConfirm')"
          @confirm="saveGate"
        >
          <a-button
            type="primary"
            data-testid="monitor-gate-save"
            :disabled="!gateReady || update.isPending.value"
          >
            {{ $t('monitor.save') }}
          </a-button>
        </a-popconfirm>
      </template>
    </Gate>
    <Rule :title="$t('monitor.notifications')" class="w-[720px]">
      <a-alert
        type="info"
        :message="$t('monitor.notificationHint')"
        class="mb-4"
      />
      <a-alert
        v-if="error"
        type="error"
        :message="error"
        data-testid="monitor-notify-error"
      />
      <RuleForm />
      <template #footer>
        <a-button @click="rule.close()">{{ $t('ui.button.cancel') }}</a-button>
        <a-button
          v-if="editable"
          type="primary"
          data-testid="monitor-notify-save"
          :disabled="!ruleReady || update.isPending.value"
          @click="saveRule"
        >
          {{ $t('monitor.save') }}
        </a-button>
      </template>
    </Rule>
  </Page>
</template>
