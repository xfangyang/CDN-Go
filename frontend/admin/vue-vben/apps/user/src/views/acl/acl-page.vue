<script setup lang="ts">
// M7-06 ACL: default action plus ordered allow/deny rules. Keep this file the
// same in apps/admin and apps/user. The admin portal edits system ACLs; a
// customer edits their own and only reads the system ones. / R-ACL-01, R-ACL-02
import type { AclApi, AclRow } from './acl-form';

import { computed, onMounted, ref } from 'vue';

import {
  Alert,
  Button,
  Form,
  FormItem,
  Input,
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
  moveRule,
  needsValues,
  opsFor,
  textToValues,
  valuesToText,
} from '../cc/cc-form';
import {
  ACL_ACTIONS,
  ACL_FIELDS,
  aclProblem,
  cloneRow,
  emptyAcl,
  emptyAclRule,
} from './acl-form';

const props = defineProps<{ admin?: boolean; api: AclApi }>();

const error = ref('');
const loading = ref(false);
const items = ref<AclRow[]>([]);
const limits = ref({ acls: 0, rules: 0 });

// Every caught error is logged with the original object, then shown.
function message(error_: unknown) {
  console.error(error_);
  return error_ instanceof Error && error_.message
    ? error_.message
    : $t('acl.saveFailed');
}

async function load() {
  loading.value = true;
  error.value = '';
  try {
    const list = await props.api.list();
    items.value = list.items;
    limits.value = { acls: Number(list.limit), rules: Number(list.ruleLimit) };
  } catch (error_) {
    error.value = message(error_);
  } finally {
    loading.value = false;
  }
}
onMounted(load);

const asAcl = (row: unknown) => row as AclRow;
const editable = (row: { system: boolean }) =>
  props.admin ? row.system : !row.system;

const fieldOptions = ACL_FIELDS.map((f) => ({
  label: $t(`cc.field.${f.field}`),
  value: f.field,
}));
const opLabel = (op: string) => $t(`cc.op.${op}`);
const actionOptions = ACL_ACTIONS.map((a) => ({
  label: $t(`acl.action.${a}`),
  value: a,
}));

