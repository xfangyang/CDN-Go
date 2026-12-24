<script setup lang="ts">
// M6-09 四层转发: list, single and batch add, batch modify, groups and
// default settings. Keep this file the same in apps/admin and apps/user.
import type {
  StreamApi,
  StreamBatchResult,
  StreamDefaultsInput,
  StreamInput,
  StreamOption,
  StreamRow,
} from './stream-form';

import { computed, onMounted, ref } from 'vue';

import {
  Alert,
  Button,
  Card,
  Checkbox,
  Empty,
  Form,
  FormItem,
  Input,
  InputNumber,
  Modal,
  Popconfirm,
  Select,
  Space,
  Switch,
  Table,
  Tag,
  Textarea,
} from 'ant-design-vue';

import EntitySelect from '#/components/entity-select.vue';
import { $t } from '#/locales';
import { fetchOwnerOptions, fetchPackageOptions } from '#/utils/owner-options';

import {
  formatStreamACL,
  formatStreamOrigins,
  parseStreamACL,
  parseStreamOrigins,
} from './stream-form';

const props = defineProps<{ admin?: boolean; api: StreamApi }>();

const pageSize = 20;
const page = ref(1);
const rows = ref<StreamRow[]>([]);
const total = ref(0);
const loading = ref(false);
const error = ref('');
const search = ref({ port: '', userId: '' });
const selected = ref<string[]>([]);
const packages = ref<StreamOption[]>([]);
const groups = ref<{ id?: string; name?: string; streamCount?: string }[]>([]);
const groupOptions = computed(() =>
  groups.value.map((g) => ({ label: g.name ?? '', value: g.id ?? '' })),
);
const balanceOptions = [
  {
    label: $t('stream.balanceRoundRobin'),
    value: 'STREAM_BALANCE_ROUND_ROBIN',
  },
  { label: $t('stream.balanceHash'), value: 'STREAM_BALANCE_HASH_CLIENT_IP' },
];

// Every caught error is logged with the original object, then shown.
function message(error_: unknown) {
  console.error(error_);
  if (error_ instanceof Error) {
    if (error_.message === 'STREAM_ORIGIN_FORMAT')
      return $t('stream.originFormat');
    if (error_.message === 'STREAM_ACL_FORMAT') return $t('stream.aclFormat');
    return error_.message;
  }
  return $t('stream.saveFailed');
}

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const port = Number(search.value.port.trim());
    const result = await props.api.list({
      page: page.value,
      pageSize,
      port: search.value.port.trim() && port > 0 ? port : undefined,
      userId: props.admin ? search.value.userId.trim() || undefined : undefined,
    });
    rows.value = result.items;
    total.value = result.total;
    selected.value = [];
  } catch (error_) {
    error.value = message(error_);
  } finally {
    loading.value = false;
  }
}
// 换了搜索条件要回到第一页。 / A new search starts at page one.
function query() {
  page.value = 1;
  return load();
}
function reset() {
  search.value = { port: '', userId: '' };
  return query();
}
async function loadGroups(userId?: string) {
  groups.value = await props.api.listGroups(userId);
}
async function run(action: () => Promise<unknown>) {
  error.value = '';
  try {
    await action();
  } catch (error_) {
    error.value = message(error_);
  }
  await load();
}
onMounted(async () => {
  await load();
  try {
    if (props.api.packages) packages.value = await props.api.packages();
    if (!props.admin) await loadGroups();
  } catch (error_) {
    error.value = message(error_);
  }
});

const enabled = (row: StreamRow) => row.status === 'STREAM_STATUS_ENABLED';
// The administrator lock is not the customer's to lift.
const locked = (row: StreamRow) =>
  !props.admin &&
  (row.disableReasons ?? []).includes('STREAM_DISABLE_REASON_ADMIN_LOCK');
const groupName = (id?: string) =>
  groups.value.find((g) => g.id === id)?.name ?? '';

