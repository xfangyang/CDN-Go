<script setup lang="ts">
// M7-01 CC 规则: matchers, filters and rule groups. Keep this file the same in
// apps/admin and apps/user. The admin portal edits system objects; a customer
// edits their own and only reads the system ones. / R-CC-01, R-CC-05
import type {
  CcApi,
  CcFilterRow,
  CcGroupRow,
  CcMatcherRow,
  CcRuleRow,
} from './cc-form';

import { computed, onMounted, ref } from 'vue';

import {
  Alert,
  Button,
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
  TabPane,
  Tabs,
  Tag,
  Textarea,
} from 'ant-design-vue';

import { $t } from '#/locales';

import {
  CC_FIELDS,
  CC_FILTER_TYPES,
  changeField,
  changeOp,
  cloneRow,
  defaultParams,
  emptyCondition,
  emptyRule,
  filterProblem,
  groupProblem,
  matcherProblem,
  moveRule,
  needsValues,
  opsFor,
  paramInputs,
  paramsForType,
  textToValues,
  valuesToText,
} from './cc-form';

const props = defineProps<{ admin?: boolean; api: CcApi }>();

const InputPassword = Input.Password;

const tab = ref('groups');
const error = ref('');
const loading = ref(false);
const matchers = ref<CcMatcherRow[]>([]);
const filters = ref<CcFilterRow[]>([]);
const groups = ref<CcGroupRow[]>([]);
const limits = ref({ filters: 0, groupRules: 0, matchers: 0, rules: 0 });

// Every caught error is logged with the original object, then shown.
function message(error_: unknown) {
  console.error(error_);
  return error_ instanceof Error && error_.message
    ? error_.message
    : $t('cc.saveFailed');
}

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const [m, f, g] = await Promise.all([
      props.api.listMatchers(),
      props.api.listFilters(),
      props.api.listGroups(),
    ]);
    matchers.value = m.items;
    filters.value = f.items;
    groups.value = g.items;
    limits.value = {
      filters: Number(f.limit),
      groupRules: Number(g.ruleLimit ?? 0),
      matchers: Number(m.limit),
      rules: Number(g.limit),
    };
  } catch (error_) {
    error.value = message(error_);
  } finally {
    loading.value = false;
  }
}
onMounted(load);

/** The admin portal changes system objects; a customer changes their own. */
const asMatcher = (row: unknown) => row as CcMatcherRow;
const asFilter = (row: unknown) => row as CcFilterRow;
const asGroup = (row: unknown) => row as CcGroupRow;
const editable = (row: { system: boolean }) =>
  props.admin ? row.system : !row.system;
const scopeTag = (row: { system: boolean }) =>
  row.system ? $t('cc.system') : $t('cc.mine');

const fieldLabel = (field: string) => $t(`cc.field.${field}`);
const opLabel = (op: string) => $t(`cc.op.${op}`);
const fieldOptions = CC_FIELDS.map((f) => ({
  label: fieldLabel(f.field),
  value: f.field,
}));
const typeOptions = CC_FILTER_TYPES.map((t) => ({
  label: $t(`cc.filterType.${t}`),
  value: t,
}));
const actionOptions = ['BLOCK', 'LOG'].map((a) => ({
  label: $t(`cc.action.${a}`),
  value: a,
}));
const modeOptions = ['STOP', 'CONTINUE'].map((m) => ({
  label: $t(`cc.mode.${m}`),
  value: m,
}));

function conditionText(m: CcMatcherRow) {
  return m.conditions
    .map((c) => {
      const name = c.key
        ? `${fieldLabel(c.field)}[${c.key}]`
        : fieldLabel(c.field);
      return needsValues(c.op)
        ? `${name} ${opLabel(c.op)} ${c.values.join(' | ')}`
        : `${name} ${opLabel(c.op)}`;
    })
    .join('；');
}

