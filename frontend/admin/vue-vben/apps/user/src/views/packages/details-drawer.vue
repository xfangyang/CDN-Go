<script setup lang="ts">
import type { CheckoutChoice, CheckoutTarget } from './display';

import type { UpgradePackOffer } from '#/api';

import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { packageCanChange } from '@cdn/api';
import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  normalizeUserPackageName,
  useOwnedUpgradePacks,
  usePackagePurchaseOptions,
  useRenamePackage,
  useUpgradePackOffers,
  useUserDates,
  useUserPackage,
} from '#/api';
import { $t } from '#/locales';

import {
  dnsStatus,
  limitLabel,
  packageDisableReason,
  packageStatus,
  renewalChoices,
  reportPackageError,
  upgradePackType,
} from './display';
import PackageChangeAction from './package-change-action.vue';
import PackageChangeHistory from './package-change-history.vue';
import PackageListState from './package-list-state.vue';
import PackagePages from './package-pages.vue';

const emit = defineEmits<{ purchase: [target: CheckoutTarget] }>();

const dates = useUserDates();

const id = ref<string>();
const offersPage = ref(1);
const ownedPage = ref(1);
const packPageSize = 10;
const detail = useUserPackage(id);
const options = usePackagePurchaseOptions(id);
const offers = useUpgradePackOffers(id, offersPage, packPageSize);
const owned = useOwnedUpgradePacks(id, ownedPage, packPageSize);
const renaming = ref(false);
const saving = ref(false);
const renameError = ref('');
const rename = useRenamePackage();
const [RenameForm, form] = useVbenForm({
  schema: [
    {
      component: 'Input',
      componentProps: { 'data-testid': 'user-package-rename-name' },
      fieldName: 'name',
      label: $t('packages.packageName'),
      rules: 'required',
    },
  ],
  showDefaultActions: false,
});
const [Drawer, drawer] = useVbenDrawer({
  onBeforeClose: () => !saving.value,
  onOpenChange(open) {
    offersPage.value = 1;
    ownedPage.value = 1;
    id.value = open ? drawer.getData<{ id: string }>().id : undefined;
    renaming.value = false;
    renameError.value = '';
  },
  showConfirmButton: false,
});
const item = computed(() => detail.data.value);
const effective = computed(() => options.data.value?.effectiveSnapshot);
const nextResetAt = computed(() => options.data.value?.nextResetAt);
const renewal = computed(() => renewalChoices(options.data.value));
const limitFields = [
  'trafficQuotaBytes',
  'bandwidthLimitBps',
  'connectionLimit',
  'websiteLimit',
  'domainLimit',
  'rootDomainLimit',
  'nonstdPortLimit',
  'streamPortLimit',
  'certLimit',
] as const;
const featureFields = [
  'customCcAllowed',
  'websocket',
  'http3',
  'waf',
  'l2',
] as const;
const packColumns = [
  { dataIndex: 'name', title: $t('packages.pack') },
  { dataIndex: 'type', title: $t('packages.upgradeType') },
  { dataIndex: 'quantity', title: $t('packages.quantity') },
];
const offerColumns = [
  ...packColumns,
  { dataIndex: 'price', title: $t('packages.catalogPrice') },
  { dataIndex: 'action', title: $t('packages.actions') },
];
const ownedColumns = [
  ...packColumns,
  { dataIndex: 'expiresAt', title: $t('packages.expiresAt') },
];

function openCheckout(
  category: 'MARKETING_CATEGORY_RENEW' | 'MARKETING_CATEGORY_UPGRADE_PACK',
  choices: CheckoutChoice[],
) {
  const record = item.value;
  if (!record?.id || choices.length === 0 || renaming.value || saving.value)
    return;
  drawer.close();
  emit('purchase', {
    category,
    choices,
    id: record.id,
    name: record.name ?? '',
  });
}

function buyUpgrade(pack: UpgradePackOffer) {
  if (!pack.id) return;
  openCheckout('MARKETING_CATEGORY_UPGRADE_PACK', [
    {
      label: $t('packages.upgradeChoice', {
        name: pack.name ?? '',
        quantity: pack.quantity ?? '0',
        type: upgradePackType(pack.type),
      }),
      price: pack.price,
      value: pack.id,
    },
  ]);
}