const columns = computed(() => [
  ...(props.admin
    ? [{ dataIndex: 'userId', title: $t('stream.userId'), width: 90 }]
    : []),
  { dataIndex: 'listen', title: $t('stream.listen') },
  { dataIndex: 'origins', title: $t('stream.origins') },
  { dataIndex: 'balance', title: $t('stream.balance'), width: 140 },
  { dataIndex: 'cname', title: 'CNAME' },
  { dataIndex: 'status', title: $t('stream.status'), width: 160 },
  { dataIndex: 'action', title: $t('stream.actions'), width: 220 },
]);

// --- Add / edit
const editOpen = ref(false);
const saving = ref(false);
const editing = ref<StreamRow | undefined>();
const form = ref({
  acl: '',
  balance: 'STREAM_BALANCE_ROUND_ROBIN',
  connLimitPerIp: 0,
  groupId: undefined as string | undefined,
  listen: '',
  origins: '',
  originPort: undefined as number | undefined,
  proxyProtocol: false,
  remark: '',
  userId: '',
  userPackageId: undefined as string | undefined,
});
async function openEdit(row?: StreamRow) {
  editing.value = row;
  error.value = '';
  if (row) {
    form.value = {
      acl: formatStreamACL(row.aclIpRules),
      balance: row.balance ?? 'STREAM_BALANCE_ROUND_ROBIN',
      connLimitPerIp: row.connLimitPerIp ?? 0,
      groupId: row.groupId,
      listen: row.listen ?? '',
      origins: formatStreamOrigins(row.origins),
      originPort: undefined,
      proxyProtocol: row.proxyProtocol ?? false,
      remark: row.remark ?? '',
      userId: row.userId ?? '',
      userPackageId: row.userPackageId,
    };
    if (props.admin) await loadGroups(row.userId);
  } else {
    let defaults: StreamDefaultsInput | undefined;
    if (!props.admin) defaults = await props.api.getDefaults();
    form.value = {
      acl: '',
      balance: defaults?.balance ?? 'STREAM_BALANCE_ROUND_ROBIN',
      connLimitPerIp: 0,
      groupId: undefined,
      listen: '',
      origins: '',
      originPort: undefined,
      proxyProtocol: defaults?.proxyProtocol ?? false,
      remark: '',
      userId: '',
      userPackageId: packages.value[0]?.value,
    };
  }
  editOpen.value = true;
}
async function save() {
  saving.value = true;
  error.value = '';
  try {
    const data: StreamInput = {
      aclIpRules: parseStreamACL(form.value.acl),
      connLimitPerIp: form.value.connLimitPerIp || 0,
      groupId: form.value.groupId ?? '0',
      listen: form.value.listen.trim(),
      origins: parseStreamOrigins(form.value.origins, form.value.originPort),
      proxyProtocol: form.value.proxyProtocol,
      remark: form.value.remark,
    };
    const paths = [
      'listen',
      'origins',
      'balance',
      'proxyProtocol',
      'connLimitPerIp',
      'aclIpRules',
      'groupId',
      'remark',
    ];
    await (editing.value
      ? props.api.update(
          editing.value,
          { ...data, balance: form.value.balance },
          paths,
        )
      : props.api.create({
          ...data,
          balance: form.value.balance,
          groupId: form.value.groupId,
          userId: props.admin ? form.value.userId.trim() : undefined,
          userPackageId: (form.value.userPackageId ?? '').trim(),
        }));
    editOpen.value = false;
    await load();
  } catch (error_) {
    error.value = message(error_);
  } finally {
    saving.value = false;
  }
}

// --- Batch add
const batchOpen = ref(false);
const batch = ref({
  continueOnError: false,
  groupId: undefined as string | undefined,
  lines: '',
  userId: '',
  userPackageId: undefined as string | undefined,
});
const batchResults = ref<StreamBatchResult[]>([]);
function openBatch() {
  batchResults.value = [];
  batch.value.userPackageId ??= packages.value[0]?.value;
  batchOpen.value = true;
}
async function runBatch() {
  saving.value = true;
  error.value = '';
  try {
    const result = await props.api.batchCreate({
      continueOnError: batch.value.continueOnError,
      groupId: batch.value.groupId || undefined,
      lines: batch.value.lines,
      userId: props.admin ? batch.value.userId.trim() : undefined,
      userPackageId: (batch.value.userPackageId ?? '').trim(),
    });
    batchResults.value = result.results ?? [];
    await load();
  } catch (error_) {
    error.value = message(error_);
  } finally {
    saving.value = false;
  }
}

