<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';

import { h, ref } from 'vue';

import { Page, useVbenDrawer, type VbenFormProps } from '@vben/common-ui';
import { LucideFilePenLine, LucideTrash2 } from '@vben/icons';

import { notification } from 'ant-design-vue';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListRoles,
  PaginationQuery,
  statusList,
  statusToColor,
  statusToName,
  useDeleteRole,
} from '#/api';
import { type permissionservicev1_Role as Role } from '#/api';
import TableExportButton from '#/components/TableExportButton.vue';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import RoleDrawer from './role-drawer.vue';
import { isFixedRole, isInternalRole } from './role-form';

const { mutateAsync: deleteRole } = useDeleteRole();
const error = ref('');

const formOptions: VbenFormProps = {
  // 默认展开
  collapsed: false,
  // 控制表单是否显示折叠按钮
  showCollapseButton: false,
  // 按下回车时是否提交表单
  submitOnEnter: true,
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.role.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.role.code'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Select',
      fieldName: 'status',
      label: $t('ui.table.status'),
      componentProps: {
        options: statusList,
        placeholder: $t('ui.placeholder.select'),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        allowClear: true,
        showSearch: true,
      },
    },
  ],
};

const gridOptions: VxeGridProps<Role> = {
  height: 'auto',
  stripe: false,
  toolbarConfig: {
    custom: true,
    export: true,
    import: false,
    refresh: true,
    zoom: true,
  },
  exportConfig: {},
  pagerConfig: {},
  rowConfig: {
    isHover: true,
  },

  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        error.value = '';
        try {
          return await fetchListRoles(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues,
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('rolePolicy.failed');
          throw error_;
        }
      },
    },
  },

  columns: [
    { title: $t('ui.table.seq'), type: 'seq', width: 50 },
    { title: $t('page.role.name'), field: 'name' },
    { title: $t('page.role.code'), field: 'code' },
    {
      title: $t('ui.table.status'),
      field: 'status',
      slots: { default: 'status' },
      width: 95,
    },
    { title: $t('ui.table.description'), field: 'description' },
    {
      title: $t('ui.table.createdAt'),
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('ui.table.action'),
      field: 'action',
      fixed: 'right',
      slots: { default: 'action' },
      width: 90,
    },
  ],
};

const exportFetcher = (page: number, pageSize: number) =>
  fetchListRoles(new PaginationQuery({ paging: { page, pageSize } }));

const [Grid, gridApi] = useVbenVxeGrid({ gridOptions, formOptions });

const [Drawer, drawerApi] = useVbenDrawer({
  // 连接抽离的组件
  connectedComponent: RoleDrawer,

  onOpenChange(isOpen: boolean) {
    if (!isOpen) {
      // 关闭时，重载表格数据
      gridApi.reload();
    }
  },
});

function openDrawer(create: boolean, row?: any) {
  drawerApi.setData({
    create,
    row,
  });
  drawerApi.open();
}

/* 创建 */
function handleCreate() {
  openDrawer(true);
}

/* 编辑 */
function handleEdit(row: any) {
  openDrawer(false, row);
}

/* 删除 */
async function handleDelete(row: any) {
  try {
    await deleteRole({ id: row.id });

    notification.success({
      message: $t('ui.notification.delete_success'),
    });

    await gridApi.reload();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    notification.error({
      message: $t('ui.notification.delete_failed'),
    });
  }
}
</script>

<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="roles-error"
    >
      <template #action>
        <a-button data-testid="roles-retry" @click="gridApi.reload()">
          {{ $t('rolePolicy.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid :table-title="$t('menu.permission.role')" data-testid="roles-grid">
      <template #toolbar-tools>
        <a-button
          class="mr-2"
          type="primary"
          v-access:code="['role:create']"
          data-testid="role-create"
          @click="handleCreate"
        >
          {{ $t('page.role.button.create') }}
        </a-button>
        <TableExportButton
          :fetcher="exportFetcher"
          :columns="gridOptions.columns"
          filename="roles"
        />
      </template>
      <template #status="{ row }">
        <a-tag :color="statusToColor(row.status)">
          {{ statusToName(row.status) }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button
          v-if="!isInternalRole(row.code)"
          v-access:code="['role:edit']"
          data-testid="role-edit"
          type="link"
          :icon="h(LucideFilePenLine)"
          @click.stop="handleEdit(row)"
        />
        <a-popconfirm
          v-if="
            !row.isProtected &&
            !isFixedRole(row.code) &&
            !isInternalRole(row.code)
          "
          :cancel-text="$t('ui.button.cancel')"
          :ok-text="$t('ui.button.ok')"
          :title="
            $t('ui.text.do_you_want_delete', {
              moduleName: $t('page.role.moduleName'),
            })
          "
          @confirm="handleDelete(row)"
        >
          <a-button
            danger
            type="link"
            v-access:code="['role:delete']"
            data-testid="role-delete"
            :icon="h(LucideTrash2)"
          />
        </a-popconfirm>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
