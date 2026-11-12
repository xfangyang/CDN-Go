<script setup lang="ts">
import type { SoldPackageMode } from './display';

import type { CdnAdminUserPackage } from '#/api';

import { computed, ref } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';
import { formatDateTime } from '@vben/utils';

import { Checkbox, CheckboxGroup, notification } from 'ant-design-vue';

import {
  fetchUserPackage,
  useSyncUserPackage,
  useUserPackageStatus,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import {
  packageDisableReason,
  packageDNSStatus,
  packageStatus,
  snapshotFields,
  snapshotPrices,
} from './display';
import PackageExtension from './package-extension.vue';
import UsageAdjustment from './usage-adjustment.vue';

const emit = defineEmits<{ saved: [] }>();
const { hasAccessByCodes } = useAccess();
const mode = ref<SoldPackageMode>('detail');
const item = ref<CdnAdminUserPackage>();
const package_ = computed(() => item.value?.package);
const adjustingUsage = ref(false);
const showDetails = computed(
  () => mode.value === 'detail' && !adjustingUsage.value,
);
const canManageDetail = computed(
  () =>
    mode.value === 'detail' &&
    !!item.value?.revision &&
    !!package_.value?.id &&
    package_.value.status !== 'USER_PACKAGE_STATUS_DELETED' &&
    hasAccessByCodes(['cdn:user-package:manage']),
);
const savingDetail = ref(false);
const note = ref('');
const fields = ref<string[]>([]);
const loadError = ref('');
const actionError = ref('');
const status = useUserPackageStatus();
const sync = useSyncUserPackage();
let serial = 0;
let selected = '';

const [Drawer, drawer] = useVbenDrawer({
  onBeforeClose: () => !savingDetail.value,
  onConfirm: save,
  onOpenChange(open) {
    if (!open) {
      serial++;
      selected = '';
      item.value = undefined;
      adjustingUsage.value = false;
      return;
    }
    const data = drawer.getData<{ id: string; mode: SoldPackageMode }>();
    mode.value = data.mode;
    selected = data.id;
    note.value = '';
    fields.value = [];
    actionError.value = '';
    drawer.setState({ showConfirmButton: mode.value !== 'detail' });
    void load();
  },
});

function applyExtension(record: CdnAdminUserPackage) {
  item.value = record;
  emit('saved');
}

function refreshAfterAdjustment() {
  adjustingUsage.value = false;
  emit('saved');
  void load();
}

async function load() {
  const request = ++serial;
  item.value = undefined;
  loadError.value = '';
  actionError.value = '';
  drawer.setState({ loading: true });
  try {
    const result = await fetchUserPackage(selected);
    if (request === serial) item.value = result;
  } catch (error) {
    console.error(safeCdnRequestError(error));
    if (request === serial) loadError.value = $t('packages.loadFailed');
  } finally {
    if (request === serial) drawer.setState({ loading: false });
  }
}

function snapshotValue(value: boolean | number | string | undefined) {
  if (typeof value === 'boolean') {
    return $t(value ? 'packages.enabled' : 'cdn.disabled');
  }
  return value ?? '0';
}

async function save() {
  if (!item.value?.revision || !package_.value?.id || mode.value === 'detail')
    return;
  if (mode.value === 'disable' && !note.value.trim()) {
    actionError.value = $t('soldPackages.noteRequired');
    return;
  }
  if (mode.value === 'sync' && fields.value.length === 0) {
    actionError.value = $t('soldPackages.fieldsRequired');
    return;
  }
  const key = { id: package_.value.id, revision: item.value.revision };
  drawer.setState({
    confirmLoading: true,
    closable: false,
    closeOnClickModal: false,
    closeOnPressEscape: false,
  });
  actionError.value = '';
  try {
    await (mode.value === 'sync'
      ? sync.mutateAsync({ ...key, fields: fields.value })
      : status.mutateAsync({
          ...key,
          enabled: mode.value === 'enable',
          note: note.value.trim(),
        }));
    notification.success({ message: $t('packages.saved') });
    emit('saved');
    await drawer.close();
  } catch (error) {
    const failure = safeCdnRequestError(error);
    console.error(failure);
    actionError.value = failure.message || $t('packages.saveFailed');
  } finally {
    drawer.setState({
      confirmLoading: false,
      closable: true,
      closeOnClickModal: true,
      closeOnPressEscape: true,
    });
  }
}
</script>

<template>
  <Drawer
    class="w-[min(680px,100vw)]"
    :confirm-text="$t('soldPackages.confirm')"
    :title="
      $t(adjustingUsage ? 'soldPackages.usage.action' : `soldPackages.${mode}`)
    "
  >
    <a-alert
      v-if="loadError || actionError"
      class="mb-4"
      type="error"
      :message="loadError || actionError"
      data-testid="sold-package-drawer-error"
    >
      <template #action>
        <a-button @click="load()">{{ $t('cdn.retry') }}</a-button>
      </template>
    </a-alert>
    <template v-if="package_ && item">
      <a-descriptions bordered size="small" :column="1" :title="package_.name">
        <a-descriptions-item :label="$t('cdn.id')">
          {{ package_.id }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('packages.customer')">
          {{ item.userId }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('soldPackages.planId')">
          {{ package_.planId }}
        </a-descriptions-item>
        <a-descriptions-item :label="$t('cdn.status')">
          {{ packageStatus(package_.status) }}
          <a-tag v-for="reason in package_.disableReasons" :key="reason">
            {{ packageDisableReason(reason) }}
          </a-tag>
        </a-descriptions-item>
        <a-descriptions-item :label="$t('soldPackages.expiresAt')">
          <time v-if="package_.expiresAt" :datetime="package_.expiresAt">
            {{ formatDateTime(package_.expiresAt) }}
          </time>
        </a-descriptions-item>
        <a-descriptions-item label="CNAME">
          <code>{{ package_.cnameFqdn }}</code>
        </a-descriptions-item>
        <a-descriptions-item :label="$t('soldPackages.dnsStatus')">
          {{ packageDNSStatus(package_.dnsStatus) }}
          <div v-if="item.lastDnsError" class="text-muted-foreground">
            {{ item.lastDnsError }}
          </div>
        </a-descriptions-item>
        <a-descriptions-item
          v-if="item.adminStopNote"
          :label="$t('soldPackages.note')"
        >
          {{ item.adminStopNote }}
        </a-descriptions-item>
      </a-descriptions>
      <template v-if="mode === 'detail'">
        <a-descriptions class="my-4" bordered size="small" :column="1">
          <a-descriptions-item :label="$t('soldPackages.usedBytes')">
            <span data-testid="sold-package-used-bytes">
              {{ package_.usedBytes ?? '0' }}
            </span>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('soldPackages.usage.monthStart')">
            <time
              v-if="package_.currentMonthStart"
              :datetime="package_.currentMonthStart"
              data-testid="sold-package-month-start"
            >
              {{ formatDateTime(package_.currentMonthStart) }}
            </time>
          </a-descriptions-item>
        </a-descriptions>
        <a-button
          v-if="canManageDetail && showDetails"
          :disabled="savingDetail"
          data-testid="package-usage-open"
          @click="adjustingUsage = true"
        >
          {{ $t('soldPackages.usage.action') }}
        </a-button>
        <UsageAdjustment
          v-if="canManageDetail && adjustingUsage"
          :record="item"
          @cancel="adjustingUsage = false"
          @reload="load()"
          @saved="refreshAfterAdjustment"
          @saving="savingDetail = $event"
        />
      </template>
      <PackageExtension
        v-if="canManageDetail && showDetails"
        :record="item"
        @extended="applyExtension"
        @reload="load()"
        @saving="savingDetail = $event"
      />
      <template v-if="showDetails">
        <a-descriptions class="my-4" bordered size="small" :column="1">
          <a-descriptions-item :label="$t('packages.lineGroupId')">
            {{ item.lineGroupId }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('packages.backupLineGroupId')">
            {{ item.backupLineGroupId || $t('packages.none') }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('packages.rootDomainId')">
            {{ item.rootDomain }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('soldPackages.lineFqdn')">
            <code>{{ item.lineFqdn }}</code>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('soldPackages.startedAt')">
            {{ package_.startedAt }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('soldPackages.cleanupAt')">
            {{ package_.cnameDeleteAfter }}
          </a-descriptions-item>
        </a-descriptions>
        <a-descriptions
          bordered
          size="small"
          :column="1"
          :title="$t('soldPackages.snapshot')"
        >
          <a-descriptions-item
            v-for="field in snapshotFields"
            :key="field"
            :label="$t(`packages.${field}`)"
          >
            {{
              snapshotValue(
                package_.snapshot?.[field] ??
                  (snapshotFields.indexOf(field) >= 8 ? false : 0),
              )
            }}
          </a-descriptions-item>
          <a-descriptions-item
            v-for="field in snapshotPrices"
            :key="field"
            :label="$t(`packages.${field}`)"
          >
            {{ package_.snapshot?.[field] ?? $t('packages.none') }}
          </a-descriptions-item>
        </a-descriptions>
      </template>
      <template v-else-if="mode !== 'detail'">
        <p class="text-muted-foreground my-4">
          {{ $t(`soldPackages.${mode}Hint`) }}
        </p>
        <a-form-item
          v-if="mode === 'disable'"
          :label="$t('soldPackages.note')"
          required
        >
          <a-textarea
            v-model:value="note"
            :maxlength="512"
            :rows="3"
            data-testid="sold-package-stop-note"
          />
        </a-form-item>
        <CheckboxGroup
          v-if="mode === 'sync'"
          v-model:value="fields"
          class="flex flex-col gap-2"
          data-testid="sold-package-sync-fields"
        >
          <Checkbox v-for="field in snapshotFields" :key="field" :value="field">
            {{ $t(`packages.${field}`) }}
          </Checkbox>
        </CheckboxGroup>
      </template>
    </template>
  </Drawer>
</template>
