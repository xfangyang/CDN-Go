<script setup lang="ts">
import type {
  CdnLineCandidateIP,
  CdnLineConfiguration,
  CdnLineMemberInput,
} from '#/api';

import { computed, ref, watch } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  fetchLineConfiguration,
  lineIPKey,
  lineMemberKey,
  lineValidationName,
  patchLineMembers,
  useSaveLineMembers,
} from '#/api';
import { $t } from '#/locales';
import { reasonMessage } from '#/utils/reason-message';
import { safeCdnRequestError } from '#/utils/request-error';

const config = ref<CdnLineConfiguration>();
const draft = ref<CdnLineMemberInput[]>([]);
const selectedLine = ref('DEFAULT');
const selectedCandidates = ref<string[]>([]);
const selectedMembers = ref<string[]>([]);
const weight = ref(1);
const error = ref('');
const access = useAccess();
const canManage = computed(() => access.hasAccessByCodes(['cdn:line:manage']));
const saveMembers = useSaveLineMembers();
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) void load();
    else {
      config.value = undefined;
      draft.value = [];
    }
  },
});
const frozen = computed(
  () =>
    new Set([
      ...(config.value?.candidates || [])
        .filter((c) => c.frozen)
        .map((row) => lineIPKey(row)),
      ...(config.value?.members || [])
        .filter((m) => m.frozen && m.configuration)
        .map((m) => lineIPKey(m.configuration!)),
    ]),
);
const shownMembers = computed(() =>
  draft.value.filter((row) => row.dnsLine === selectedLine.value),
);
const candidates = computed(() => {
  const joined = new Set(shownMembers.value.map((row) => lineIPKey(row)));
  return (config.value?.candidates || []).filter(
    (row) => !joined.has(lineIPKey(row)),
  );
});
const supported = computed(() =>
  (config.value?.targets || []).every((target) =>
    target.dnsLines?.includes(selectedLine.value),
  ),
);
const lineOptions = computed(() =>
  (config.value?.internalDnsLines || []).map((value) => ({
    label: value,
    value,
  })),
);
const candidateColumns = computed(() => [
  { key: 'ip', dataIndex: 'ip', title: $t('lines.ip') },
  { key: 'nodeName', dataIndex: 'nodeName', title: $t('lines.node') },
  { key: 'state', title: $t('lines.state') },
]);
const memberColumns = computed(() => [
  { key: 'ip', title: $t('lines.ip') },
  { key: 'role', title: $t('lines.role') },
  { key: 'weight', title: $t('lines.weight') },
  { key: 'backupDefault', title: $t('lines.backupDefault') },
  { key: 'enabled', title: $t('lines.enabled') },
  { key: 'state', title: $t('lines.state') },
]);
const candidateSelection = computed(() => ({
  selectedRowKeys: selectedCandidates.value,
  onChange: (keys: (number | string)[]) => {
    selectedCandidates.value = keys.map(String);
  },
  getCheckboxProps: (row: CdnLineCandidateIP) => ({
    disabled: !canManage.value || row.frozen,
  }),
}));
const memberSelection = computed(() => ({
  selectedRowKeys: selectedMembers.value,
  onChange: (keys: (number | string)[]) => {
    selectedMembers.value = keys.map(String);
  },
  getCheckboxProps: (row: CdnLineMemberInput) => ({ disabled: isFrozen(row) }),
}));
watch(selectedLine, () => {
  selectedCandidates.value = [];
  selectedMembers.value = [];
});
function isFrozen(row: CdnLineMemberInput) {
  return !canManage.value || frozen.value.has(lineIPKey(row));
}
function metadata(row: CdnLineMemberInput) {
  const candidate = config.value?.candidates?.find(
    (c) => lineIPKey(c) === lineIPKey(row),
  );
  const original = config.value?.members?.find(
    (m) =>
      m.configuration && lineMemberKey(m.configuration) === lineMemberKey(row),
  );
  return {
    ip: candidate?.ip || original?.ip,
    available: candidate?.available ?? original?.available,
  };
}
function accept(value: CdnLineConfiguration) {
  config.value = value;
  draft.value = (value.members || []).flatMap((m) =>
    m.configuration ? [{ ...m.configuration }] : [],
  );
  selectedCandidates.value = [];
  selectedMembers.value = [];
}
async function load() {
  drawer.setState({ loading: true, showConfirmButton: false });
  error.value = '';
  try {
    const { id } = drawer.getData<{ id: string }>();
    accept(await fetchLineConfiguration(id));
    drawer.setState({ showConfirmButton: canManage.value });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('lines.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
function add() {
  if (!canManage.value || !supported.value) return;
  const picked = new Set(selectedCandidates.value);
  draft.value = [
    ...draft.value,
    ...candidates.value
      .filter((c) => picked.has(lineIPKey(c)) && !c.frozen)
      .map((c) => ({
        nodeId: c.nodeId,
        nodeIpId: c.nodeIpId || '0',
        dnsLine: selectedLine.value,
        role: 'LINE_MEMBER_ROLE_PRIMARY' as const,
        backupDefault: false,
        weight: 1,
        enabled: true,
      })),
  ];
  selectedCandidates.value = [];
}
function patch(keys: string[], value: null | Partial<CdnLineMemberInput>) {
  if (!canManage.value) return;
  try {
    draft.value = patchLineMembers(
      draft.value,
      new Set(keys),
      value,
      frozen.value,
    );
    if (!value) selectedMembers.value = [];
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('lines.frozenHint');
  }
}
async function save() {
  const group = config.value?.group;
  if (!canManage.value || !group?.id || !group.revision) return;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    await saveMembers.mutateAsync({
      id: group.id,
      revision: group.revision,
      members: draft.value,
    });
    notification.success({ message: $t('lines.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = reasonMessage(error_, $t('lines.failed'));
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[96vw] lg:w-[1200px]"
    :title="$t('lines.configure')"
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="line-members-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <template v-if="config">
      <a-alert
        class="mb-3"
        type="info"
        :message="lineValidationName(config.group?.validationStatus)"
        :description="$t('lines.validationHint')"
        data-testid="line-validation"
      />
      <a-alert
        v-if="frozen.size > 0"
        class="mb-3"
        type="warning"
        :message="$t('lines.frozenHint')"
      />
      <a-space class="mb-3" wrap>
        <a-typography-text>{{ $t('lines.dnsLine') }}</a-typography-text>
        <a-select
          v-model:value="selectedLine"
          show-search
          class="w-56"
          :options="lineOptions"
          data-testid="line-dns-line"
        />
        <a-tag>{{ $t('lines.fallbackHint') }}</a-tag>
      </a-space>
      <a-alert
        v-if="!supported"
        class="mb-3"
        type="warning"
        :message="$t('lines.unsupported')"
      />
      <a-space
        v-for="target in config.targets"
        :key="target.rootDomainId"
        class="mb-3"
        wrap
      >
        <a-tag>{{ target.domain }} ({{ target.provider }})</a-tag>
        <a-typography-text>
          {{
            target.weights
              ? $t('lines.weightSupported')
              : $t('lines.ordinaryOnly')
          }}
        </a-typography-text>
      </a-space>
      <a-row :gutter="16">
        <a-col :xs="24" :lg="9">
          <a-card :title="$t('lines.notJoined')">
            <a-button
              class="mb-3"
              :disabled="
                !canManage || !supported || selectedCandidates.length === 0
              "
              data-testid="line-add"
              @click="add"
            >
              {{ $t('lines.add') }}
            </a-button>
            <a-table
              :data-source="candidates"
              :columns="candidateColumns"
              :row-key="lineIPKey"
              :row-selection="candidateSelection"
              :pagination="{ pageSize: 10 }"
              :scroll="{ x: 350 }"
              size="small"
              data-testid="line-candidates"
            >
              <template #bodyCell="{ column, record }">
                <template v-if="column.key === 'state'">
                  <a-tag>
                    {{
                      record.frozen
                        ? $t('lines.frozen')
                        : record.available
                          ? $t('lines.available')
                          : $t('lines.unavailable')
                    }}
                  </a-tag>
                </template>
              </template>
            </a-table>
          </a-card>
        </a-col>
        <a-col :xs="24" :lg="15">
          <a-card :title="$t('lines.joined')">
            <a-space class="mb-3" wrap>
              <a-popconfirm
                :title="$t('lines.removeConfirm')"
                @confirm="patch(selectedMembers, null)"
              >
                <a-button
                  danger
                  :disabled="!canManage || selectedMembers.length === 0"
                  data-testid="line-remove"
                >
                  {{ $t('lines.remove') }}
                </a-button>
              </a-popconfirm>
              <a-button
                :disabled="!canManage || selectedMembers.length === 0"
                @click="
                  patch(selectedMembers, { role: 'LINE_MEMBER_ROLE_PRIMARY' })
                "
              >
                {{ $t('lines.primary') }}
              </a-button>
              <a-button
                :disabled="!canManage || selectedMembers.length === 0"
                @click="
                  patch(selectedMembers, { role: 'LINE_MEMBER_ROLE_BACKUP' })
                "
              >
                {{ $t('lines.backup') }}
              </a-button>
              <a-button
                :disabled="!canManage || selectedMembers.length === 0"
                @click="patch(selectedMembers, { backupDefault: true })"
              >
                {{ $t('lines.setFallback') }}
              </a-button>
              <a-input-number
                v-model:value="weight"
                :min="1"
                :max="100"
                :precision="0"
                :aria-label="$t('lines.weight')"
              />
              <a-button
                :disabled="!canManage || selectedMembers.length === 0"
                @click="patch(selectedMembers, { weight })"
              >
                {{ $t('lines.setWeight') }}
              </a-button>
            </a-space>
            <a-table
              :data-source="shownMembers"
              :columns="memberColumns"
              :row-key="lineMemberKey"
              :row-selection="memberSelection"
              :pagination="{ pageSize: 10 }"
              :scroll="{ x: 650 }"
              size="small"
              data-testid="line-members"
            >
              <template #bodyCell="{ column, record }">
                <template v-if="column.key === 'ip'">
                  {{ metadata(record).ip }}
                </template>
                <template v-else-if="column.key === 'role'">
                  <a-select
                    :value="record.role"
                    :disabled="isFrozen(record)"
                    class="w-24"
                    :options="[
                      {
                        value: 'LINE_MEMBER_ROLE_PRIMARY',
                        label: $t('lines.primary'),
                      },
                      {
                        value: 'LINE_MEMBER_ROLE_BACKUP',
                        label: $t('lines.backup'),
                      },
                    ]"
                    @update:value="
                      (value: CdnLineMemberInput['role']) =>
                        patch([lineMemberKey(record)], { role: value })
                    "
                  />
                </template>
                <template v-else-if="column.key === 'weight'">
                  <a-input-number
                    :value="record.weight"
                    :disabled="isFrozen(record)"
                    :min="1"
                    :max="100"
                    :precision="0"
                    class="w-20"
                    @update:value="
                      (value: null | number | string) =>
                        patch([lineMemberKey(record)], {
                          weight: Number(value),
                        })
                    "
                  />
                </template>
                <template v-else-if="column.key === 'backupDefault'">
                  <a-switch
                    :checked="record.backupDefault"
                    :disabled="isFrozen(record)"
                    @update:checked="
                      (value: boolean) =>
                        patch([lineMemberKey(record)], { backupDefault: value })
                    "
                  />
                </template>
                <template v-else-if="column.key === 'enabled'">
                  <a-switch
                    :checked="record.enabled"
                    :disabled="isFrozen(record)"
                    @update:checked="
                      (value: boolean) =>
                        patch([lineMemberKey(record)], { enabled: value })
                    "
                  />
                </template>
                <template v-else-if="column.key === 'state'">
                  <a-tag>
                    {{
                      frozen.has(lineIPKey(record))
                        ? $t('lines.frozen')
                        : metadata(record).available
                          ? $t('lines.available')
                          : $t('lines.unavailable')
                    }}
                  </a-tag>
                </template>
              </template>
            </a-table>
          </a-card>
        </a-col>
      </a-row>
    </template>
  </Drawer>
</template>