// --- Batch modify: only ticked fields change. / §9.15 批量修改
const modifyOpen = ref(false);
const modify = ref({
  acl: '',
  balance: 'STREAM_BALANCE_ROUND_ROBIN',
  connLimitPerIp: 0,
  fields: [] as string[],
  groupId: undefined as string | undefined,
  originPort: undefined as number | undefined,
  origins: '',
  proxyProtocol: false,
});
const modifyResults = ref<StreamBatchResult[]>([]);
const modifyFields = [
  { label: $t('stream.origins'), value: 'origins' },
  { label: $t('stream.balance'), value: 'balance' },
  { label: $t('stream.proxyProtocol'), value: 'proxyProtocol' },
  { label: $t('stream.connLimit'), value: 'connLimitPerIp' },
  { label: $t('stream.acl'), value: 'aclIpRules' },
  { label: $t('stream.group'), value: 'groupId' },
];
function openModify() {
  modifyResults.value = [];
  modify.value.fields = [];
  modifyOpen.value = true;
}
async function runModify() {
  saving.value = true;
  error.value = '';
  try {
    const has = (field: string) => modify.value.fields.includes(field);
    const data: StreamInput = {
      aclIpRules: has('aclIpRules')
        ? parseStreamACL(modify.value.acl)
        : undefined,
      balance: modify.value.balance,
      connLimitPerIp: modify.value.connLimitPerIp || 0,
      groupId: modify.value.groupId ?? '0',
      origins: has('origins')
        ? parseStreamOrigins(modify.value.origins, modify.value.originPort)
        : undefined,
      proxyProtocol: modify.value.proxyProtocol,
    };
    const targets = rows.value.filter((r) =>
      selected.value.includes(r.id ?? ''),
    );
    const result = await props.api.batchUpdate(
      targets,
      data,
      modify.value.fields,
    );
    modifyResults.value = (result.results ?? []).filter((r) => r.reason);
    if (modifyResults.value.length === 0) modifyOpen.value = false;
    await load();
  } catch (error_) {
    error.value = message(error_);
  } finally {
    saving.value = false;
  }
}

// 管理端按所选用户列出套餐；换了用户，原来选的套餐和分组作废。
const formPackages = (keyword: string) =>
  fetchPackageOptions(form.value.userId.trim(), keyword);
const batchPackages = (keyword: string) =>
  fetchPackageOptions(batch.value.userId.trim(), keyword);
async function chooseFormOwner() {
  form.value.userPackageId = undefined;
  form.value.groupId = undefined;
  await loadGroups(form.value.userId.trim() || undefined);
}
// --- Groups
const groupsOpen = ref(false);
const groupForm = ref({ name: '', userId: '' });
const renaming = ref<Record<string, string>>({});
async function openGroups() {
  groupsOpen.value = true;
  await runGroups();
}
async function runGroups(action?: () => Promise<unknown>) {
  error.value = '';
  try {
    if (action) await action();
    await loadGroups(
      props.admin ? groupForm.value.userId.trim() || undefined : undefined,
    );
  } catch (error_) {
    error.value = message(error_);
  }
}

// --- Defaults
const defaultsOpen = ref(false);
const defaults = ref<StreamDefaultsInput>({
  balance: 'STREAM_BALANCE_ROUND_ROBIN',
  protocol: 'STREAM_PROTOCOL_TCP',
  proxyProtocol: false,
  userId: '',
});
async function openDefaults() {
  defaultsOpen.value = true;
  if (!props.admin) await loadDefaults();
}
async function loadDefaults() {
  error.value = '';
  try {
    defaults.value = {
      ...(await props.api.getDefaults(
        defaults.value.userId?.trim() || undefined,
      )),
      userId: defaults.value.userId,
    };
  } catch (error_) {
    error.value = message(error_);
  }
}
async function saveDefaults() {
  error.value = '';
  try {
    await props.api.updateDefaults({
      ...defaults.value,
      userId: props.admin ? defaults.value.userId?.trim() : undefined,
    });
    defaultsOpen.value = false;
  } catch (error_) {
    error.value = message(error_);
  }
}
</script>

