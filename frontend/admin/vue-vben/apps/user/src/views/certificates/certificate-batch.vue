<script setup lang="ts">
// M6-06 批量申请: one certificate per line, domains separated by spaces.
// Each line is created on its own and the result is listed per line.
// Keep this file the same in apps/admin and apps/user.
import { ref } from 'vue';

import {
  Alert,
  Checkbox,
  Form,
  FormItem,
  Modal,
  Select,
  Table,
  Tag,
  Textarea,
} from 'ant-design-vue';

import EntitySelect from '#/components/entity-select.vue';
import { $t } from '#/locales';
import { fetchOwnerOptions } from '#/utils/owner-options';

import {
  certificateBatchMaxLines,
  parseCertificateBatchLines,
} from './certificate-batch-lines';

type Option = { label: string; value: string };
export type CertificateBatchItem = {
  autoRenew: boolean;
  dnsApiRef?: string;
  domains: string[];
  name: string;
  type: string;
  userId?: string;
};
type LineResult = { domains: string[]; line: number; message?: string };

const props = defineProps<{
  admin?: boolean;
  create: (item: CertificateBatchItem) => Promise<unknown>;
  dnsOptions: Option[];
}>();
const emit = defineEmits<{ done: [] }>();
const open = defineModel<boolean>('open', { required: true });

const maxLines = certificateBatchMaxLines;
const form = ref({
  autoRenew: true,
  dnsApiRef: undefined as string | undefined,
  lines: '',
  type: 'CERTIFICATE_TYPE_LETSENCRYPT',
  userId: '',
});
const typeOptions = [
  'CERTIFICATE_TYPE_LETSENCRYPT',
  'CERTIFICATE_TYPE_ZEROSSL',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));
const results = ref<LineResult[]>([]);
const error = ref('');
const loading = ref(false);
const columns = [
  { dataIndex: 'line', title: $t('site.batchLine'), width: 80 },
  { dataIndex: 'domains', title: $t('site.domains') },
  { dataIndex: 'result', title: $t('site.batchResult') },
];

async function runBatch() {
  error.value = '';
  results.value = [];
  const lines = parseCertificateBatchLines(form.value.lines);
  if (lines.length === 0 || lines.length > maxLines) {
    error.value = $t('site.certificateBatchLimit', [maxLines]);
    return;
  }
  if (props.admin && !form.value.userId.trim()) {
    error.value = $t('site.userIdRequired');
    return;
  }
  loading.value = true;
  try {
    for (const item of lines) {
      try {
        await props.create({
          autoRenew: form.value.autoRenew,
          dnsApiRef: form.value.dnsApiRef || undefined,
          domains: item.domains,
          name: item.domains[0] ?? '',
          type: form.value.type,
          userId: props.admin ? form.value.userId.trim() : undefined,
        });
        results.value.push(item);
      } catch (error_) {
        results.value.push({
          ...item,
          message:
            error_ instanceof Error ? error_.message : $t('site.saveFailed'),
        });
      }
    }
    emit('done');
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <Modal
    v-model:open="open"
    :confirm-loading="loading"
    :ok-text="$t('site.certificateBatchSubmit')"
    :title="$t('site.certificateBatch')"
    width="760px"
    @ok="runBatch"
  >
    <Form layout="vertical" data-testid="certificate-batch">
      <FormItem v-if="admin" :label="$t('site.userId')" required>
        <EntitySelect
          :load="fetchOwnerOptions"
          :value="form.userId"
          data-testid="certificate-batch-user"
          @update:value="form.userId = $event ?? ''"
        />
      </FormItem>
      <FormItem :label="$t('site.certificateType')">
        <Select v-model:value="form.type" :options="typeOptions" />
      </FormItem>
      <FormItem :label="$t('site.certificateDnsValidation')">
        <Select
          v-model:value="form.dnsApiRef"
          allow-clear
          :options="dnsOptions"
          :placeholder="$t('site.certificateHttpValidation')"
          data-testid="certificate-batch-dns"
        />
      </FormItem>
      <FormItem
        :extra="$t('site.certificateBatchHelp', [maxLines])"
        :label="$t('site.certificateBatchLines')"
        required
      >
        <Textarea
          v-model:value="form.lines"
          :auto-size="{ minRows: 5, maxRows: 14 }"
          data-testid="certificate-batch-lines"
        />
      </FormItem>
      <Checkbox v-model:checked="form.autoRenew">
        {{ $t('site.certificateAutoRenew') }}
      </Checkbox>
    </Form>
    <Alert v-if="error" class="mt-4" type="error" :message="error" />
    <Table
      v-if="results.length > 0"
      class="mt-4"
      row-key="line"
      size="small"
      :columns="columns"
      :data-source="results"
      :pagination="false"
      data-testid="certificate-batch-results"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.dataIndex === 'domains'">
          {{ (record.domains ?? []).join(' ') }}
        </template>
        <template v-else-if="column.dataIndex === 'result'">
          <Tag v-if="!record.message" color="green">
            {{ $t('site.certificateBatchCreated') }}
          </Tag>
          <span v-else class="text-red-500">{{ record.message }}</span>
        </template>
      </template>
    </Table>
  </Modal>
</template>
