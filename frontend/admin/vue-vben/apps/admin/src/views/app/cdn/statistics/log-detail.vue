<script setup lang="ts">
import { computed } from 'vue';

import { amountText, byteAmount, dateTimeText, regionName } from '#/api';
import { $t } from '#/locales';

const props = defineProps<{ entry?: any; timeZone: string }>();
const open = defineModel<boolean>('open', { required: true });

// 只列出这条记录里有值的字段。
const fields = [
  'time',
  'requestId',
  'clientIp',
  'region',
  'isp',
  'method',
  'scheme',
  'host',
  'serverPort',
  'uri',
  'httpVersion',
  'status',
  'bytesSent',
  'requestLength',
  'requestTime',
  'cacheStatus',
  'referer',
  'userAgent',
  'upstreamAddr',
  'upstreamStatus',
  'upstreamResponseTime',
  'tlsProtocol',
  'tlsCipher',
  'tlsFingerprint',
  'httpFingerprint',
  'blockedBy',
  'action',
  'module',
  'libraryId',
  'ruleId',
  'attackType',
  'location',
  'nodeName',
  'siteId',
  'userId',
] as const;

function text(name: string) {
  const entry = props.entry ?? {};
  if (name === 'time') return dateTimeText(entry.time, props.timeZone);
  if (name === 'region') {
    return [regionName(entry.country ?? ''), entry.province, entry.city]
      .filter(Boolean)
      .join(' ');
  }
  if (name === 'bytesSent' || name === 'requestLength') {
    return Number(entry[name] ?? 0) ? amountText(byteAmount(entry[name])) : '';
  }
  if (name === 'requestTime') {
    return entry.status ? `${Number(entry.requestTime ?? 0)} s` : '';
  }
  const value = entry[name];
  return value === undefined || value === 0 || value === '0'
    ? ''
    : String(value);
}

const rows = computed(() =>
  fields
    .map((name) => ({ name, value: text(name) }))
    .filter((row) => row.value !== ''),
);

const blocks = computed(() =>
  (['snippet', 'reqHeaders', 'respHeaders', 'reqBody'] as const)
    .map((name) => {
      let value = String(props.entry?.[name] ?? '');
      if (value && name.endsWith('Headers')) {
        try {
          value = JSON.stringify(JSON.parse(value), null, 2);
        } catch {
          // 节点截断过的内容不是完整 JSON，按原文显示。
        }
      }
      return { name, value };
    })
    .filter((block) => block.value),
);
</script>
<template>
  <a-drawer
    v-model:open="open"
    :title="$t('statistics.log.detail')"
    :width="640"
  >
    <a-descriptions :column="1" bordered size="small">
      <a-descriptions-item
        v-for="row in rows"
        :key="row.name"
        :label="$t(`statistics.log.field.${row.name}`)"
      >
        <span class="break-all">{{ row.value }}</span>
      </a-descriptions-item>
    </a-descriptions>
    <template v-for="block in blocks" :key="block.name">
      <div class="mb-1 mt-4 font-medium">
        {{ $t(`statistics.log.field.${block.name}`) }}
      </div>
      <pre
        class="bg-muted max-h-72 overflow-auto whitespace-pre-wrap break-all rounded p-3 text-xs"
        >{{ block.value }}</pre>
    </template>
    <div
      v-if="entry?.status && !entry.reqHeaders && !entry.respHeaders"
      class="text-muted-foreground mt-4 text-xs"
    >
      {{ $t('statistics.log.headersOff') }}
    </div>
  </a-drawer>
</template>
