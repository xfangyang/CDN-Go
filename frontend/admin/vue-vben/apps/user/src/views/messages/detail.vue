<script setup lang="ts">
import { computed, h, ref } from 'vue';
import { useRoute } from 'vue-router';

import { Page } from '@vben/common-ui';

import DOMPurify from 'dompurify';

import { useMarkUserMessage, useUserMessage } from '#/api';
import { $t } from '#/locales';

const route = useRoute();
const query = useUserMessage(String(route.params.id));
const mark = useMarkUserMessage();
const error = ref('');
const content = computed(() =>
  DOMPurify.sanitize(query.data.value?.content || ''),
);
const MessageContent = () =>
  h('article', {
    'data-testid': 'user-message-body',
    innerHTML: content.value,
  });
async function read() {
  error.value = '';
  try {
    await mark.mutateAsync(String(route.params.id));
    await query.refetch();
  } catch (error_) {
    console.error(error_);
    error.value = $t('system.failed');
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-card
      :title="query.data.value?.title || $t('system.detail')"
      data-testid="user-message-detail"
    >
      <a-alert
        v-if="query.isPending.value"
        type="info"
        :message="$t('system.loading')"
      />
      <a-alert
        v-else-if="query.isError.value"
        type="error"
        :message="$t('system.failed')"
        data-testid="message-detail-error"
      >
        <template #action>
          <a-button @click="query.refetch()">
            {{ $t('system.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-alert v-if="error" type="error" :message="error" />
      <template v-if="query.data.value">
        <MessageContent />
        <a-tag data-testid="message-read-status">
          {{
            query.data.value.readAt ? $t('system.read') : $t('system.unread')
          }}
        </a-tag>
        <a-button
          :disabled="!!query.data.value.readAt"
          :loading="mark.isPending.value"
          data-testid="message-mark-read"
          @click="read"
        >
          {{ $t('system.markRead') }}
        </a-button>
      </template>
      <router-link to="/messages">
        {{ $t('system.messages') }}
      </router-link>
    </a-card>
  </Page>
</template>
