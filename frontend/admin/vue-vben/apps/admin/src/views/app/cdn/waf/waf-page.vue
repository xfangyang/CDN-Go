<script setup lang="ts">
// M7-09 WAF 规则库: manual rules (up to 50 per library) or a subscription the
// master fetches, plus the preset library the release ships. Keep this file the
// same in apps/admin and apps/user. The admin portal changes global libraries
// and subscribes; a customer changes their own and only reads the global ones.
// / R-WAF-01, R-WAF-03
import type { WafApi, WafCondition, WafRow, WafRuleRow } from './waf-form';

import { computed, onMounted, ref } from 'vue';

import {
  Alert,
  Button,
  Checkbox,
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

import { $t } from '#/locales';

import {
  changeField,
  changeOp,
  cloneRow,
  editable,
  emptyCondition,
  emptyRule,
  emptyWaf,
  hasLength,
  isListOp,
  isSubscribed,
  moveItem,
  needsKey,
  needsLocation,
  needsValues,
  opsFor,
  setTransforms,
  textToValues,
  valuesToText,
  WAF_ACTIONS,
  WAF_FIELDS,
  WAF_STATUSES,
  WAF_TRANSFORMS,
  wafProblem,
} from './waf-form';

const props = defineProps<{ admin?: boolean; api: WafApi }>();

const error = ref('');
const loading = ref(false);
const items = ref<WafRow[]>([]);
const limits = ref({ libraries: 0, manualRules: 0, subscriptionRules: 0 });
const busy = ref('');

// Every caught error is logged with the original object, then shown.
function message(error_: unknown) {
  console.error(error_);
  return error_ instanceof Error && error_.message
    ? error_.message
    : $t('waf.saveFailed');
}

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const list = await props.api.list();
    items.value = list.items;
    limits.value = {
      libraries: Number(list.limit),
      manualRules: Number(list.manualRuleLimit),
      subscriptionRules: Number(list.subscriptionRuleLimit),
    };
  } catch (error_) {
    error.value = message(error_);
  } finally {
    loading.value = false;
  }
}
onMounted(load);

const asWaf = (row: unknown) => row as WafRow;
const asRule = (row: unknown) => row as WafRuleRow;
const canSync = (row: WafRow) =>
  !!props.admin && !!props.api.sync && isSubscribed(row) && !row.builtin;

const fieldOptions = WAF_FIELDS.map((f) => ({
  label: $t(`waf.field.${f.field}`),
  value: f.field,
}));
const kindOf = (field: string) =>
  WAF_FIELDS.find((f) => f.field === field)?.kind ?? 'text';
const actionOptions = WAF_ACTIONS.map((a) => ({
  label: $t(`waf.action.${a}`),
  value: a,
}));
const statusOptions = WAF_STATUSES.map((s) => ({
  label: $t(`waf.status.${s}`),
  value: s,
}));
const transformOptions = WAF_TRANSFORMS.map((t) => ({
  label: $t(`waf.transform.${t}`),
  value: t,
}));
const opOptions = (c: WafCondition) =>
  opsFor(c).map((o) => ({ label: $t(`waf.op.${o}`), value: o }));

function formatTime(value: string) {
  if (!value) return $t('waf.never');
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}

async function remove(id: string) {
  error.value = '';
  try {
    await props.api.delete(id);
  } catch (error_) {
    error.value = message(error_);
  }
  await load();
}

async function syncNow(row: WafRow) {
  error.value = '';
  busy.value = row.id;
  try {
    await props.api.sync?.(row.id);
  } catch (error_) {
    error.value = message(error_);
  } finally {
    busy.value = '';
  }
  await load();
}

// ---- viewer: the rules of a library, read only ----
const viewing = ref<null | WafRow>(null);
async function view(row: WafRow) {
  error.value = '';
  try {
    viewing.value = await props.api.get(row.id);
  } catch (error_) {
    error.value = message(error_);
  }
}
const viewColumns = computed(() => [
  { dataIndex: 'name', key: 'name', title: $t('waf.ruleName') },
  { key: 'action', title: $t('waf.ruleAction') },
  { key: 'enable', title: $t('waf.enabled') },
  { key: 'summary', title: $t('waf.conditions') },
]);
function summary(rule: { groups: WafCondition[][] }) {
  return rule.groups
    .map((g) =>
      g
        .map((c) =>
          `${$t(`waf.field.${c.field}`)}${c.key ? `[${c.key}]` : ''} ${$t(`waf.op.${c.op}`)} ${c.values.join(' | ')}`.trim(),
        )
        .join(' & '),
    )
    .join('  /  ');
}

