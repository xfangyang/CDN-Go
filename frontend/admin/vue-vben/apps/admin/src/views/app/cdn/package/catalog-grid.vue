<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnPackageGroup, CdnPackagePlan } from '#/api';

import { computed, ref } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchPackageGroups,
  fetchPackagePlans,
  PaginationQuery,
  useDeletePackageGroup,
  usePackagePlanStatus,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import AssignDrawer from '../user-package/assign-drawer.vue';
import AssignmentDrawer from './assignment-drawer.vue';
import PackageEditor from './package-editor.vue';

const props = defineProps<{ kind: 'groups' | 'plans' }>();
type Row = CdnPackageGroup | CdnPackagePlan;
const isGroup = props.kind === 'groups';
const { hasAccessByCodes } = useAccess();
const canManageCatalog = computed(() =>
  hasAccessByCodes(['cdn:package:manage']),
);
const queryError = ref('');
const actionError = ref('');
const busy = ref(false);
const deleteGroup = useDeletePackageGroup();
const setStatus = usePackagePlanStatus();
const gridOptions: VxeGridProps<Row> = {
  height: 'auto',
  pagerConfig: {},
  rowConfig: { keyField: 'id' },
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        queryError.value = '';
        try {
          const query = new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: { name: values.name },
            orderBy: ['sort', 'id'],
          });
          return await (isGroup
            ? fetchPackageGroups(query)
            : fetchPackagePlans(query));
        } catch (error) {
          console.error(safeCdnRequestError(error));
          queryError.value = $t('packages.loadFailed');
          throw error;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('cdn.id'), width: 150 },
    { field: 'name', title: $t('cdn.name'), minWidth: 170 },
    { field: 'sort', title: $t('packages.sort'), width: 90 },
    {
      field: 'status',
      title: $t('cdn.status'),
      slots: { default: 'status' },
      minWidth: 150,
    },
    ...(isGroup
      ? []
      : [
          {
            field: 'saleScope',
            title: $t('packages.saleScope'),
            slots: { default: 'scope' },
            width: 100,
          },
          {
            field: 'lineGroupId',
            title: $t('packages.lineGroupId'),
            minWidth: 125,
          },
        ]),
    {
      field: 'action',
      title: $t('cdn.actions'),
      fixed: 'right',
      width: isGroup ? 195 : 450,
      showOverflow: false,
      slots: { default: 'action' },
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [{ fieldName: 'name', label: $t('cdn.name'), component: 'Input' }],
  },
});
const [Editor, editor] = useVbenDrawer({
  connectedComponent: PackageEditor,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
const [Assignments, assignments] = useVbenDrawer({
  connectedComponent: AssignmentDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
const [Purchase, purchase] = useVbenDrawer({
  connectedComponent: AssignDrawer,
});

function openEditor(row?: Row) {
  actionError.value = '';
  editor.setData({ kind: props.kind, row });
  editor.open();
}
function openAssignments(row: Row) {
  actionError.value = '';
  assignments.setData({ id: row.id });
  assignments.open();
}
function openPurchase(plan: CdnPackagePlan) {
  purchase.setData({ plan });
  purchase.open();
}
async function change(row: Row, enabled?: boolean) {
  if (busy.value || !row.id || !row.revision) return;
  busy.value = true;
  actionError.value = '';
  try {
    const key = { id: row.id, revision: row.revision };
    await (enabled === undefined
      ? deleteGroup.mutateAsync(key)
      : setStatus.mutateAsync({ ...key, enabled }));
    notification.success({
      message: $t(
        enabled === undefined ? 'packages.deleted' : 'packages.saved',
      ),
    });
    await grid.reload();
  } catch (error) {
    const failure = safeCdnRequestError(error);
    console.error(failure);
    actionError.value = failure.message || $t('packages.saveFailed');
    await grid.reload();
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <a-alert
    v-if="queryError"
    class="mb-4"
    type="error"
    :message="queryError"
    data-testid="package-load-error"
  >
    <template #action>
      <a-button @click="grid.reload()">
        {{ $t('cdn.retry') }}
      </a-button>
    </template>
  </a-alert>
  <a-alert
    v-if="actionError"
    class="mb-4"
    type="error"
    :message="actionError"
    data-testid="package-action-error"
  />
  <Grid
    :data-testid="`package-${kind}-grid`"
    :table-title="$t(isGroup ? 'packages.groups' : 'packages.plans')"
  >
    <template #toolbar-tools>
      <a-button
        v-access:code="['cdn:package:manage']"
        type="primary"
        :data-testid="`package-${kind}-create`"
        @click="openEditor()"
      >
        {{ $t(isGroup ? 'packages.createGroup' : 'packages.createPlan') }}
      </a-button>
    </template>
    <template #status="{ row }">
      <a-tag
        :color="(isGroup ? row.visible : row.enabled) ? 'green' : 'default'"
      >
        {{
          $t(
            isGroup
              ? row.visible
                ? 'packages.visible'
                : 'packages.hidden'
              : row.enabled
                ? 'packages.enabled'
                : 'cdn.disabled',
          )
        }}
      </a-tag>
    </template>
    <template #scope="{ row }">
      {{
        $t(
          row.saleScope === 'PACKAGE_SALE_SCOPE_ASSIGNED'
            ? 'packages.assigned'
            : 'packages.public',
        )
      }}
    </template>
    <template #action="{ row }">
      <a-space wrap>
        <template v-if="canManageCatalog">
          <a-button
            type="link"
            data-testid="package-edit"
            @click="openEditor(row)"
          >
            {{ $t('cdn.edit') }}
          </a-button>
          <template v-if="!isGroup">
            <a-button
              type="link"
              data-testid="package-assignments"
              @click="openAssignments(row)"
            >
              {{ $t('packages.assignments') }}
            </a-button>
            <a-popconfirm
              v-if="row.enabled"
              :title="$t('packages.disableConfirm')"
              @confirm="change(row, false)"
            >
              <a-button
                danger
                type="link"
                :disabled="busy"
                data-testid="package-disable"
              >
                {{ $t('cdn.disable') }}
              </a-button>
            </a-popconfirm>
            <a-button
              v-else
              type="link"
              :disabled="busy"
              data-testid="package-enable"
              @click="change(row, true)"
            >
              {{ $t('cdn.enable') }}
            </a-button>
          </template>
          <a-popconfirm
            v-else
            :title="$t('packages.deleteConfirm')"
            @confirm="change(row)"
          >
            <a-button
              danger
              type="link"
              :disabled="busy"
              data-testid="package-group-delete"
            >
              {{ $t('packages.deleteGroup') }}
            </a-button>
          </a-popconfirm>
        </template>
        <a-button
          v-if="!isGroup && row.enabled"
          v-access:code="['cdn:user-package:manage']"
          type="link"
          data-testid="package-plan-assign-open"
          @click="openPurchase(row)"
        >
          {{ $t('package-purchase.assign') }}
        </a-button>
      </a-space>
    </template>
  </Grid>
  <Editor />
  <Assignments />
  <Purchase v-if="!isGroup" />
</template>
