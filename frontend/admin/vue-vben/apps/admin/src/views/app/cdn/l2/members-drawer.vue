<script setup lang="ts">
import type { CdnL2Configuration, CdnL2MemberInput } from '#/api';

import { computed, ref, watch } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  fetchL2Configuration,
  l2MemberKey,
  setL2NodeWeight,
  useSaveL2Members,
  validateL2Members,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const configuration = ref<CdnL2Configuration>();
const draft = ref<CdnL2MemberInput[]>([]);
const conditionId = ref('0');
const selected = ref<string[]>([]);
const error = ref('');
const blocked = ref(false);
let epoch = 0;
const access = useAccess();
const canManage = computed(() => access.hasAccessByCodes(['cdn:l2:manage']));
const saveMembers = useSaveL2Members();
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    epoch++;
    if (open) void load();
    else {
      configuration.value = undefined;
      draft.value = [];
    }
  },
});
const conditionOptions = computed(() => [
  { value: '0', label: $t('l2.unconditional') },
  ...(configuration.value?.conditions || []).map((row) => ({
    value: row.id!,
    label: `${row.name}${row.builtin ? ` (${$t('l2.builtin')})` : ''}`,
  })),
]);
const candidates = computed(() => {
  const joined = new Set(
    draft.value
      .filter((row) => (row.conditionId || '0') === conditionId.value)
      .map((row) => row.nodeId),
  );
  return (configuration.value?.candidates || []).filter(
    (row) => !joined.has(row.nodeId),
  );
});
const candidateColumns = computed(() => [
  { key: 'nodeName', dataIndex: 'nodeName', title: $t('l2.node') },
  { key: 'mainIp', dataIndex: 'mainIp', title: $t('nodes.mainIp') },
  { key: 'state', title: $t('l2.eligibility') },
]);
const memberColumns = computed(() => [
  { key: 'node', title: $t('l2.node'), width: 220 },
  { key: 'condition', title: $t('l2.condition'), width: 220 },
  { key: 'weight', title: $t('l2.weight'), width: 110 },
  { key: 'state', title: $t('l2.eligibility'), width: 150 },
  { key: 'action', title: $t('cdn.actions'), width: 80 },
]);
const selection = computed(() => ({
  selectedRowKeys: selected.value,
  onChange: (keys: (number | string)[]) => {
    selected.value = keys.map(String);
  },
  getCheckboxProps: () => ({ disabled: !canManage.value || blocked.value }),
}));
watch(conditionId, () => {
  selected.value = [];
});
function metadata(row: CdnL2MemberInput) {
  return (
    configuration.value?.candidates?.find(
      (item) => item.nodeId === row.nodeId,
    ) ??
    configuration.value?.members?.find(
      (item) => item.configuration?.nodeId === row.nodeId,
    )
  );
}
async function load() {
  const current = ++epoch;
  error.value = '';
  configuration.value = undefined;
  blocked.value = true;
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const { id } = drawer.getData<{ id: string }>();
    const value = await fetchL2Configuration(id);
    if (current !== epoch) return;
    configuration.value = value;
    draft.value = (value.members || []).flatMap((member) =>
      member.configuration
        ? [
            {
              ...member.configuration,
              conditionId: member.configuration.conditionId || '0',
            },
          ]
        : [],
    );
    conditionId.value = '0';
    selected.value = [];
    blocked.value = false;
    drawer.setState({ showConfirmButton: canManage.value });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === epoch) error.value = $t('l2.failed');
  } finally {
    if (current === epoch) drawer.setState({ loading: false });
  }
}
function add() {
  if (!canManage.value || blocked.value) return;
  const picked = new Set(selected.value);
  draft.value = [
    ...draft.value,
    ...candidates.value
      .filter((row) => picked.has(row.nodeId!))
      .map((row) => ({
        nodeId: row.nodeId,
        conditionId: conditionId.value,
        weight:
          draft.value.find((member) => member.nodeId === row.nodeId)?.weight ??
          1,
      })),
  ];
  selected.value = [];
}
function changeCondition(row: CdnL2MemberInput, value: string) {
  if (!canManage.value || blocked.value) return;
  try {
    draft.value = validateL2Members(
      draft.value.map((member) =>
        l2MemberKey(member) === l2MemberKey(row)
          ? { ...member, conditionId: value }
          : { ...member },
      ),
    );
    error.value = '';
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.invalidMembers');
  }
}
function changeWeight(row: CdnL2MemberInput, value: null | number | string) {
  if (!canManage.value || blocked.value) return;
  try {
    draft.value = setL2NodeWeight(draft.value, row.nodeId!, Number(value));
    error.value = '';
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.invalidMembers');
  }
}
function remove(row: CdnL2MemberInput) {
  if (!canManage.value || blocked.value) return;
  draft.value = draft.value.filter(
    (member) => l2MemberKey(member) !== l2MemberKey(row),
  );
}
async function save() {
  const config = configuration.value?.config;
  if (!canManage.value || blocked.value || !config?.id || !config.revision)
    return;
  let members: CdnL2MemberInput[];
  try {
    members = validateL2Members(draft.value);
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.invalidMembers');
    return;
  }
  drawer.setState({ loading: true });
  error.value = '';
  try {
    await saveMembers.mutateAsync({
      id: config.id,
      revision: config.revision,
      members,
    });
    notification.success({ message: $t('l2.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.writeFailed');
    blocked.value = true;
    drawer.setState({ showConfirmButton: false });
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[96vw] lg:w-[1350px]"
    :title="$t('l2.members')"
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      class="mb-3"
      type="error"
      :message="error"
      data-testid="l2-members-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('l2.reload') }}</a-button>
      </template>
    </a-alert>
    <template v-if="configuration">
      <a-alert
        class="mb-3"
        type="info"
        :message="$t('l2.poolHint')"
        :description="$t('l2.eligibilityHint')"
        data-testid="l2-eligibility-hint"
      />
      <a-row :gutter="16">
        <a-col :xs="24" :lg="9">
          <a-card :title="$t('l2.candidates')">
            <a-select
              v-model:value="conditionId"
              :options="conditionOptions"
              :disabled="!canManage || blocked"
              class="mb-3 w-full"
              :aria-label="$t('l2.addToCondition')"
              data-testid="l2-add-condition"
            />
            <a-button
              v-access:code="['cdn:l2:manage']"
              class="mb-3"
              :disabled="blocked || selected.length === 0"
              data-testid="l2-add"
              @click="add"
            >
              {{ $t('l2.add') }}
            </a-button>
            <a-table
              :data-source="candidates"
              :columns="candidateColumns"
              row-key="nodeId"
              :row-selection="selection"
              :pagination="{ pageSize: 10 }"
              :scroll="{ x: 400 }"
              size="small"
              data-testid="l2-candidates"
            >
              <template #bodyCell="{ column, record }">
                <a-tag v-if="column.key === 'state'">
                  {{ $t(record.available ? 'l2.eligible' : 'l2.ineligible') }}
                </a-tag>
              </template>
            </a-table>
          </a-card>
        </a-col>
        <a-col :xs="24" :lg="15">
          <a-card :title="$t('l2.fullMembers')">
            <a-typography-paragraph>
              {{ $t('l2.weightHint') }}
            </a-typography-paragraph>
            <a-table
              :data-source="draft"
              :columns="memberColumns"
              :row-key="l2MemberKey"
              :pagination="{ pageSize: 10 }"
              :scroll="{ x: 780 }"
              size="small"
              data-testid="l2-members"
            >
              <template #bodyCell="{ column, record }">
                <a-space
                  v-if="column.key === 'node'"
                  direction="vertical"
                  :size="0"
                >
                  <a-typography-text>
                    {{ `${metadata(record)?.nodeName} (${record.nodeId})` }}
                  </a-typography-text>
                  <a-typography-text type="secondary">
                    {{ metadata(record)?.mainIp }}
                  </a-typography-text>
                </a-space>
                <a-select
                  v-else-if="column.key === 'condition'"
                  :value="record.conditionId || '0'"
                  :options="conditionOptions"
                  :disabled="!canManage || blocked"
                  class="w-full"
                  :aria-label="$t('l2.condition')"
                  data-testid="l2-member-condition"
                  @update:value="
                    (value: string) => changeCondition(record, value)
                  "
                />
                <a-input-number
                  v-else-if="column.key === 'weight'"
                  :value="record.weight ?? 1"
                  :min="1"
                  :max="100"
                  :precision="0"
                  :disabled="!canManage || blocked"
                  :aria-label="$t('l2.weight')"
                  class="w-20"
                  data-testid="l2-weight"
                  @update:value="
                    (value: null | number | string) =>
                      changeWeight(record, value)
                  "
                />
                <a-tag v-else-if="column.key === 'state'">
                  {{
                    $t(
                      metadata(record)?.available
                        ? 'l2.eligible'
                        : 'l2.ineligible',
                    )
                  }}
                </a-tag>
                <a-popconfirm
                  v-else-if="column.key === 'action'"
                  :title="$t('l2.removeConfirm')"
                  @confirm="remove(record)"
                >
                  <a-button
                    v-access:code="['cdn:l2:manage']"
                    danger
                    type="link"
                    :disabled="blocked"
                    data-testid="l2-member-remove"
                  >
                    {{ $t('l2.remove') }}
                  </a-button>
                </a-popconfirm>
              </template>
            </a-table>
          </a-card>
        </a-col>
      </a-row>
    </template>
  </Drawer>
</template>
