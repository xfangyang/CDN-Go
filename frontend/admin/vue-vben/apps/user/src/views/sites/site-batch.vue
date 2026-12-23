<script setup lang="ts">
// M6-02 批量添加: one site per line; results are listed per line.
// Keep this file the same in apps/admin and apps/user.
import { ref, watch } from 'vue';

import {
  Alert,
  Checkbox,
  Form,
  FormItem,
  Input,
  Modal,
  Select,
  Table,
  Tag,
  Textarea,
} from 'ant-design-vue';

import { $t } from '#/locales';

type Option = { label: string; value: string };
type BatchResult = {
  domains?: string[];
  line?: number;
  message?: string;
  reason?: string;
};
type BatchRequest = {
  continueOnError: boolean;
  groupId?: string;
  lines: string;
  userId?: string;
  userPackageId: string;
};

const props = defineProps<{
  admin?: boolean;
  groups: Option[];
  /** 管理端按账号名选归属用户；返回 undefined 时退回手填编号。 */
  ownerOptions?: (keyword?: string) => Promise<Option[] | undefined>;
  /** 管理端按套餐名选所属用户的套餐。 */
  packageOptions?: (userId: string) => Promise<Option[] | undefined>;
  packages?: Option[];
  submit: (request: BatchRequest) => Promise<{ results?: BatchResult[] }>;
}>();
const emit = defineEmits<{ done: [] }>();
const open = defineModel<boolean>('open', { required: true });

const form = ref({
  continueOnError: false,
  groupId: undefined as string | undefined,
  lines: '',
  userId: '',
  userPackageId: undefined as string | undefined,
});
const owners = ref<Option[]>();
const ownerPackages = ref<Option[]>();
const results = ref<BatchResult[]>([]);
const error = ref('');
const loading = ref(false);
const columns = [
  { dataIndex: 'line', title: $t('site.batchLine'), width: 80 },
  { dataIndex: 'domains', title: $t('site.domains') },
  { dataIndex: 'result', title: $t('site.batchResult') },
];

async function loadOwners(keyword = '') {
  owners.value = await props.ownerOptions?.(keyword);
}
async function chooseOwner(value: unknown) {
  const userId = String(value ?? '');
  form.value.userId = userId;
  // 换了归属用户后，原来选的套餐不再适用。 / Drop the previous owner's package.
  form.value.userPackageId = undefined;
  ownerPackages.value = undefined;
  const options = await props.packageOptions?.(userId);
  if (form.value.userId === userId) ownerPackages.value = options;
}
watch(
  open,
  (value) => {
    if (value && props.admin) void loadOwners();
  },
  { immediate: true },
);

async function runBatch() {
  error.value = '';
  loading.value = true;
  try {
    const response = await props.submit({
      continueOnError: form.value.continueOnError,
      groupId: form.value.groupId || undefined,
      lines: form.value.lines,
      userId: props.admin ? form.value.userId.trim() : undefined,
      userPackageId: (form.value.userPackageId ?? '').trim(),
    });
    results.value = response.results ?? [];
    emit('done');
  } catch (error_) {
    error.value =
      error_ instanceof Error ? error_.message : $t('site.saveFailed');
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <Modal
    v-model:open="open"
    :confirm-loading="loading"
    :ok-text="$t('site.batchSubmit')"
    :title="$t('site.batchCreate')"
    width="760px"
    @ok="runBatch"
  >
    <Form layout="vertical" data-testid="site-batch">
      <FormItem v-if="admin" :label="$t('site.userId')" required>
        <Select
          v-if="owners"
          :value="form.userId || undefined"
          :options="owners"
          :filter-option="false"
          show-search
          data-testid="site-batch-user"
          @search="loadOwners"
          @update:value="chooseOwner"
        />
        <Input
          v-else
          v-model:value="form.userId"
          data-testid="site-batch-user"
        />
      </FormItem>
      <FormItem :label="$t('site.package')" required>
        <Select
          v-if="packages || ownerPackages"
          v-model:value="form.userPackageId"
          :options="packages ?? ownerPackages"
          data-testid="site-batch-package"
        />
        <Input
          v-else
          v-model:value="form.userPackageId"
          data-testid="site-batch-package"
        />
      </FormItem>
      <FormItem v-if="groups.length > 0" :label="$t('site.group')">
        <Select v-model:value="form.groupId" :options="groups" allow-clear />
      </FormItem>
      <FormItem
        :extra="$t('site.batchHelp')"
        :label="$t('site.batchLines')"
        required
      >
        <Textarea
          v-model:value="form.lines"
          :auto-size="{ minRows: 5, maxRows: 14 }"
          data-testid="site-batch-lines"
        />
      </FormItem>
      <Checkbox
        v-model:checked="form.continueOnError"
        data-testid="site-batch-continue"
      >
        {{ $t('site.batchContinue') }}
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
      data-testid="site-batch-results"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.dataIndex === 'domains'">
          {{ (record.domains ?? []).join(', ') }}
        </template>
        <template v-else-if="column.dataIndex === 'result'">
          <Tag v-if="!record.reason" color="green">
            {{ $t('site.batchCreated') }}
          </Tag>
          <span v-else class="text-red-500">{{ record.message }}</span>
        </template>
      </template>
    </Table>
  </Modal>
</template>