// ---- editor ----
const form = ref<null | WafRow>(null);
const formError = ref('');
const saving = ref(false);

async function edit(row?: WafRow) {
  formError.value = '';
  if (!row) {
    form.value = emptyWaf();
    return;
  }
  try {
    form.value = cloneRow(await props.api.get(row.id));
  } catch (error_) {
    error.value = message(error_);
  }
}
async function save() {
  const current = form.value;
  if (!current) return;
  const problem = wafProblem(current, {
    manualRules: limits.value.manualRules,
  });
  if (problem) {
    formError.value = $t(`waf.problem.${problem}`);
    return;
  }
  saving.value = true;
  try {
    await (current.id
      ? props.api.update(current.id, current)
      : props.api.create(current));
    form.value = null;
    await load();
  } catch (error_) {
    formError.value = message(error_);
  } finally {
    saving.value = false;
  }
}

function setField(
  rule: { groups: WafCondition[][] },
  gi: number,
  i: number,
  field: string,
) {
  const group = rule.groups[gi];
  if (group) group[i] = changeField(group[i] as WafCondition, field);
}
function setOp(
  rule: { groups: WafCondition[][] },
  gi: number,
  i: number,
  op: string,
) {
  const group = rule.groups[gi];
  if (group) group[i] = changeOp(group[i] as WafCondition, op);
}
function setTransform(
  rule: { groups: WafCondition[][] },
  gi: number,
  i: number,
  names: string[],
  length: boolean,
) {
  const group = rule.groups[gi];
  if (group) group[i] = setTransforms(group[i] as WafCondition, names, length);
}
const activeTransforms = (c: WafCondition) =>
  c.transform.filter((t) => t !== 'length');

const columns = computed(() => [
  { dataIndex: 'name', key: 'name', title: $t('waf.name') },
  { key: 'scope', title: $t('waf.scope') },
  { key: 'source', title: $t('waf.source') },
  { dataIndex: 'ruleCount', key: 'ruleCount', title: $t('waf.rules') },
  { dataIndex: 'usedBySites', key: 'usedBySites', title: $t('waf.usedBy') },
  { key: 'actions', title: $t('waf.actions') },
]);
</script>

