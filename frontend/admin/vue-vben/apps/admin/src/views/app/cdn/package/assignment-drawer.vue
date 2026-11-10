<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnPackagePlan, CdnPackagePlanAssignment } from '#/api';

import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchPackageAssignments,
  fetchPackagePlan,
  PaginationQuery,
  usePackageAssignment,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const plan = ref<CdnPackagePlan>();
const selected = ref('');
const error = ref('');
const busy = ref(false);
const change = usePackageAssignment();
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      component: 'CdnCustomerSelect',
      fieldName: 'userId',
      label: $t('packages.customer'),
      rules: 'selectRequired',
      componentProps: { 'data-testid': 'package-assignment-customer' },
    },
  ],
});
const options: VxeGridProps<CdnPackagePlanAssignment> = {
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  height: 300,
  proxyConfig: {
    ajax: {
      async query({ page }) {
        if (!plan.value?.id) return { items: [], total: '0' };
        try {
          return await fetchPackageAssignments(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: { planId: plan.value.id },
              orderBy: ['userId'],
            }),
          );
        } catch (error_) {
          report(error_);
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'userId', title: $t('packages.customer'), minWidth: 170 },
    {
      field: 'createdAt',
      title: $t('packages.createdAt'),
      formatter: 'formatDateTime',
      minWidth: 185,
    },
    {
      field: 'action',
      title: $t('cdn.actions'),
      width: 135,
      slots: { default: 'action' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({ gridOptions: options });

function report(cause: unknown) {
  const failure = safeCdnRequestError(cause);
  console.error(failure);
  error.value = failure.message || $t('packages.saveFailed');
}
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    if (!open) {
      selected.value = '';
      plan.value = undefined;
      return;
    }
    selected.value = drawer.getData<{ id: string }>().id;
    void load();
  },
});
async function load() {
  const id = selected.value;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const next = await fetchPackagePlan(id);
    if (id !== selected.value) return;
    plan.value = next;
    await form.resetForm();
    await grid.reload();
  } catch (error_) {
    if (id === selected.value) report(error_);
  } finally {
    if (id === selected.value) drawer.setState({ loading: false });
  }
}
async function setCustomer(grant: boolean, userId?: string) {
  if (!plan.value?.id || !plan.value.revision || busy.value) return;
  if (grant) {
    const { valid } = await form.validate();
    if (!valid) return;
    const fields = await form.getValues();
    userId = fields.userId;
  }
  if (!userId) return;
  busy.value = true;
  error.value = '';
  try {
    plan.value = await change.mutateAsync({
      id: plan.value.id,
      revision: plan.value.revision,
      userId,
      grant,
    });
    if (grant) await form.resetForm();
    notification.success({ message: $t('packages.saved') });
    await grid.reload();
  } catch (error_) {
    report(error_);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Drawer class="w-[min(680px,100vw)]" :title="$t('packages.assignments')">
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="package-assignment-error"
    >
      <template #action>
        <a-button @click="load()">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <div v-if="plan?.saleScope === 'PACKAGE_SALE_SCOPE_ASSIGNED'" class="mb-4">
      <p class="text-muted-foreground mb-3">{{ $t('packages.grantHint') }}</p>
      <Form />
      <a-button
        type="primary"
        :loading="busy"
        data-testid="package-grant"
        @click="setCustomer(true)"
      >
        {{ $t('packages.grant') }}
      </a-button>
    </div>
    <Grid data-testid="package-assignment-grid">
      <template #action="{ row }">
        <a-popconfirm
          :title="$t('packages.revokeConfirm')"
          @confirm="setCustomer(false, row.userId)"
        >
          <a-button
            danger
            type="link"
            :disabled="busy"
            data-testid="package-revoke"
          >
            {{ $t('packages.revoke') }}
          </a-button>
        </a-popconfirm>
      </template>
    </Grid>
  </Drawer>
</template>
