<script setup lang="ts">
import type { VxeGridProps } from '#/adapter/vxe-table';
import type { UserAnnouncement, UserMessage } from '#/api';

import { h, onBeforeUnmount, ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page } from '@vben/common-ui';

import { Modal } from 'ant-design-vue';
import DOMPurify from 'dompurify';

import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  fetchUserAnnouncements,
  fetchUserMessages,
  PaginationQuery,
  useMarkAllUserMessages,
} from '#/api';
import { $t } from '#/locales';
import { useUserAuth } from '#/stores/auth';

const props = defineProps<{ kind: 'announcements' | 'messages' }>();
const error = ref('');
const success = ref('');
const router = useRouter();
const auth = useUserAuth();
const markAll = useMarkAllUserMessages();
const seen = new Set<string>();
let active = true;
onBeforeUnmount(() => {
  active = false;
});
function announcement(row: UserAnnouncement) {
  const content = [
    h('article', {
      'data-testid': 'announcement-body',
      innerHTML: DOMPurify.sanitize(row.content || ''),
    }),
  ];
  if (row.link) {
    try {
      const url = new URL(row.link, window.location.origin);
      if (
        (url.protocol === 'https:' ||
          (row.link.startsWith('/') && !row.link.startsWith('//'))) &&
        !url.username &&
        !url.password &&
        !/[\\\r\n]/.test(row.link)
      )
        content.push(
          h(
            'a',
            { href: row.link, 'data-testid': 'announcement-link' },
            $t('system.fields.link'),
          ),
        );
    } catch {
      /* Invalid stored links are never navigable. */
    }
  }
  Modal.info({
    title: row.title,
    content: h('div', content),
    okText: $t('system.close'),
  });
}
const gridOptions: VxeGridProps<UserAnnouncement | UserMessage> = {
  height: 'auto',
  pagerConfig: {},
  toolbarConfig: { refresh: true },
  proxyConfig: {
    ajax: {
      query: async ({ page }, values) => {
        error.value = '';
        const version = auth.sessionVersion;
        try {
          const query = new PaginationQuery({
            paging: { page: page.currentPage, pageSize: page.pageSize },
            formValues: values,
            orderBy: props.kind === 'announcements' ? ['sort', '-id'] : ['-id'],
          });
          const result = await (props.kind === 'announcements'
            ? fetchUserAnnouncements(query)
            : fetchUserMessages(query));
          if (!active || version !== auth.sessionVersion)
            throw new Error('SESSION_CHANGED');
          if (props.kind === 'announcements') {
            const first = ((result.items as UserAnnouncement[]) || []).find(
              (row) => row.popup && !seen.has(row.id || ''),
            );
            if (first) {
              seen.add(first.id || '');
              announcement(first);
            }
          }
          return result;
        } catch (error_) {
          console.error(
            error_ instanceof Error
              ? new Error(error_.message)
              : new Error('LIST_FAILED'),
          );
          error.value = $t('system.failed');
          throw error_;
        }
      },
    },
  },
  columns: [
    { field: 'id', title: $t('system.fields.id'), width: 100 },
    { field: 'title', title: $t('system.fields.title'), minWidth: 200 },
    ...(props.kind === 'messages'
      ? [
          {
            field: 'readAt',
            title: $t('system.fields.readAt'),
            slots: { default: 'read' },
          },
        ]
      : [{ field: 'style', title: $t('system.fields.style') }]),
    {
      field: 'createdAt',
      title: $t('system.fields.createdAt'),
      formatter: 'formatDateTime',
      width: 180,
    },
    {
      field: 'action',
      title: $t('system.actions'),
      slots: { default: 'action' },
      width: 100,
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
async function allRead() {
  error.value = '';
  try {
    await markAll.mutateAsync();
    await grid.reload();
    success.value = $t('system.saved');
  } catch (error_) {
    console.error(error_);
    error.value = $t('system.failed');
  }
}
function open(row: UserAnnouncement | UserMessage) {
  if (props.kind === 'announcements') announcement(row as UserAnnouncement);
  else void router.push(`/messages/${row.id}`);
}
</script>
<template>
  <Page auto-content-height>
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="user-list-error"
    >
      <template #action>
        <a-button @click="grid.reload()">
          {{ $t('system.retry') }}
        </a-button>
      </template>
    </a-alert>
    <a-alert v-if="success" type="success" :message="success" />
    <Grid :table-title="$t(`system.${kind}`)" :data-testid="`user-${kind}`">
      <template #toolbar-tools>
        <a-popconfirm
          v-if="kind === 'messages'"
          :title="$t('system.confirmAllRead')"
          @confirm="allRead"
        >
          <a-button
            :loading="markAll.isPending.value"
            data-testid="messages-read-all"
          >
            {{ $t('system.allRead') }}
          </a-button>
        </a-popconfirm>
      </template>
      <template #read="{ row }">
        <a-tag>
          {{ row.readAt ? $t('system.read') : $t('system.unread') }}
        </a-tag>
      </template>
      <template #action="{ row }">
        <a-button type="link" data-testid="user-record-open" @click="open(row)">
          {{ $t('system.detail') }}
        </a-button>
      </template>
    </Grid>
  </Page>
</template>