<template>
  <div class="p-2">
    <Alert v-if="error" class="mb-3" show-icon type="error" :message="error" />
    <Space class="mb-3">
      <Button type="primary" @click="edit()">{{ $t('waf.create') }}</Button>
      <span v-if="!admin && limits.libraries" class="text-gray-500">
        {{
          $t('waf.limitHint', {
            limit: limits.libraries,
            rules: limits.manualRules,
          })
        }}
      </span>
    </Space>
    <Table
      :columns="columns"
      :data-source="items"
      :loading="loading"
      :pagination="false"
      row-key="id"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.key === 'scope'">
          <Tag v-if="asWaf(record).builtin" color="purple">
            {{ $t('waf.builtin') }}
          </Tag>
          <Tag v-else :color="asWaf(record).system ? 'blue' : 'default'">
            {{ asWaf(record).system ? $t('waf.system') : $t('waf.mine') }}
          </Tag>
        </template>
        <template v-else-if="column.key === 'source'">
          <template v-if="asWaf(record).builtin">
            {{ $t('waf.followsRelease') }}
          </template>
          <template v-else-if="isSubscribed(asWaf(record))">
            <div>
              {{ $t('waf.subscribed') }}
              <span v-if="admin" class="text-gray-500">
                {{ asWaf(record).subscriptionUrl }}
              </span>
            </div>
            <div class="text-xs text-gray-500">
              {{
                $t('waf.lastSynced', {
                  time: formatTime(asWaf(record).lastSyncedAt),
                })
              }}
            </div>
            <div
              v-if="asWaf(record).lastSyncError"
              class="text-xs text-red-500"
            >
              {{ $t('waf.syncError', { error: asWaf(record).lastSyncError }) }}
            </div>
          </template>
          <template v-else>{{ $t('waf.manual') }}</template>
        </template>
        <template v-else-if="column.key === 'actions'">
          <Space>
            <a @click="view(asWaf(record))">{{ $t('waf.view') }}</a>
            <template v-if="editable(asWaf(record), !!admin)">
              <a @click="edit(asWaf(record))">{{ $t('waf.edit') }}</a>
              <a
                v-if="canSync(asWaf(record))"
                :class="{ 'opacity-50': busy === asWaf(record).id }"
                @click="busy ? undefined : syncNow(asWaf(record))"
              >
                {{ $t('waf.syncNow') }}
              </a>
              <Popconfirm
                :title="$t('waf.deleteConfirm')"
                @confirm="remove(asWaf(record).id)"
              >
                <a class="text-red-500">{{ $t('waf.delete') }}</a>
              </Popconfirm>
            </template>
          </Space>
        </template>
      </template>
    </Table>

    <Modal
      :footer="null"
      :open="!!viewing"
      :title="viewing?.name"
      :width="900"
      @cancel="viewing = null"
    >
      <Table
        v-if="viewing"
        :columns="viewColumns"
        :data-source="viewing.rules"
        :pagination="{ pageSize: 20, hideOnSinglePage: true }"
        row-key="id"
        size="small"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'action'">
            <Tag
              :color="
                record.action === 'protect'
                  ? 'red'
                  : record.action === 'observe'
                    ? 'orange'
                    : 'green'
              "
            >
              {{ $t(`waf.action.${record.action}`) }}
            </Tag>
          </template>
          <template v-else-if="column.key === 'enable'">
            {{ record.enable ? $t('waf.on') : $t('waf.off') }}
          </template>
          <template v-else-if="column.key === 'summary'">
            <span class="break-all text-xs">{{ summary(asRule(record)) }}</span>
          </template>
        </template>
      </Table>
    </Modal>

    <Modal
      :confirm-loading="saving"
      :open="!!form"
      :title="form?.id ? $t('waf.edit') : $t('waf.create')"
      :width="900"
      @cancel="form = null"
      @ok="save"
    >
      <Form v-if="form" layout="vertical">
        <Alert
          v-if="formError"
          class="mb-3"
          show-icon
          type="error"
          :message="formError"
        />
        <FormItem :label="$t('waf.name')">
          <Input v-model:value="form.name" :maxlength="64" />
        </FormItem>
        <FormItem :label="$t('waf.remark')">
          <Input v-model:value="form.remark" :maxlength="255" />
        </FormItem>
        <template v-if="admin">
          <FormItem
            :help="$t('waf.subscriptionHelp')"
            :label="$t('waf.subscriptionUrl')"
          >
            <Input
              v-model:value="form.subscriptionUrl"
              :maxlength="2048"
              placeholder="https://"
            />
          </FormItem>
          <FormItem v-if="isSubscribed(form)" :label="$t('waf.interval')">
            <InputNumber
              v-model:value="form.intervalMinutes"
              :max="10080"
              :min="5"
              style="width: 160px"
            />
          </FormItem>
        </template>
        <Alert
          v-if="isSubscribed(form)"
          show-icon
          type="info"
          :message="
            $t('waf.subscribedRules', {
              count: form.ruleCount,
              limit: limits.subscriptionRules,
            })
          "
        />
        <FormItem v-else :help="$t('waf.rulesHelp')" :label="$t('waf.rules')">
          <div
            v-for="(rule, ri) in form.rules"
            :key="ri"
            class="mb-3 rounded border border-gray-300 p-2"
          >
            <div class="mb-2 flex items-center justify-between">
              <Space wrap>
                <b>{{ $t('waf.ruleNo', { no: ri + 1 }) }}</b>
                <Input
                  v-model:value="rule.name"
                  :maxlength="64"
                  :placeholder="$t('waf.ruleName')"
                  style="width: 200px"
                />
                <Select
                  v-model:value="rule.action"
                  :options="actionOptions"
                  style="width: 130px"
                />
                <Select
                  v-if="rule.action === 'protect'"
                  v-model:value="rule.status"
                  :options="statusOptions"
                  style="width: 190px"
                />
                <Input
                  v-if="needsLocation(rule)"
                  v-model:value="rule.location"
                  :placeholder="$t('waf.location')"
                  style="width: 240px"
                />
                <Switch v-model:checked="rule.enable" />
              </Space>
              <Space>
                <a @click="form.rules = moveItem(form.rules, ri, -1)">
                  {{ $t('waf.up') }}
                </a>
                <a @click="form.rules = moveItem(form.rules, ri, 1)">
                  {{ $t('waf.down') }}
                </a>
                <a class="text-red-500" @click="form.rules.splice(ri, 1)">
                  {{ $t('waf.remove') }}
                </a>
              </Space>
            </div>
            <div
              v-for="(group, gi) in rule.groups"
              :key="gi"
              class="mb-2 rounded border border-gray-200 p-2"
            >
              <div class="mb-1 flex justify-between text-gray-500">
                <span>
                  {{ gi === 0 ? $t('waf.groupFirst') : $t('waf.groupOr') }}
                </span>
                <a
                  v-if="rule.groups.length > 1"
                  class="text-red-500"
                  @click="rule.groups.splice(gi, 1)"
                >
                  {{ $t('waf.removeGroup') }}
                </a>
              </div>
              <div v-for="(c, i) in group" :key="i" class="mb-2">
                <Space align="start" wrap>
                  <Select
                    :options="fieldOptions"
                    style="width: 170px"
                    :value="c.field"
                    @change="(v) => setField(rule, gi, i, String(v))"
                  />
                  <Input
                    v-if="needsKey(c.field)"
                    v-model:value="c.key"
                    :placeholder="$t(`waf.key.${c.field}`)"
                    style="width: 150px"
                  />
                  <Select
                    mode="multiple"
                    v-if="kindOf(c.field) === 'text'"
                    :options="transformOptions"
                    :placeholder="$t('waf.transforms')"
                    style="width: 170px"
                    :value="activeTransforms(c)"
                    @change="
                      (v) =>
                        setTransform(rule, gi, i, v as string[], hasLength(c))
                    "
                  />
                  <Checkbox
                    v-if="kindOf(c.field) === 'text'"
                    :checked="hasLength(c)"
                    @change="
                      (e) =>
                        setTransform(
                          rule,
                          gi,
                          i,
                          activeTransforms(c),
                          !!e.target.checked,
                        )
                    "
                  >
                    {{ $t('waf.transform.length') }}
                  </Checkbox>
                  <Select
                    :options="opOptions(c)"
                    style="width: 140px"
                    :value="c.op"
                    @change="(v) => setOp(rule, gi, i, String(v))"
                  />
                  <Textarea
                    v-if="needsValues(c.op) && isListOp(c.op)"
                    :auto-size="{ minRows: 1, maxRows: 6 }"
                    :placeholder="$t('waf.valuesPlaceholder')"
                    style="width: 240px"
                    :value="valuesToText(c.values)"
                    @update:value="(v) => (c.values = textToValues(String(v)))"
                  />
                  <Input
                    v-else-if="needsValues(c.op)"
                    :maxlength="512"
                    :placeholder="$t('waf.valuePlaceholder')"
                    style="width: 240px"
                    :value="c.values[0] ?? ''"
                    @update:value="(v) => (c.values = v ? [String(v)] : [])"
                  />
                  <a
                    v-if="group.length > 1"
                    class="text-red-500"
                    @click="group.splice(i, 1)"
                  >
                    {{ $t('waf.remove') }}
                  </a>
                </Space>
              </div>
              <Button size="small" @click="group.push(emptyCondition())">
                {{ $t('waf.addCondition') }}
              </Button>
            </div>
            <Button size="small" @click="rule.groups.push([emptyCondition()])">
              {{ $t('waf.addGroup') }}
            </Button>
          </div>
          <Button size="small" @click="form.rules.push(emptyRule())">
            {{ $t('waf.addRule') }}
          </Button>
        </FormItem>
      </Form>
    </Modal>
  </div>
</template>
