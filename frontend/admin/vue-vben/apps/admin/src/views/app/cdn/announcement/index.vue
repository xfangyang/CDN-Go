<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { CdnAnnouncement } from '#/api';

import { h, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';

import { Modal } from 'ant-design-vue';
import DOMPurify from 'dompurify';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchCdnAnnouncement,
  fetchCdnAnnouncements,
  PaginationQuery,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import AnnouncementDrawer from './announcement-drawer.vue';

const error = ref('');
const gridOptions: VxeGridProps<CdnAnnouncement> = {
  height: 'auto',
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        try {
          return await fetchCdnAnnouncements(
            new PaginationQuery({
              paging: { page: page.currentPage, pageSize: page.pageSize },
              formValues: values,
              orderBy: ['sort', '-id'],
            }),
          );
        } catch (error_) {
          console.error(safeCdnRequestError(error_));
          error.value = $t('system.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('system.fields.id'), width: 100 },
    { field: 'title', title: $t('system.fields.title'), minWidth: 180 },
    {
      field: 'visible',
      title: $t('system.fields.visible'),
      slots: { default: 'visible' },
    },
    {
      field: 'popup',
      title: $t('system.fields.popup'),
      formatter: ({ cellValue }) =>
        $t(cellValue ? 'ui.button.yes' : 'ui.button.no'),
    },
    {
      field: 'style',
      title: $t('system.fields.style'),
      formatter: ({ cellValue }) =>
        cellValue ? $t(`system.styles.${cellValue}`) : '',
    },
    { field: 'sort', title: $t('system.fields.sort') },
    {
      field: 'updatedAt',
      title: $t('system.fields.updatedAt'),
      formatter: 'formatDateTime',
      width: 180,
    },
    {
      field: 'action',
      title: $t('system.actions'),
      slots: { default: 'action' },
      fixed: 'right',
      width: 160,
    },
  ],
};
const [Grid, grid] = useVbenVxeGrid({
  gridOptions,
  formOptions: {
    schema: [
      {
        fieldName: 'title',
        component: 'Input',
        label: $t('system.fields.title'),
      },
    ],
  },
});
const [Drawer, drawer] = useVbenDrawer({
  connectedComponent: AnnouncementDrawer,
  onOpenChange(open) {
    if (!open) void grid.reload();
  },
});
function edit(row?: CdnAnnouncement) {
  drawer.setData({ id: row?.id });
  drawer.open();
}
async function preview(row: CdnAnnouncement) {
  try {
    const current = await fetchCdnAnnouncement(row.id || '');
    Modal.info({
      title: current.title,
      content: h('article', {
        innerHTML: DOMPurify.sanitize(current.content || ''),
      }),
    });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('system.failed');
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="announcements-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('system.retry') }}
        </a-button>
      </template>
    </a-alert>
    <Grid
      :table-title="$t('system.announcements')"
      data-testid="announcements-grid"
    >
      <template #toolbar-tools>
        <a-button
          v-access:code="['cdn:announcement:manage']"
          type="primary"
          data-testid="announcement-create"
          @click="edit()"
        >
          {{ $t('system.createAnnouncement') }}
        </a-button>
      </template>
      <template #visible="{ row }">
        <a-tag>
          {{ row.visible ? $t('system.visible') : $t('system.hidden') }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button type="link" @click="preview(row)">
          {{ $t('system.detail') }}
        </a-button>
        <a-button
          v-access:code="['cdn:announcement:manage']"
          type="link"
          data-testid="announcement-edit"
          @click="edit(row)"
        >
          {{ $t('system.edit') }}
        </a-button>
      </template>
    </Grid>
    <Drawer />
  </Page>
</template>
