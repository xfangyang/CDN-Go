<script setup lang="ts">
// 解析检测: shows whether each domain's CNAME reaches the package CNAME.
// Read-only. Keep this file the same in apps/admin and apps/user. / §9.9
import { ref, watch } from 'vue';

import { Alert, Modal, Table, Tag } from 'ant-design-vue';

import { $t } from '#/locales';

export interface SiteDnsApi {
  checkDns: (id: string) => Promise<{
    checkedAt?: string;
    expected?: string;
    results?: { cname?: string; domain?: string; status?: string }[];
  }>;
}

const props = defineProps<{ api: SiteDnsApi; siteId: string }>();
const open = defineModel<boolean>('open', { required: true });
const loading = ref(false);
const error = ref('');
const result = ref<Awaited<ReturnType<SiteDnsApi['checkDns']>>>();
// 检测时间：接口返回 UTC 的 ISO 串（含纳秒），按本地时区显示。
function formatCheckedAt(value?: string) {
  if (!value) return '';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}
const colors: Record<string, string> = {
  SITE_DNS_STATUS_LOOKUP_FAILED: 'red',
  SITE_DNS_STATUS_NOT_READY: 'orange',
  SITE_DNS_STATUS_READY: 'green',
};

watch(open, async (value) => {
  if (!value || !props.siteId) return;
  error.value = '';
  result.value = undefined;
  loading.value = true;
  try {
    result.value = await props.api.checkDns(props.siteId);
  } catch (error_) {
    console.error(error_);
    error.value =
      error_ instanceof Error ? error_.message : $t('site.loadFailed');
  } finally {
    loading.value = false;
  }
});
</script>

<template>
  <Modal
    v-model:open="open"
    :footer="null"
    :title="$t('site.dnsCheck')"
    width="680px"
    data-testid="site-dns-check"
  >
    <Alert v-if="error" class="mb-4" type="error" :message="error" />
    <p v-if="result" class="mb-2">
      {{ $t('site.dnsExpected') }}: <code>{{ result.expected }}</code>
      <span class="ml-4 text-gray-500">
        {{ $t('site.dnsCheckedAt') }}: {{ formatCheckedAt(result.checkedAt) }}
      </span>
    </p>
    <Table
      row-key="domain"
      size="small"
      :loading="loading"
      :pagination="false"
      :data-source="result?.results ?? []"
      :columns="[
        { dataIndex: 'domain', title: $t('site.domains') },
        { dataIndex: 'status', title: $t('site.status') },
        { dataIndex: 'cname', title: 'CNAME' },
      ]"
    >
      <template #bodyCell="{ column, record }">
        <Tag
          v-if="column.dataIndex === 'status'"
          :color="colors[record.status] ?? 'default'"
        >
          {{ $t(`site.enum.${record.status}`) }}
        </Tag>
      </template>
    </Table>
  </Modal>
</template>