<template>
  <!-- 管理端与其他列表页一致：上面搜索区，下面带标题的表格卡片。 -->
  <Card v-if="admin" class="mb-4" data-testid="stream-search">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <Space :size="24" wrap>
        <Space>
          <span>{{ $t('stream.userId') }}</span>
          <EntitySelect
            :load="fetchOwnerOptions"
            :value="search.userId"
            style="width: 220px"
            @update:value="search.userId = $event ?? ''"
          />
        </Space>
        <Space>
          <span>{{ $t('stream.listen') }}</span>
          <Input
            v-model:value="search.port"
            :placeholder="$t('stream.searchPort')"
            allow-clear
            data-testid="stream-search-port"
            style="width: 200px"
            @press-enter="query()"
          />
        </Space>
      </Space>
      <Space>
        <Button @click="reset()">{{ $t('stream.reset') }}</Button>
        <Button type="primary" :loading="loading" @click="query()">
          {{ $t('stream.query') }}
        </Button>
      </Space>
    </div>
  </Card>
  <Card :title="admin ? $t('stream.title') : undefined" data-testid="streams">
    <Space class="mb-4" wrap>
      <Button type="primary" data-testid="stream-create" @click="openEdit()">
        {{ $t('stream.create') }}
      </Button>
      <Button data-testid="stream-batch" @click="openBatch()">
        {{ $t('stream.batchCreate') }}
      </Button>
      <Button
        :disabled="selected.length === 0"
        data-testid="stream-modify"
        @click="openModify()"
      >
        {{ $t('stream.batchModify') }}
      </Button>
      <Button data-testid="stream-groups" @click="openGroups()">
        {{ $t('stream.groups') }}
      </Button>
      <Button data-testid="stream-defaults" @click="openDefaults()">
        {{ $t('stream.defaults') }}
      </Button>
      <template v-if="!admin">
        <Input
          v-model:value="search.port"
          :placeholder="$t('stream.searchPort')"
          data-testid="stream-search-port"
          style="width: 160px"
          @press-enter="query()"
        />
        <Button :loading="loading" @click="query()">
          {{ $t('stream.search') }}
        </Button>
      </template>
    </Space>
    <Alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="stream-error"
    />
    <Table
      row-key="id"
      :columns="columns"
      :data-source="rows"
      :loading="loading"
      :pagination="{
        current: page,
        pageSize,
        total,
        onChange: (value: number) => {
          page = value;
          load();
        },
      }"
      :row-selection="{
        selectedRowKeys: selected,
        onChange: (keys: unknown[]) => (selected = keys as string[]),
      }"
      :scroll="rows.length > 0 ? { x: 900 } : undefined"
    >
      <template #emptyText>
        <Empty :description="$t('stream.empty')" />
      </template>
      <template #bodyCell="{ column, record }">
        <code v-if="column.dataIndex === 'listen'">{{ record.listen }}</code>
        <template v-else-if="column.dataIndex === 'origins'">
          <div v-for="o in record.origins ?? []" :key="`${o.ip}:${o.port}`">
            {{ o.ip }}:{{ o.port }}{{ o.weight > 1 ? ` ×${o.weight}` : '' }}
          </div>
          <Tag v-if="record.groupId && groupName(record.groupId)">
            {{ groupName(record.groupId) }}
          </Tag>
        </template>
        <template v-else-if="column.dataIndex === 'balance'">
          {{ $t(`stream.enum.${record.balance}`) }}
          <Tag v-if="record.proxyProtocol">PROXY</Tag>
        </template>
        <code v-else-if="column.dataIndex === 'cname'" class="break-all">
          {{ record.cname }}
        </code>
        <template v-else-if="column.dataIndex === 'status'">
          <Tag :color="enabled(record) ? 'green' : 'default'">
            {{ $t(`stream.enum.${record.status}`) }}
          </Tag>
          <Tag v-for="reason in record.disableReasons ?? []" :key="reason">
            {{ $t(`stream.enum.${reason}`) }}
          </Tag>
        </template>
        <Space v-else-if="column.dataIndex === 'action'">
          <Button
            type="link"
            :data-testid="`stream-edit-${record.id}`"
            @click="openEdit(record)"
          >
            {{ $t('stream.edit') }}
          </Button>
          <Button
            type="link"
            :disabled="locked(record)"
            @click="run(() => api.setEnabled(record, !enabled(record)))"
          >
            {{ $t(enabled(record) ? 'stream.disable' : 'stream.enable') }}
          </Button>
          <Popconfirm
            :title="$t('stream.confirmDelete')"
            @confirm="run(() => api.remove(record))"
          >
            <Button type="link" danger>{{ $t('stream.delete') }}</Button>
          </Popconfirm>
        </Space>
      </template>
    </Table>

    <Modal
      v-model:open="editOpen"
      :confirm-loading="saving"
      :title="$t(editing ? 'stream.editTitle' : 'stream.create')"
      width="640px"
      @ok="save"
    >
      <Form layout="vertical" data-testid="stream-form">
        <FormItem
          v-if="admin && !editing"
          :label="$t('stream.userId')"
          required
        >
          <EntitySelect
            :load="fetchOwnerOptions"
            :value="form.userId"
            data-testid="stream-form-user"
            @change="chooseFormOwner"
            @update:value="form.userId = $event ?? ''"
          />
        </FormItem>
        <FormItem v-if="!editing" :label="$t('stream.package')" required>
          <Select
            v-if="api.packages"
            v-model:value="form.userPackageId"
            :options="packages"
            data-testid="stream-form-package"
          />
          <EntitySelect
            v-else
            :load="formPackages"
            :scope="form.userId"
            :value="form.userPackageId"
            data-testid="stream-form-package"
            @update:value="form.userPackageId = $event"
          />
        </FormItem>
        <FormItem
          :extra="$t('stream.listenHelp')"
          :label="$t('stream.listen')"
          required
        >
          <Input v-model:value="form.listen" data-testid="stream-form-listen" />
        </FormItem>
        <FormItem
          :extra="$t('stream.originsHelp')"
          :label="$t('stream.origins')"
          required
        >
          <Textarea
            v-model:value="form.origins"
            :auto-size="{ minRows: 2, maxRows: 8 }"
            data-testid="stream-form-origins"
          />
        </FormItem>
        <FormItem :label="$t('stream.originPort')">
          <InputNumber
            v-model:value="form.originPort"
            :max="65535"
            :min="1"
            data-testid="stream-form-origin-port"
          />
        </FormItem>
        <FormItem :label="$t('stream.balance')">
          <Select v-model:value="form.balance" :options="balanceOptions" />
        </FormItem>
        <FormItem
          :extra="$t('stream.proxyProtocolHelp')"
          :label="$t('stream.proxyProtocol')"
        >
          <Switch v-model:checked="form.proxyProtocol" />
        </FormItem>
        <FormItem
          :extra="$t('stream.connLimitHelp')"
          :label="$t('stream.connLimit')"
        >
          <InputNumber v-model:value="form.connLimitPerIp" :min="0" />
        </FormItem>
        <FormItem :extra="$t('stream.aclHelp')" :label="$t('stream.acl')">
          <Textarea
            v-model:value="form.acl"
            :auto-size="{ minRows: 2, maxRows: 8 }"
          />
        </FormItem>
        <FormItem v-if="groupOptions.length > 0" :label="$t('stream.group')">
          <Select
            v-model:value="form.groupId"
            :options="groupOptions"
            allow-clear
          />
        </FormItem>
        <FormItem :label="$t('stream.remark')">
          <Input v-model:value="form.remark" :maxlength="255" />
        </FormItem>
      </Form>
      <Alert v-if="error" type="error" :message="error" />
    </Modal>

    <Modal
      v-model:open="batchOpen"
      :confirm-loading="saving"
      :ok-text="$t('stream.batchSubmit')"
      :title="$t('stream.batchCreate')"
      width="760px"
      @ok="runBatch"
    >
      <Form layout="vertical" data-testid="stream-batch-form">
        <FormItem v-if="admin" :label="$t('stream.userId')" required>
          <EntitySelect
            :load="fetchOwnerOptions"
            :value="batch.userId"
            @change="batch.userPackageId = undefined"
            @update:value="batch.userId = $event ?? ''"
          />
        </FormItem>
        <FormItem :label="$t('stream.package')" required>
          <Select
            v-if="api.packages"
            v-model:value="batch.userPackageId"
            :options="packages"
          />
          <EntitySelect
            v-else
            :load="batchPackages"
            :scope="batch.userId"
            :value="batch.userPackageId"
            @update:value="batch.userPackageId = $event"
          />
        </FormItem>
        <FormItem v-if="groupOptions.length > 0" :label="$t('stream.group')">
          <Select
            v-model:value="batch.groupId"
            :options="groupOptions"
            allow-clear
          />
        </FormItem>
        <FormItem
          :extra="$t('stream.batchHelp')"
          :label="$t('stream.batchLines')"
          required
        >
          <Textarea
            v-model:value="batch.lines"
            :auto-size="{ minRows: 5, maxRows: 14 }"
            data-testid="stream-batch-lines"
          />
        </FormItem>
        <Checkbox v-model:checked="batch.continueOnError">
          {{ $t('stream.batchContinue') }}
        </Checkbox>
      </Form>
      <Alert v-if="error" class="mt-4" type="error" :message="error" />
      <Table
        v-if="batchResults.length > 0"
        class="mt-4"
        row-key="line"
        size="small"
        :columns="[
          { dataIndex: 'line', title: $t('stream.batchLine'), width: 80 },
          { dataIndex: 'listen', title: $t('stream.listen') },
          { dataIndex: 'result', title: $t('stream.batchResult') },
        ]"
        :data-source="batchResults"
        :pagination="false"
        data-testid="stream-batch-results"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.dataIndex === 'result'">
            <Tag v-if="!record.reason" color="green">
              {{ $t('stream.batchCreated') }}
            </Tag>
            <span v-else class="text-red-500">{{ record.message }}</span>
          </template>
        </template>
      </Table>
    </Modal>

    <Modal
      v-model:open="modifyOpen"
      :confirm-loading="saving"
      :ok-button-props="{ disabled: modify.fields.length === 0 }"
      :title="`${$t('stream.batchModify')} (${selected.length})`"
      width="640px"
      @ok="runModify"
    >
      <Form layout="vertical" data-testid="stream-modify-form">
        <FormItem :label="$t('stream.modifyFields')">
          <Checkbox.Group
            v-model:value="modify.fields"
            :options="modifyFields"
          />
        </FormItem>
        <template v-if="modify.fields.includes('origins')">
          <FormItem
            :extra="$t('stream.originsHelp')"
            :label="$t('stream.origins')"
          >
            <Textarea
              v-model:value="modify.origins"
              :auto-size="{ minRows: 2 }"
            />
          </FormItem>
          <FormItem :label="$t('stream.originPort')">
            <InputNumber
              v-model:value="modify.originPort"
              :max="65535"
              :min="1"
            />
          </FormItem>
        </template>
        <FormItem
          v-if="modify.fields.includes('balance')"
          :label="$t('stream.balance')"
        >
          <Select v-model:value="modify.balance" :options="balanceOptions" />
        </FormItem>
        <FormItem
          v-if="modify.fields.includes('proxyProtocol')"
          :label="$t('stream.proxyProtocol')"
        >
          <Switch v-model:checked="modify.proxyProtocol" />
        </FormItem>
        <FormItem
          v-if="modify.fields.includes('connLimitPerIp')"
          :label="$t('stream.connLimit')"
        >
          <InputNumber v-model:value="modify.connLimitPerIp" :min="0" />
        </FormItem>
        <FormItem
          v-if="modify.fields.includes('aclIpRules')"
          :extra="$t('stream.aclHelp')"
          :label="$t('stream.acl')"
        >
          <Textarea v-model:value="modify.acl" :auto-size="{ minRows: 2 }" />
        </FormItem>
        <FormItem
          v-if="modify.fields.includes('groupId')"
          :label="$t('stream.group')"
        >
          <Select
            v-model:value="modify.groupId"
            :options="groupOptions"
            allow-clear
          />
        </FormItem>
      </Form>
      <Alert v-if="error" type="error" :message="error" />
      <Alert
        v-for="r in modifyResults"
        :key="r.id"
        class="mt-2"
        type="warning"
        :message="`#${r.id}: ${r.message}`"
      />
    </Modal>

    <Modal
      v-model:open="groupsOpen"
      :footer="null"
      :title="$t('stream.groups')"
      width="640px"
    >
      <div class="mb-4 flex gap-2" data-testid="stream-groups-form">
        <EntitySelect
          v-if="admin"
          :load="fetchOwnerOptions"
          :placeholder="$t('stream.userId')"
          :value="groupForm.userId"
          style="width: 200px"
          @change="runGroups()"
          @update:value="groupForm.userId = $event ?? ''"
        />
        <Input
          v-model:value="groupForm.name"
          :maxlength="64"
          :placeholder="$t('stream.groupName')"
        />
        <Button
          type="primary"
          @click="
            runGroups(async () => {
              await api.createGroup(
                groupForm.name,
                admin ? groupForm.userId.trim() : undefined,
              );
              groupForm.name = '';
            })
          "
        >
          {{ $t('stream.groupCreate') }}
        </Button>
      </div>
      <Alert v-if="error" class="mb-4" type="error" :message="error" />
      <Table
        row-key="id"
        size="small"
        :columns="[
          { dataIndex: 'name', title: $t('stream.groupName') },
          {
            dataIndex: 'streamCount',
            title: $t('stream.streamCount'),
            width: 100,
          },
          { dataIndex: 'action', title: $t('stream.actions'), width: 180 },
        ]"
        :data-source="groups"
        :pagination="false"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.dataIndex === 'name'">
            <Input
              v-if="renaming[record.id] !== undefined"
              v-model:value="renaming[record.id]"
              :maxlength="64"
            />
            <span v-else>{{ record.name }}</span>
          </template>
          <template v-else-if="column.dataIndex === 'action'">
            <Button
              v-if="renaming[record.id] !== undefined"
              type="link"
              @click="
                runGroups(async () => {
                  await api.renameGroup(record.id, renaming[record.id] ?? '');
                  delete renaming[record.id];
                })
              "
            >
              {{ $t('stream.save') }}
            </Button>
            <Button
              v-else
              type="link"
              @click="renaming[record.id] = record.name ?? ''"
            >
              {{ $t('stream.edit') }}
            </Button>
            <Popconfirm
              :title="$t('stream.confirmDeleteGroup')"
              @confirm="runGroups(() => api.removeGroup(record.id))"
            >
              <Button danger type="link">{{ $t('stream.delete') }}</Button>
            </Popconfirm>
          </template>
        </template>
      </Table>
    </Modal>

    <Modal
      v-model:open="defaultsOpen"
      :title="$t('stream.defaults')"
      @ok="saveDefaults"
    >
      <Form layout="vertical" data-testid="stream-defaults-form">
        <FormItem v-if="admin" :label="$t('stream.userId')" required>
          <EntitySelect
            :load="fetchOwnerOptions"
            :value="defaults.userId"
            @change="loadDefaults()"
            @update:value="defaults.userId = $event ?? ''"
          />
        </FormItem>
        <FormItem
          :extra="$t('stream.protocolHelp')"
          :label="$t('stream.protocol')"
        >
          <Select
            v-model:value="defaults.protocol"
            :options="[
              { label: 'TCP', value: 'STREAM_PROTOCOL_TCP' },
              { label: 'UDP', value: 'STREAM_PROTOCOL_UDP' },
            ]"
          />
        </FormItem>
        <FormItem :label="$t('stream.balance')">
          <Select v-model:value="defaults.balance" :options="balanceOptions" />
        </FormItem>
        <FormItem :label="$t('stream.proxyProtocol')">
          <Switch v-model:checked="defaults.proxyProtocol" />
        </FormItem>
      </Form>
      <Alert v-if="error" type="error" :message="error" />
    </Modal>
  </Card>
</template>