function ruleText(row: AclRow) {
  return $t('acl.ruleCount', { count: row.rules.length });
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

// ---- editor ----
const form = ref<AclRow | null>(null);
const formError = ref('');
const saving = ref(false);

function edit(row?: AclRow) {
  formError.value = '';
  form.value = row ? cloneRow(row) : emptyAcl(!!props.admin);
}
async function save() {
  const current = form.value;
  if (!current) return;
  const problem = aclProblem(current, limits.value.rules);
  if (problem) {
    formError.value = $t(`acl.problem.${problem}`);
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

const columns = computed(() => [
  { dataIndex: 'name', key: 'name', title: $t('acl.name') },
  { key: 'scope', title: $t('acl.scope') },
  { key: 'defaultAction', title: $t('acl.defaultAction') },
  { key: 'rules', title: $t('acl.rules') },
  { dataIndex: 'usedBySites', key: 'usedBySites', title: $t('acl.usedBy') },
  { key: 'enabled', title: $t('acl.enabled') },
  { key: 'actions', title: $t('acl.actions') },
]);
</script>

<template>
  <div class="p-2">
    <Alert v-if="error" class="mb-3" show-icon type="error" :message="error" />
    <Space class="mb-3">
      <Button type="primary" @click="edit()">{{ $t('acl.create') }}</Button>
      <span v-if="!admin && limits.acls" class="text-gray-500">
        {{ $t('acl.limitHint', { limit: limits.acls, rules: limits.rules }) }}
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
          <Tag :color="asAcl(record).system ? 'blue' : 'default'">
            {{ asAcl(record).system ? $t('acl.system') : $t('acl.mine') }}
          </Tag>
        </template>
        <template v-else-if="column.key === 'defaultAction'">
          <Tag
            :color="asAcl(record).defaultAction === 'DENY' ? 'red' : 'green'"
          >
            {{ $t(`acl.action.${asAcl(record).defaultAction}`) }}
          </Tag>
        </template>
        <template v-else-if="column.key === 'rules'">
          {{ ruleText(asAcl(record)) }}
        </template>
        <template v-else-if="column.key === 'enabled'">
          <Tag :color="asAcl(record).enabled ? 'green' : 'default'">
            {{ asAcl(record).enabled ? $t('acl.on') : $t('acl.off') }}
          </Tag>
        </template>
        <template v-else-if="column.key === 'actions'">
          <Space v-if="editable(asAcl(record))">
            <a @click="edit(asAcl(record))">{{ $t('acl.edit') }}</a>
            <Popconfirm
              :title="$t('acl.deleteConfirm')"
              @confirm="remove(asAcl(record).id)"
            >
              <a class="text-red-500">{{ $t('acl.delete') }}</a>
            </Popconfirm>
          </Space>
        </template>
      </template>
    </Table>

    <Modal
      :confirm-loading="saving"
      :open="!!form"
      :title="form?.id ? $t('acl.edit') : $t('acl.create')"
      :width="820"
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
        <FormItem :label="$t('acl.name')">
          <Input v-model:value="form.name" :maxlength="64" />
        </FormItem>
        <FormItem
          :help="$t('acl.defaultActionHelp')"
          :label="$t('acl.defaultAction')"
        >
          <Select
            v-model:value="form.defaultAction"
            :options="actionOptions"
            style="width: 160px"
          />
        </FormItem>
        <FormItem :help="$t('acl.rulesHelp')" :label="$t('acl.rules')">
          <div
            v-for="(rule, ri) in form.rules"
            :key="ri"
            class="mb-3 rounded border border-gray-300 p-2"
          >
            <div class="mb-2 flex items-center justify-between">
              <Space>
                <b>{{ $t('acl.ruleNo', { no: ri + 1 }) }}</b>
                <Select
                  v-model:value="rule.action"
                  :options="actionOptions"
                  style="width: 110px"
                />
              </Space>
              <Space>
                <a @click="form.rules = moveRule(form.rules, ri, -1)">
                  {{ $t('acl.up') }}
                </a>
                <a @click="form.rules = moveRule(form.rules, ri, 1)">
                  {{ $t('acl.down') }}
                </a>
                <a class="text-red-500" @click="form.rules.splice(ri, 1)">
                  {{ $t('acl.remove') }}
                </a>
              </Space>
            </div>
            <div
              v-for="(c, i) in rule.conditions"
              :key="i"
              class="mb-2 rounded border border-gray-200 p-2"
            >
              <Space align="start" wrap>
                <Select
                  :options="fieldOptions"
                  style="width: 180px"
                  :value="c.field"
                  @change="
                    (v) => (rule.conditions[i] = changeField(c, String(v)))
                  "
                />
                <Input
                  v-if="c.field === 'header'"
                  v-model:value="c.key"
                  :placeholder="$t('cc.headerName')"
                  style="width: 140px"
                />
                <Select
                  :options="
                    opsFor(c.field).map((o) => ({
                      label: opLabel(o),
                      value: o,
                    }))
                  "
                  style="width: 140px"
                  :value="c.op"
                  @change="(v) => (rule.conditions[i] = changeOp(c, String(v)))"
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
                  v-if="rule.conditions.length > 1"
                  class="text-red-500"
                  @click="rule.conditions.splice(i, 1)"
                >
                  {{ $t('acl.remove') }}
                </a>
              </Space>
            </div>
            <Button
              size="small"
              @click="
                rule.conditions.push({
                  field: 'ip',
                  key: '',
                  op: 'in_cidr',
                  values: [],
                })
              "
            >
              {{ $t('acl.addCondition') }}
            </Button>
          </div>
          <Button size="small" @click="form.rules.push(emptyAclRule())">
            {{ $t('acl.addRule') }}
          </Button>
        </FormItem>
        <FormItem :label="$t('acl.remark')">
          <Input v-model:value="form.remark" :maxlength="255" />
        </FormItem>
        <FormItem :label="$t('acl.enabled')">
          <Switch v-model:checked="form.enabled" />
        </FormItem>
      </Form>
    </Modal>
  </div>
</template>
