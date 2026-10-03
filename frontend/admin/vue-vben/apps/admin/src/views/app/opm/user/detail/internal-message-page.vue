<script lang="ts" setup>
import type { VxeGridProps } from '#/adapter/vxe-table';

import { Page, type VbenFormProps } from '@vben/common-ui';
import { dateInputToUTC, deploymentNow } from '@vben/utils';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchListUserInbox,
  internalMessageRecipientStatusColor,
  internalMessageRecipientStatusLabel,
  PaginationQuery,
} from '#/api';
import { type internal_messageservicev1_InternalMessageRecipient as InternalMessageRecipient } from '#/api';
import { $t } from '#/locales';

const props = defineProps({
  userId: { type: Number, default: undefined },
});

const formOptions: VbenFormProps = {
  // 默认展开
  collapsed: false,
  // 控制表单是否显示折叠按钮
  showCollapseButton: false,
  // 按下回车时是否提交表单
  submitOnEnter: true,
  schema: [
    {
      component: 'RangePicker',
      fieldName: 'createdAt',
      label: $t('ui.table.createdAt'),
      componentProps: {
        showTime: true,
        allowClear: true,
        presets: [
          {
            label: $t('ui.dateRange.today'),
            value: [
              deploymentNow().startOf('day'),
              deploymentNow().endOf('day'),
            ],
          },
          {
            label: $t('ui.dateRange.yesterday'),
            value: [
              deploymentNow().subtract(1, 'day').startOf('day'),
              deploymentNow().subtract(1, 'day').endOf('day'),
            ],
          },
          {
            label: $t('ui.dateRange.thisWeek'),
            value: [
              deploymentNow().startOf('week'),
              deploymentNow().endOf('week'),
            ],
          },
          {
            label: $t('ui.dateRange.lastWeek'),
            value: [
              deploymentNow().subtract(1, 'week').startOf('week'),
              deploymentNow().subtract(1, 'week').endOf('week'),
            ],
          },
          {
            label: $t('ui.dateRange.thisMonth'),
            value: [
              deploymentNow().startOf('month'),
              deploymentNow().endOf('month'),
            ],
          },
          {
            label: $t('ui.dateRange.lastMonth'),
            value: [
              deploymentNow().subtract(1, 'month').startOf('month'),
              deploymentNow().subtract(1, 'month').endOf('month'),
            ],
          },
        ],
      },
    },
  ],
};

const gridOptions: VxeGridProps<InternalMessageRecipient> = {
  height: 'auto',
  stripe: true,

  exportConfig: {},
  pagerConfig: {},
  rowConfig: {
    isHover: true,
  },

  proxyConfig: {
    ajax: {
      query: async ({ page }, formValues) => {
        let startTime: any;
        let endTime: any;
        if (
          formValues.createdAt !== undefined &&
          formValues.createdAt.length === 2
        ) {
          startTime = dateInputToUTC(formValues.createdAt[0]);
          endTime = dateInputToUTC(formValues.createdAt[1]);
        }

        return await fetchListUserInbox(
          new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: {
              recipient_user_id: props.userId?.toString(),
              created_at__gte: startTime,
              created_at__lte: endTime,
            },
          }),
        );
      },
    },
  },

  columns: [
    { title: $t('page.internalMessage.title'), field: 'title' },
    {
      title: $t('page.internalMessage.status'),
      field: 'status',
      slots: { default: 'status' },
      width: 100,
    },
    {
      title: $t('page.internalMessage.readAt'),
      field: 'readAt',
      formatter: 'formatDateTime',
      width: 140,
    },
    {
      title: $t('ui.table.createdAt'),
      field: 'createdAt',
      formatter: 'formatDateTime',
      width: 140,
    },
  ],
};

const [Grid] = useVbenVxeGrid({ gridOptions, formOptions });
</script>

<template>
  <Page auto-content-height>
    <Grid>
      <template #status="{ row }">
        <a-tag :color="internalMessageRecipientStatusColor(row.status)">
          {{ internalMessageRecipientStatusLabel(row.status) }}
        </a-tag>
      </template>
      <template #platform="{ row }">
        <span> {{ row.osName }} {{ row.browserName }}</span>
      </template>
    </Grid>
  </Page>
</template>
