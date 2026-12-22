<script setup lang="ts">
import { computed, h, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import DOMPurify from 'dompurify';

import {
  type CdnMessage,
  type CdnNotificationTask,
  fetchCdnMessage,
  fetchCdnNotificationTask,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueLabel } from '#/utils/value-label';

const record = ref<CdnMessage | CdnNotificationTask>();
const content = ref('');
const error = ref('');
let generation = 0;
const MessageContent = () =>
  h('article', {
    'data-testid': 'system-message-content',
    innerHTML: content.value,
  });
const detailFields = computed(() =>
  Object.entries(record.value || {}).filter(([key]) => key !== 'content'),
);
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(open) {
    if (open) void load();
    else generation++;
  },
});
const valueGroups: Record<string, string> = {
  channel: 'channel',
  messageType: 'messageType',
  status: 'status',
  type: 'messageType',
};
function display(key: string, value: unknown) {
  return valueGroups[key] ? valueLabel(valueGroups[key], value) : value;
}
async function load() {
  const version = ++generation;
  record.value = undefined;
  content.value = '';
  error.value = '';
  drawer.setState({ loading: true });
  try {
    const data = drawer.getData<{
      id: string;
      kind: 'message' | 'notification';
    }>();
    const result =
      data.kind === 'message'
        ? await fetchCdnMessage(data.id)
        : await fetchCdnNotificationTask(data.id);
    if (version !== generation) return;
    record.value = result;
    if ('content' in result)
      content.value = DOMPurify.sanitize(result.content || '');
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('system.failed');
  } finally {
    if (version === generation) drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer :title="$t('system.detail')">
    <a-alert v-if="error" type="error" :message="error">
      <template #action>
        <a-button @click="load">{{ $t('system.retry') }} </a-button>
      </template>
    </a-alert>
    <a-descriptions
      v-if="record"
      bordered
      :column="1"
      data-testid="system-record-detail"
    >
      <a-descriptions-item
        v-for="[key, value] in detailFields"
        :key="key"
        :label="$t(`system.fields.${key}`)"
      >
        {{
          value === undefined || value === null
            ? $t('system.unconfigured')
            : display(String(key), value)
        }}
      </a-descriptions-item>
    </a-descriptions>
    <MessageContent v-if="content" />
  </Drawer>
</template>
