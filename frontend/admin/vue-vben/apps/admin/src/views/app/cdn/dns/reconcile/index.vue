<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnDNSReconcileItem } from '#/api';

import { computed, h, ref } from 'vue';

import { useAccess } from '@vben/access';
import { Page, useVbenDrawer } from '@vben/common-ui';
import { LucideEye } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  dnsCompleteObject,
  dnsReconcileActionName,
  dnsReconcileBlockedName,
  dnsReconcileCanApply,
  dnsReconcileClassColor,
  dnsReconcileClassName,
  dnsReconcileRequest,
  fetchDNSReconcile,
  fetchRootDomains,
  PaginationQuery,
  useApplyDNSReconcile,
  useMasterLicense,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const access = useAccess();
const license = useMasterLicense();
const apply = useApplyDNSReconcile();
const editable = computed(
  () =>
    access.hasAccessByCodes(['cdn:dns:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const error = ref('');
const selectedRoot = ref('');
const selected = ref<CdnDNSReconcileItem>();
const confirmed = ref(false);
const previewValid = ref(false);
const actionError = ref('');
let viewVersion = 0;
let previewVersion = -1;

const [ConfirmationForm, confirmationForm] = useVbenForm({
  showDefaultActions: false,
  handleValuesChange(values) {
    confirmed.value = values.confirmed === true;
  },
  schema: [
    {
      fieldName: 'confirmed',
      component: 'Checkbox',
      label: '',
      defaultValue: false,
      renderComponentContent: () => ({
        default: () => $t('dns.reconcile.ack'),
      }),
      componentProps: { 'data-testid': 'dns-reconcile-confirm' },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange() {
    confirmed.value = false;
    if (confirmationForm.isMounted)
      void confirmationForm.setValues({ confirmed: false });
  },
});
function invalidatePreview() {
  viewVersion++;
  previewValid.value = false;
  confirmed.value = false;
  if (confirmationForm.isMounted)
    void confirmationForm.setValues({ confirmed: false });
}
const gridOptions: VxeGridProps<CdnDNSReconcileItem> = {
  height: 'auto',
  rowConfig: { keyField: 'rowKey' },
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  columns: [
    {
      field: 'classification',
      title: $t('dns.reconcile.classification'),
      minWidth: 150,
      slots: { default: 'classification' },
    },
    { field: 'fqdn', title: $t('dns.fqdn'), minWidth: 230 },
    { field: 'providerRecordId', title: $t('dns.recordID'), minWidth: 170 },
    { field: 'zoneId', title: $t('dns.zone'), minWidth: 170 },
    { field: 'generation', title: $t('dns.desired'), width: 110 },
    {
      field: 'blockedReason',
      title: $t('dns.reconcile.eligibility'),
      minWidth: 260,
      slots: { default: 'eligibility' },
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      width: 90,
      fixed: 'right',
      slots: { default: 'action' },
    },
  ],
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        invalidatePreview();
        error.value = '';
        selectedRoot.value = String(values.root_domain_id || '');
        if (!selectedRoot.value) return { items: [], total: '0' };
        try {
          return await fetchDNSReconcile(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: [],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('dns.reconcile.loadFailed');
          throw error_;
        }
      },
    },
  },
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        fieldName: 'root_domain_id',
        component: 'ApiSelect',
        label: $t('dns.domain'),
        componentProps: {
          'data-testid': 'dns-reconcile-root',
          api: () => fetchRootDomains(new PaginationQuery({ orderBy: ['id'] })),
          afterFetch: (response: {
            items?: { domain: string; id: string }[];
          }) =>
            (response.items || []).map((row) => ({
              label: `${row.domain} (${row.id})`,
              value: row.id,
            })),
          showSearch: true,
          filterOption: (value: string, option: { label?: string }) =>
            (option.label || '').toLowerCase().includes(value.toLowerCase()),
        },
      },
    ],
  },
});
function inspect(row: CdnDNSReconcileItem) {
  selected.value = { ...row };
  previewVersion = viewVersion;
  previewValid.value = true;
  confirmed.value = false;
  actionError.value = '';
  drawer.open();
}
async function submit() {
  const row = selected.value;
  const values = await confirmationForm.getValues();
  if (
    !row ||
    !editable.value ||
    !previewValid.value ||
    previewVersion !== viewVersion ||
    row.rootDomainId !== selectedRoot.value ||
    values.confirmed !== true
  ) {
    actionError.value = $t('dns.reconcile.confirmAgain');
    return;
  }
  drawer.setState({ loading: true });
  try {
    const task = await apply.mutateAsync(dnsReconcileRequest(row, true));
    notification.success({
      message: $t('dns.reconcile.queued'),
      description: $t('dns.reconcile.queuedTask', { id: task.id }),
    });
    drawer.close();
    await grid.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    actionError.value = $t('dns.reconcile.confirmAgain');
    notification.error({ message: $t('dns.reconcile.applyFailed') });
  } finally {
    invalidatePreview();
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      type="info"
      :message="$t('dns.reconcile.readOnlyCheck')"
      class="mb-4"
    />
    <a-alert
      v-if="!editable"
      type="warning"
      :message="$t('dns.reconcile.readonly')"
      class="mb-4"
      data-testid="dns-reconcile-readonly"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="dns-reconcile-error"
    >
      <template #action>
        <a-button @click="grid.reload()">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="!selectedRoot"
      type="info"
      :message="$t('dns.reconcile.chooseRoot')"
      data-testid="dns-reconcile-choose-root"
    />
    <Grid
      :table-title="$t('dns.reconcile.title')"
      data-testid="dns-reconcile-grid"
    >
      <template #classification="{ row }">
        <a-tag :color="dnsReconcileClassColor(row.classification)">
          {{ dnsReconcileClassName(row.classification) }}
        </a-tag>
      </template>
      <template #eligibility="{ row }">
        {{
          row.blockedReason
            ? dnsReconcileBlockedName(row.blockedReason)
            : dnsReconcileCanApply(row)
              ? dnsReconcileActionName(row.allowedAction)
              : $t('dns.reconcile.noAction')
        }}
      </template>
      <template #action="{ row }">
        <a-button
          type="link"
          :icon="h(LucideEye)"
          :aria-label="$t('dns.reconcile.inspect')"
          data-testid="dns-reconcile-inspect"
          @click="inspect(row)"
        />
      </template>
    </Grid>
    <Drawer :title="$t('dns.reconcile.inspect')" class="w-[780px]">
      <a-alert
        v-if="!previewValid"
        type="warning"
        :message="$t('dns.reconcile.confirmAgain')"
        class="mb-4"
        data-testid="dns-reconcile-expired"
      />
      <a-alert
        v-if="selected?.blockedReason"
        type="warning"
        :message="dnsReconcileBlockedName(selected.blockedReason)"
        class="mb-4"
        data-testid="dns-reconcile-blocked"
      />
      <a-alert
        v-if="actionError"
        type="error"
        :message="actionError"
        class="mb-4"
        data-testid="dns-reconcile-action-error"
      />
      <a-descriptions :column="1" bordered class="mb-4">
        <a-descriptions-item :label="$t('dns.domain')">
          {{ selected?.rootDomainId }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('dns.fqdn')">
          {{ selected?.fqdn }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('dns.provider')">
          {{ selected?.provider }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('dns.zone')">
          {{ selected?.zoneId }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('dns.recordID')">
          {{ selected?.providerRecordId || '—' }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('dns.desired')">
          {{ selected?.generation }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('dns.reconcile.digest')">
          {{ selected?.objectDigest }}
        </a-descriptions-item>
      </a-descriptions>
      <a-space
        direction="vertical"
        class="w-full"
        data-testid="dns-reconcile-object"
      >
        <a-typography-text strong>{{ $t('dns.object') }}</a-typography-text>
        <a-textarea
          :value="dnsCompleteObject(selected?.actualJson)"
          readonly
          :rows="10"
          :aria-label="$t('dns.object')"
          data-testid="dns-reconcile-actual"
        />
        <a-typography-text strong>
          {{ $t('dns.currentDesired') }}
        </a-typography-text>
        <a-textarea
          :value="dnsCompleteObject(selected?.desiredJson)"
          readonly
          :rows="8"
          :aria-label="$t('dns.currentDesired')"
          data-testid="dns-reconcile-desired"
        />
        <template
          v-if="editable && dnsReconcileCanApply(selected) && previewValid"
        >
          <a-alert
            type="warning"
            :message="
              $t(`dns.reconcile.consequence.${selected?.allowedAction}`)
            "
            data-testid="dns-reconcile-consequence"
          />
          <ConfirmationForm />
        </template>
      </a-space>
      <template #footer>
        <a-button @click="drawer.close()">
          {{ $t('ui.button.cancel') }}
        </a-button>
        <a-button
          v-if="editable && dnsReconcileCanApply(selected)"
          type="primary"
          :danger="selected?.allowedAction === 'DELETE'"
          :disabled="!confirmed || !previewValid"
          :loading="apply.isPending.value"
          data-testid="dns-reconcile-apply"
          @click="submit"
        >
          {{ dnsReconcileActionName(selected?.allowedAction) }}
        </a-button>
      </template>
    </Drawer>
  </Page>
</template>