async function openRename() {
  const record = item.value;
  if (!record?.id || saving.value) return;
  renameError.value = '';
  try {
    await form.resetForm();
    await form.setFieldValue('name', record.name ?? '');
    if (id.value === record.id) renaming.value = true;
  } catch (error) {
    renameError.value = reportPackageError(error, 'packages.renameFailed');
  }
}

function cancelRename() {
  renaming.value = false;
  renameError.value = '';
}

async function saveName() {
  const packageId = id.value;
  if (!packageId || saving.value) return;
  renameError.value = '';
  saving.value = true;
  try {
    const { valid } = await form.validate();
    if (!valid) return;
    const values = await form.getValues();
    const name = normalizeUserPackageName(values.name ?? '');
    await rename.mutateAsync({ id: packageId, name });
    cancelRename();
    notification.success({ message: $t('packages.renamed') });
  } catch (error) {
    renameError.value = reportPackageError(error, 'packages.renameFailed');
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Drawer
    class="w-[min(740px,100vw)]"
    :cancel-text="$t('packages.close')"
    :title="$t('packages.details')"
  >
    <PackageListState
      v-if="id"
      :empty="!item"
      :empty-text="$t('packages.emptyMine')"
      :failed="detail.isError.value"
      :loading="detail.isPending.value"
      test-id="user-package-detail"
      @retry="detail.refetch()"
    >
      <template v-if="item">
        <a-descriptions
          bordered
          size="small"
          :column="1"
          :title="item.name"
          data-testid="user-package-detail"
        >
          <a-descriptions-item :label="$t('packages.status')">
            {{ packageStatus(item.status) }}
            <a-tag v-for="reason in item.disableReasons" :key="reason">
              {{ packageDisableReason(reason) }}
            </a-tag>
          </a-descriptions-item>
          <a-descriptions-item label="CNAME">
            <code class="break-all">{{ item.cnameFqdn }}</code>
            <a-tag class="ml-2">{{ dnsStatus(item.dnsStatus) }}</a-tag>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('packages.expiresAt')">
            <time v-if="item.expiresAt" :datetime="item.expiresAt">
              {{ dates.format(item.expiresAt) }}
            </time>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('packages.usedBytes')">
            {{ item.usedBytes ?? '0' }}
          </a-descriptions-item>
          <a-descriptions-item
            v-if="item.currentMonthStart"
            :label="$t('packages.monthStart')"
          >
            {{ dates.format(item.currentMonthStart) }}
          </a-descriptions-item>
          <a-descriptions-item
            v-if="nextResetAt"
            :label="$t('packages.nextReset')"
          >
            <time :datetime="nextResetAt" data-testid="user-package-reset">
              {{ dates.format(nextResetAt) }}
            </time>
          </a-descriptions-item>
        </a-descriptions>
        <div class="my-4 flex flex-wrap items-center gap-2">
          <a-alert
            v-if="renameError"
            class="w-full"
            data-testid="user-package-rename-error"
            :message="renameError"
            type="error"
          />
          <div v-show="renaming" class="w-full">
            <RenameForm />
          </div>
          <a-space v-if="renaming">
            <a-button :disabled="saving" @click="cancelRename">
              {{ $t('packages.cancel') }}
            </a-button>
            <a-button
              data-testid="user-package-rename-save"
              :loading="saving"
              type="primary"
              @click="saveName"
            >
              {{ $t('packages.saveName') }}
            </a-button>
          </a-space>
          <a-button
            v-else
            :disabled="saving"
            data-testid="user-package-rename"
            @click="openRename"
          >
            {{ $t('packages.rename') }}
          </a-button>
          <PackageListState
            v-if="!renaming"
            :empty="false"
            empty-text=""
            :failed="options.isError.value"
            :loading="options.isPending.value"
            test-id="user-package-options"
            @retry="options.refetch()"
          >
            <a-space wrap>
              <a-button
                :disabled="renewal.length === 0 || saving"
                data-testid="user-package-renew"
                @click="openCheckout('MARKETING_CATEGORY_RENEW', renewal)"
              >
                {{ $t('packages.renew') }}
              </a-button>
            </a-space>
          </PackageListState>
        </div>
        <PackageChangeAction
          v-if="item.id && !renaming"
          :key="item.id"
          :id="item.id"
          :eligible="packageCanChange(item.status, item.disableReasons)"
          @saving="saving = $event"
        />
        <a-descriptions
          v-if="effective"
          bordered
          size="small"
          :column="1"
          :title="$t('packages.effectiveRights')"
        >
          <a-descriptions-item
            v-for="key in limitFields"
            :key="key"
            :label="$t(`packages.fields.${key}`)"
          >
            {{ limitLabel(effective[key]) }}
          </a-descriptions-item>
          <a-descriptions-item
            v-for="key in featureFields"
            :key="key"
            :label="$t(`packages.fields.${key}`)"
          >
            {{ $t(effective[key] ? 'packages.enabled' : 'packages.disabled') }}
          </a-descriptions-item>
        </a-descriptions>
        <PackageChangeHistory v-if="item.id" :key="item.id" :id="item.id" />
        <a-card class="mt-4" size="small" :title="$t('packages.upgradeOffers')">
          <template #extra>
            <a-button
              :loading="offers.isFetching.value"
              @click="offers.refetch()"
            >
              {{ $t('packages.refresh') }}
            </a-button>
          </template>
          <PackageListState
            :empty="!offers.data.value?.items.length"
            :empty-text="$t('packages.emptyUpgradeOffers')"
            :failed="offers.isError.value"
            :loading="offers.isPending.value"
            test-id="user-upgrade-offers"
            @retry="offers.refetch()"
          >
            <a-table
              size="small"
              row-key="id"
              :columns="offerColumns"
              :data-source="offers.data.value?.items ?? []"
              :pagination="false"
              :scroll="{ x: 580 }"
            >
              <template #bodyCell="{ column, record }">
                <template v-if="column.dataIndex === 'type'">
                  {{ upgradePackType(record.type) }}
                </template>
                <template v-else-if="column.dataIndex === 'price'">
                  {{ record.price }} USDT
                </template>
                <a-button
                  v-else-if="column.dataIndex === 'action'"
                  :disabled="renaming || saving"
                  data-testid="user-package-upgrade"
                  type="link"
                  @click="buyUpgrade(record)"
                >
                  {{ $t('packages.buyUpgrade') }}
                </a-button>
              </template>
            </a-table>
          </PackageListState>
          <PackagePages
            :page="offersPage"
            :page-size="packPageSize"
            :total="offers.data.value?.total ?? 0"
            @change="offersPage = $event"
          />
        </a-card>
        <a-card class="mt-4" size="small" :title="$t('packages.ownedUpgrades')">
          <template #extra>
            <a-button
              :loading="owned.isFetching.value"
              @click="owned.refetch()"
            >
              {{ $t('packages.refresh') }}
            </a-button>
          </template>
          <PackageListState
            :empty="!owned.data.value?.items.length"
            :empty-text="$t('packages.emptyUpgrades')"
            :failed="owned.isError.value"
            :loading="owned.isPending.value"
            test-id="user-package-owned-upgrades"
            @retry="owned.refetch()"
          >
            <a-table
              data-testid="user-package-owned-upgrades"
              size="small"
              row-key="id"
              :columns="ownedColumns"
              :data-source="owned.data.value?.items ?? []"
              :pagination="false"
              :scroll="{ x: 530 }"
            >
              <template #bodyCell="{ column, record }">
                <template v-if="column.dataIndex === 'type'">
                  {{ upgradePackType(record.type) }}
                </template>
                <template v-else-if="column.dataIndex === 'expiresAt'">
                  {{ record.expiresAt ? dates.format(record.expiresAt) : '' }}
                </template>
              </template>
            </a-table>
          </PackageListState>
          <PackagePages
            :page="ownedPage"
            :page-size="packPageSize"
            :total="owned.data.value?.total ?? 0"
            @change="ownedPage = $event"
          />
        </a-card>
      </template>
    </PackageListState>
  </Drawer>
</template>