function paramsText(f: CcFilterRow) {
  const p = f.params;
  if (f.type === 'RATE') {
    return $t('cc.rateSummary', {
      total: p.totalThreshold,
      url: p.urlThreshold,
      window: p.windowSeconds,
    });
  }
  if (f.type === 'URL_AUTH') {
    return $t('cc.authSummary', { mode: p.mode, skew: p.maxSkewSeconds });
  }
  return $t('cc.challengeSummary', {
    failures: p.allowedFailures,
    window: p.windowSeconds,
  });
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

// ---- matcher modal ----
const matcherForm = ref<CcMatcherRow | null>(null);
const matcherError = ref('');
const matcherSaving = ref(false);

function newMatcher(): CcMatcherRow {
  return {
    conditions: [emptyCondition()],
    enabled: true,
    id: '',
    name: '',
    remark: '',
    requiredCapabilities: [],
    system: !!props.admin,
    usedByRules: '0',
  };
}
function editMatcher(row?: CcMatcherRow) {
  matcherError.value = '';
  matcherForm.value = row ? cloneRow(row) : newMatcher();
}
async function saveMatcher() {
  const form = matcherForm.value;
  if (!form) return;
  const problem = matcherProblem(form);
  if (problem) {
    matcherError.value = $t(`cc.problem.${problem}`);
    return;
  }
  matcherSaving.value = true;
  try {
    await (form.id
      ? props.api.updateMatcher(form.id, form)
      : props.api.createMatcher(form));
    matcherForm.value = null;
    await load();
  } catch (error_) {
    matcherError.value = message(error_);
  } finally {
    matcherSaving.value = false;
  }
}

// ---- filter modal ----
const filterForm = ref<CcFilterRow | null>(null);
const filterError = ref('');
const filterSaving = ref(false);

function newFilter(): CcFilterRow {
  return {
    enabled: true,
    hasSecret: false,
    id: '',
    name: '',
    params: defaultParams('SLIDE'),
    remark: '',
    secret: '',
    system: !!props.admin,
    type: 'SLIDE',
    usedByRules: '0',
  };
}
function editFilter(row?: CcFilterRow) {
  filterError.value = '';
  filterForm.value = row ? cloneRow(row) : newFilter();
}
function pickType(type: string) {
  if (!filterForm.value) return;
  filterForm.value.type = type;
  filterForm.value.params = defaultParams(type);
}
async function saveFilter() {
  const form = filterForm.value;
  if (!form) return;
  const problem = filterProblem(form);
  if (problem) {
    filterError.value = $t(`cc.problem.${problem}`);
    return;
  }
  const data = { ...form, params: paramsForType(form.type, form.params) };
  filterSaving.value = true;
  try {
    await (form.id
      ? props.api.updateFilter(form.id, data)
      : props.api.createFilter(data));
    filterForm.value = null;
    await load();
  } catch (error_) {
    filterError.value = message(error_);
  } finally {
    filterSaving.value = false;
  }
}

// ---- rule group modal ----
const groupForm = ref<CcGroupRow | null>(null);
const groupError = ref('');
const groupSaving = ref(false);

function newGroup(): CcGroupRow {
  return {
    builtinCode: undefined,
    enabled: true,
    id: '',
    name: '',
    remark: '',
    revision: '0',
    rules: [emptyRule()],
    sort: 100,
    system: !!props.admin,
    usedBySites: '0',
    visible: true,
  };
}
function editGroup(row?: CcGroupRow) {
  groupError.value = '';
  groupForm.value = row ? cloneRow(row) : newGroup();
}
const sysMark = (row: { system: boolean }) =>
  row.system && !props.admin ? ` ${$t('cc.systemMark')}` : '';
const matcherChoices = computed(() =>
  matchers.value
    .filter((m) => m.enabled)
    .map((m) => ({ label: m.name + sysMark(m), value: m.id })),
);
const filterChoices = computed(() =>
  filters.value
    .filter((f) => f.enabled)
    .map((f) => ({
      label: `${f.name}（${$t(`cc.filterType.${f.type}`)}）${sysMark(f)}`,
      value: f.id,
    })),
);
const filter2Choices = computed(() => [
  { label: $t('cc.noSecondFilter'), value: '' },
  ...filterChoices.value,
]);
function addRule() {
  groupForm.value?.rules.push(emptyRule());
}
function shiftRule(index: number, delta: -1 | 1) {
  if (groupForm.value) {
    groupForm.value.rules = moveRule(groupForm.value.rules, index, delta);
  }
}
function dropRule(index: number) {
  groupForm.value?.rules.splice(index, 1);
}
async function saveGroup() {
  const form = groupForm.value;
  if (!form) return;
  const problem = groupProblem(form, limits.value.groupRules);
  if (problem) {
    groupError.value = $t(`cc.problem.${problem}`);
    return;
  }
  groupSaving.value = true;
  try {
    await (form.id
      ? props.api.updateGroup(form.id, form)
      : props.api.createGroup(form));
    groupForm.value = null;
    await load();
  } catch (error_) {
    groupError.value = message(error_);
  } finally {
    groupSaving.value = false;
  }
}
const ruleMatcherName = (rule: CcRuleRow) =>
  matchers.value.find((m) => m.id === rule.matcherId)?.name ??
  `#${rule.matcherId}`;

const matcherColumns = [
  { dataIndex: 'name', key: 'name', title: $t('cc.name') },
  { key: 'scope', title: $t('cc.scope'), width: 90 },
  { key: 'conditions', title: $t('cc.conditions') },
  { key: 'enabled', title: $t('cc.enabled'), width: 90 },
  { dataIndex: 'usedByRules', key: 'used', title: $t('cc.usedBy'), width: 90 },
  { key: 'actions', title: $t('cc.actions'), width: 160 },
];
const filterColumns = [
  { dataIndex: 'name', key: 'name', title: $t('cc.name') },
  { key: 'scope', title: $t('cc.scope'), width: 90 },
  { key: 'type', title: $t('cc.type'), width: 150 },
  { key: 'params', title: $t('cc.params') },
  { key: 'enabled', title: $t('cc.enabled'), width: 90 },
  { dataIndex: 'usedByRules', key: 'used', title: $t('cc.usedBy'), width: 90 },
  { key: 'actions', title: $t('cc.actions'), width: 160 },
];
const groupColumns = [
  { dataIndex: 'name', key: 'name', title: $t('cc.name') },
  { key: 'scope', title: $t('cc.scope'), width: 150 },
  { key: 'rules', title: $t('cc.rules') },
  { key: 'enabled', title: $t('cc.enabled'), width: 90 },
  {
    dataIndex: 'usedBySites',
    key: 'usedBySites',
    title: $t('cc.usedBySites'),
    width: 100,
  },
  { key: 'actions', title: $t('cc.actions'), width: 160 },
];
</script>

<template>
  <div class="cc-page">
    <Alert v-if="error" class="mb-3" show-icon type="error" :message="error" />
    <Tabs v-model:active-key="tab">
      <!-- 规则组 -->
      <TabPane key="groups" :tab="$t('cc.tabGroups')">
        <Space class="mb-3">
          <Button type="primary" @click="editGroup()">
            {{ $t('cc.createGroup') }}
          </Button>
          <!-- 系统级规则组没有总数上限，只限制单组条数。 -->
          <span class="text-gray-500">
            {{
              props.admin
                ? $t('cc.perGroupHint', { perGroup: limits.groupRules })
                : $t('cc.limitHint', {
                    rules: limits.rules,
                    perGroup: limits.groupRules,
                  })
            }}
          </span>
        </Space>
        <Table
          :columns="groupColumns"
          :data-source="groups"
          :loading="loading"
          :pagination="false"
          row-key="id"
          size="middle"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.key === 'scope'">
              <Tag :color="asGroup(record).system ? 'blue' : 'green'">
                {{ scopeTag(asGroup(record)) }}
              </Tag>
              <Tag v-if="asGroup(record).builtinCode">
                {{ $t('cc.builtin') }}
              </Tag>
            </template>
            <template v-else-if="column.key === 'rules'">
              <div v-for="(rule, i) in asGroup(record).rules" :key="i">
                {{ i + 1 }}. {{ ruleMatcherName(rule) }} →
                {{ filters.find((f) => f.id === rule.filter1Id)?.name }}
                <template v-if="rule.filter2Id">
                  → {{ filters.find((f) => f.id === rule.filter2Id)?.name }}
                </template>
                （{{ $t(`cc.action.${rule.action}`) }}，{{
                  $t(`cc.mode.${rule.matchMode}`)
                }}）
              </div>
            </template>
            <template v-else-if="column.key === 'enabled'">
              <Tag :color="asGroup(record).enabled ? 'success' : 'default'">
                {{ asGroup(record).enabled ? $t('cc.on') : $t('cc.off') }}
              </Tag>
            </template>
            <template v-else-if="column.key === 'actions'">
              <Space v-if="editable(asGroup(record))">
                <a @click="editGroup(asGroup(record))">{{ $t('cc.edit') }}</a>
                <Popconfirm
                  v-if="!asGroup(record).builtinCode"
                  :title="$t('cc.deleteConfirm')"
                  @confirm="run(() => api.deleteGroup(asGroup(record).id))"
                >
                  <a class="text-red-500">{{ $t('cc.delete') }}</a>
                </Popconfirm>
              </Space>
            </template>
          </template>
        </Table>
      </TabPane>

      <!-- 匹配器 -->
      <TabPane key="matchers" :tab="$t('cc.tabMatchers')">
        <Space class="mb-3">
          <Button type="primary" @click="editMatcher()">
            {{ $t('cc.createMatcher') }}
          </Button>
          <span v-if="!props.admin" class="text-gray-500">{{
            $t('cc.countHint', { limit: limits.matchers })
          }}</span>
        </Space>
        <Table
          :columns="matcherColumns"
          :data-source="matchers"
          :loading="loading"
          :pagination="false"
          row-key="id"
          size="middle"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.key === 'scope'">
              <Tag :color="asMatcher(record).system ? 'blue' : 'green'">
                {{ scopeTag(asMatcher(record)) }}
              </Tag>
            </template>
            <template v-else-if="column.key === 'conditions'">
              {{ conditionText(asMatcher(record)) }}
              <Tag
                v-for="cap in asMatcher(record).requiredCapabilities"
                :key="cap"
                color="orange"
              >
                {{ cap }}
              </Tag>
            </template>
            <template v-else-if="column.key === 'enabled'">
              <Tag :color="asMatcher(record).enabled ? 'success' : 'default'">
                {{ asMatcher(record).enabled ? $t('cc.on') : $t('cc.off') }}
              </Tag>
            </template>
            <template v-else-if="column.key === 'actions'">
              <Space v-if="editable(asMatcher(record))">
                <a @click="editMatcher(asMatcher(record))">{{
                  $t('cc.edit')
                }}</a>
                <Popconfirm
                  :title="$t('cc.deleteConfirm')"
                  @confirm="run(() => api.deleteMatcher(asMatcher(record).id))"
                >
                  <a class="text-red-500">{{ $t('cc.delete') }}</a>
                </Popconfirm>
              </Space>
            </template>
          </template>
        </Table>
      </TabPane>

      <!-- 过滤器 -->
      <TabPane key="filters" :tab="$t('cc.tabFilters')">
        <Space class="mb-3">
          <Button type="primary" @click="editFilter()">
            {{ $t('cc.createFilter') }}
          </Button>
          <span v-if="!props.admin" class="text-gray-500">{{
            $t('cc.countHint', { limit: limits.filters })
          }}</span>
        </Space>
        <Table
          :columns="filterColumns"
          :data-source="filters"
          :loading="loading"
          :pagination="false"
          row-key="id"
          size="middle"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.key === 'scope'">
              <Tag :color="asFilter(record).system ? 'blue' : 'green'">
                {{ scopeTag(asFilter(record)) }}
              </Tag>
            </template>
            <template v-else-if="column.key === 'type'">
              {{ $t(`cc.filterType.${asFilter(record).type}`) }}
            </template>
            <template v-else-if="column.key === 'params'">
              {{ paramsText(asFilter(record)) }}
            </template>
            <template v-else-if="column.key === 'enabled'">
              <Tag :color="asFilter(record).enabled ? 'success' : 'default'">
                {{ asFilter(record).enabled ? $t('cc.on') : $t('cc.off') }}
              </Tag>
            </template>
            <template v-else-if="column.key === 'actions'">
              <Space v-if="editable(asFilter(record))">
                <a @click="editFilter(asFilter(record))">{{ $t('cc.edit') }}</a>
                <Popconfirm
                  :title="$t('cc.deleteConfirm')"
                  @confirm="run(() => api.deleteFilter(asFilter(record).id))"
                >
                  <a class="text-red-500">{{ $t('cc.delete') }}</a>
                </Popconfirm>
              </Space>
            </template>
          </template>
        </Table>
      </TabPane>
    </Tabs>

    <!-- matcher editor -->
    <Modal
      :confirm-loading="matcherSaving"
      :open="!!matcherForm"
      :title="matcherForm?.id ? $t('cc.editMatcher') : $t('cc.createMatcher')"
      :width="760"
      @cancel="matcherForm = null"
      @ok="saveMatcher"
    >
      <Form v-if="matcherForm" layout="vertical">
        <Alert
          v-if="matcherError"
          class="mb-3"
          show-icon
          type="error"
          :message="matcherError"
        />
        <FormItem :label="$t('cc.name')">
          <Input v-model:value="matcherForm.name" :maxlength="64" />
        </FormItem>
        <FormItem :help="$t('cc.conditionsHelp')" :label="$t('cc.conditions')">
          <div
            v-for="(c, i) in matcherForm.conditions"
            :key="i"
            class="mb-2 rounded border border-gray-200 p-2"
          >
            <Space align="start" wrap>
              <Select
                :options="fieldOptions"
                style="width: 190px"
                :value="c.field"
                @change="
                  (v) =>
                    (matcherForm!.conditions[i] = changeField(c, String(v)))
                "
              />
              <Input
                v-if="c.field === 'header'"
                v-model:value="c.key"
                :placeholder="$t('cc.headerName')"
                style="width: 150px"
              />
              <Select
                :options="
                  opsFor(c.field).map((o) => ({ label: opLabel(o), value: o }))
                "
                style="width: 150px"
                :value="c.op"
                @change="
                  (v) => (matcherForm!.conditions[i] = changeOp(c, String(v)))
                "
              />
              <Textarea
                v-if="needsValues(c.op)"
                :auto-size="{ minRows: 1, maxRows: 5 }"
                :placeholder="$t('cc.valuesPlaceholder')"
                style="width: 220px"
                :value="valuesToText(c.values)"
                @update:value="(v) => (c.values = textToValues(String(v)))"
              />
              <a
                v-if="matcherForm.conditions.length > 1"
                class="text-red-500"
                @click="matcherForm.conditions.splice(i, 1)"
              >
                {{ $t('cc.remove') }}
              </a>
            </Space>
          </div>
          <Button
            size="small"
            @click="matcherForm.conditions.push(emptyCondition())"
          >
            {{ $t('cc.addCondition') }}
          </Button>
        </FormItem>
        <FormItem :label="$t('cc.remark')">
          <Input v-model:value="matcherForm.remark" :maxlength="255" />
        </FormItem>
        <FormItem :label="$t('cc.enabled')">
          <Switch v-model:checked="matcherForm.enabled" />
        </FormItem>
      </Form>
    </Modal>

    <!-- filter editor -->
    <Modal
      :confirm-loading="filterSaving"
      :open="!!filterForm"
      :title="filterForm?.id ? $t('cc.editFilter') : $t('cc.createFilter')"
      :width="640"
      @cancel="filterForm = null"
      @ok="saveFilter"
    >
      <Form v-if="filterForm" layout="vertical">
        <Alert
          v-if="filterError"
          class="mb-3"
          show-icon
          type="error"
          :message="filterError"
        />
        <FormItem :label="$t('cc.name')">
          <Input v-model:value="filterForm.name" :maxlength="64" />
        </FormItem>
        <FormItem
          :help="filterForm.id ? $t('cc.typeFixed') : undefined"
          :label="$t('cc.type')"
        >
          <Select
            :disabled="!!filterForm.id"
            :options="typeOptions"
            :value="filterForm.type"
            @change="(v) => pickType(String(v))"
          />
        </FormItem>
        <template v-for="input in paramInputs(filterForm.type)" :key="input">
          <FormItem v-if="input === 'mode'" :label="$t('cc.param.mode')">
            <Select
              v-model:value="filterForm.params.mode"
              :options="[
                { label: $t('cc.param.modeA'), value: 'A' },
                { label: $t('cc.param.modeB'), value: 'B' },
              ]"
            />
          </FormItem>
          <FormItem
            v-else-if="input === 'timeParam'"
            v-show="filterForm.params.mode !== 'B'"
            :label="$t('cc.param.timeParam')"
          >
            <Input v-model:value="filterForm.params.timeParam" />
          </FormItem>
          <FormItem
            v-else-if="input === 'signParam'"
            :label="$t('cc.param.signParam')"
          >
            <Input v-model:value="filterForm.params.signParam" />
          </FormItem>
          <FormItem
            v-else-if="input === 'ipAuth'"
            :label="$t('cc.param.ipAuth')"
          >
            <Switch v-model:checked="filterForm.params.ipAuth" />
          </FormItem>
          <FormItem v-else :label="$t(`cc.param.${input}`)">
            <InputNumber
              v-model:value="filterForm.params[input as 'windowSeconds']"
              :min="0"
              style="width: 100%"
            />
          </FormItem>
        </template>
        <FormItem
          v-if="filterForm.type === 'URL_AUTH'"
          :extra="$t('cc.secretHelp')"
          :label="$t('cc.secret')"
        >
          <InputPassword
            v-model:value="filterForm.secret"
            autocomplete="new-password"
            data-testid="cc-filter-secret"
            :maxlength="128"
            :placeholder="
              filterForm.hasSecret ? $t('cc.secretKeep') : $t('cc.secretNew')
            "
          />
        </FormItem>
        <FormItem :label="$t('cc.remark')">
          <Input v-model:value="filterForm.remark" :maxlength="255" />
        </FormItem>
        <FormItem :label="$t('cc.enabled')">
          <Switch v-model:checked="filterForm.enabled" />
        </FormItem>
      </Form>
    </Modal>

    <!-- rule group editor -->
    <Modal
      :confirm-loading="groupSaving"
      :open="!!groupForm"
      :title="groupForm?.id ? $t('cc.editGroup') : $t('cc.createGroup')"
      :width="900"
      @cancel="groupForm = null"
      @ok="saveGroup"
    >
      <Form v-if="groupForm" layout="vertical">
        <Alert
          v-if="groupError"
          class="mb-3"
          show-icon
          type="error"
          :message="groupError"
        />
        <FormItem :label="$t('cc.name')">
          <Input v-model:value="groupForm.name" :maxlength="64" />
        </FormItem>
        <FormItem :help="$t('cc.rulesHelp')" :label="$t('cc.rules')">
          <div
            v-for="(rule, i) in groupForm.rules"
            :key="i"
            class="mb-2 rounded border border-gray-200 p-2"
          >
            <Space align="center" wrap>
              <span class="w-6 text-gray-500">{{ i + 1 }}</span>
              <!-- 空串会盖住占位文字，未选时传 undefined / '' hides the placeholder -->
              <Select
                :value="rule.matcherId || undefined"
                @update:value="(v) => (rule.matcherId = String(v))"
                :options="matcherChoices"
                :placeholder="$t('cc.pickMatcher')"
                style="width: 190px"
              />
              <!-- 空串会盖住占位文字，未选时传 undefined / '' hides the placeholder -->
              <Select
                :value="rule.filter1Id || undefined"
                @update:value="(v) => (rule.filter1Id = String(v))"
                :options="filterChoices"
                :placeholder="$t('cc.pickFilter1')"
                style="width: 210px"
              />
              <Select
                v-model:value="rule.filter2Id"
                :options="filter2Choices"
                :placeholder="$t('cc.pickFilter2')"
                style="width: 210px"
              />
              <Select
                v-model:value="rule.action"
                :options="actionOptions"
                style="width: 110px"
              />
              <Select
                v-model:value="rule.matchMode"
                :options="modeOptions"
                style="width: 130px"
              />
              <Switch v-model:checked="rule.enabled" />
              <a @click="shiftRule(i, -1)">{{ $t('cc.up') }}</a>
              <a @click="shiftRule(i, 1)">{{ $t('cc.down') }}</a>
              <a class="text-red-500" @click="dropRule(i)">{{
                $t('cc.remove')
              }}</a>
            </Space>
          </div>
          <Button size="small" @click="addRule">{{ $t('cc.addRule') }}</Button>
        </FormItem>
        <FormItem v-if="admin" :label="$t('cc.sort')">
          <InputNumber
            v-model:value="groupForm.sort"
            :max="100000"
            :min="-100000"
          />
        </FormItem>
        <FormItem v-if="admin" :label="$t('cc.visible')">
          <Switch v-model:checked="groupForm.visible" />
        </FormItem>
        <FormItem :label="$t('cc.remark')">
          <Input v-model:value="groupForm.remark" :maxlength="255" />
        </FormItem>
        <FormItem :label="$t('cc.enabled')">
          <Switch v-model:checked="groupForm.enabled" />
        </FormItem>
      </Form>
    </Modal>
  </div>
</template>
