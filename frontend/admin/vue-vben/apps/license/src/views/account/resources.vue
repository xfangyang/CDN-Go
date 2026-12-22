<script setup lang="ts">
import type { License, StoreOrder } from '#/api';

import { onBeforeUnmount, ref } from 'vue';
import { useRouter } from 'vue-router';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { formatDateTime } from '@vben/utils';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  cancelStoreOrder,
  claimStoreCode,
  fetchStoreResource,
  PaginationQuery,
  proofStoreOrder,
  storeApi,
} from '#/api';
import { $t } from '#/locales';

import { actionColumn, columnWidth } from '../columns';
import { formatCell } from '../seller/format';
import BindingDrawer from './binding-drawer.vue';

const props = defineProps<{ resource: 'licenses' | 'orders' }>();
const router = useRouter();
const bindingManagement = ref<InstanceType<typeof BindingDrawer>>();
const error = ref(false);
const empty = ref(false);
const selected = ref<StoreOrder>();
const license = ref<License>();
const code = ref('');
const expires = ref('');
const busy = ref(false);
const key = ref(crypto.randomUUID());
let generation = 0;
let panelOpen = false;
function clearDetails() {
  generation++;
  code.value = '';
  expires.value = '';
  selected.value = undefined;
  license.value = undefined;
  busy.value = false;
}
onBeforeUnmount(clearDetails);
const fields =
  props.resource === 'orders'
    ? [
        'id',
        'number',
        'kind',
        'status',
        'amountDue',
        'network',
        'walletAddress',
        'licenseId',
        'createdAt',
      ]
    : [
        'id',
        'status',
        'durationDays',
        'nodeLimit',
        'features',
        'validFrom',
        'expiresAt',
        'bound',
      ];
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    maxHeight: 640,
    pagerConfig: { pageSize: 10 },
    columns: [
      ...fields.map((field) => ({
        field,
        title: $t(`store.${field}`),
        minWidth: columnWidth(field),
        formatter:
          field.endsWith('At') || field === 'validFrom'
            ? 'formatDateTime'
            : ({ cellValue }: { cellValue: unknown }) =>
                formatCell(field, cellValue),
      })),
      actionColumn(props.resource === 'orders' ? 100 : 200),
    ],
    proxyConfig: {
      ajax: {
        query: async ({
          page,
        }: {
          page: { currentPage: number; pageSize: number };
        }) => {
          error.value = false;
          try {
            const result = await fetchStoreResource(
              props.resource,
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                orderBy: ['-id'],
              }),
            );
            empty.value = !result.items?.length;
            return result;
          } catch (error_) {
            console.error('[StoreList]', error_);
            error.value = true;
            throw error_;
          }
        },
      },
    },
  },
});
const [ProofForm, proofForm] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'transactionHash',
      component: 'Input',
      label: $t('store.transactionHash'),
      rules: 'required',
      componentProps: { 'data-testid': 'store-proof-hash', maxlength: 64 },
    },
  ],
});
const [Drawer, drawer] = useVbenDrawer({
  title: $t('store.orderDetails'),
  footer: false,
  onOpenChange: (open) => {
    // Only an actual open-to-closed transition invalidates an in-flight request.
    if (!open && panelOpen) clearDetails();
    panelOpen = open;
  },
});
async function detail(id: string) {
  clearDetails();
  const request = generation;
  drawer.setState({ loading: true });
  drawer.open();
  code.value = '';
  expires.value = '';
  key.value = crypto.randomUUID();
  try {
    const order = await storeApi.storeOrderService.Get({ id });
    const associated =
      order.licenseId && order.licenseId !== '0'
        ? await storeApi.storeLicenseService.Get({ id: order.licenseId })
        : undefined;
    if (request !== generation) return;
    selected.value = order;
    license.value = associated;
    await proofForm.resetForm();
  } catch (error_) {
    console.error('[StoreOrderDetail]', error_);
    notification.error({ message: $t('seller.failed') });
  } finally {
    if (request === generation) drawer.setState({ loading: false });
  }
}
async function action(kind: 'cancel' | 'claim' | 'proof' | 'reclaim') {
  if (!selected.value?.id) return;
  const request = generation;
  busy.value = true;
  try {
    const id = selected.value.id;
    if (kind === 'proof') {
      const validation = await proofForm.validate();
      if (!validation.valid) return;
      const v = await proofForm.getValues();
      const result = await proofStoreOrder(id, v.transactionHash, key.value);
      if (request !== generation) return;
      selected.value = result;
    } else if (kind === 'cancel') {
      const result = await cancelStoreOrder(id, key.value);
      if (request !== generation) return;
      selected.value = result;
    } else {
      const result = await claimStoreCode(id, kind === 'reclaim');
      if (request !== generation) return;
      code.value =
        (result.activationCode || '').match(/.{1,6}/g)?.join('-') || '';
      expires.value = result.expiresAt || '';
    }
    key.value = crypto.randomUUID();
    await grid.reload();
    notification.success({ message: $t('seller.success') });
  } catch (error_) {
    console.error('[StoreOrderAction]', error_);
    notification.error({ message: $t('seller.failed') });
  } finally {
    if (request === generation) busy.value = false;
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-card :title="$t(`store.${resource}`)" :data-testid="`store-${resource}`">
      <a-space class="mb-4">
        <RouterLink to="/account/purchase">
          {{ $t('store.purchase') }}
        </RouterLink>
        <a-button data-testid="store-refresh" @click="grid.reload()">
          {{ $t('seller.refresh') }}
        </a-button>
      </a-space>
      <a-alert
        v-if="error"
        type="error"
        :message="$t('seller.failed')"
        data-testid="store-list-error"
      >
        <template #action>
          <a-button @click="grid.reload()">
            {{ $t('seller.retry') }}
          </a-button>
        </template>
      </a-alert>
      <Grid>
        <template #empty>
          <a-empty
            v-if="empty && !error"
            :description="$t('seller.empty')"
            data-testid="store-list-empty"
          />
        </template>
        <template #actions="{ row }">
          <a-button
            v-if="resource === 'licenses'"
            class="mx-0.5"
            size="small"
            :data-testid="`store-binding-${row.id}`"
            @click="bindingManagement?.open(row.id)"
          >
            {{ $t('store.binding.title') }}
          </a-button>
          <a-button
            v-if="resource === 'orders'"
            size="small"
            :data-testid="`store-order-${row.id}`"
            @click="detail(row.id)"
          >
            {{ $t('store.details') }}
          </a-button>
          <a-button
            v-else-if="row.status !== 'LICENSE_STATUS_REVOKED'"
            class="mx-0.5"
            size="small"
            @click="
              router.push({
                path: '/account/purchase',
                query: { license: row.id },
              })
            "
          >
            {{ $t('store.renew') }}
          </a-button>
        </template>
      </Grid>
    </a-card>
    <Drawer>
      <template v-if="selected">
        <a-descriptions :column="1" bordered class="mb-4 break-all">
          <a-descriptions-item
            v-for="field in [
              'number',
              'kind',
              'status',
              'nodeLimit',
              'durationDays',
              'features',
              'currency',
              'network',
              'walletAddress',
              'amountDue',
              'amountReceived',
              'transactionHash',
              'reason',
              'licenseId',
            ]"
            :key="field"
            :label="$t(`store.${field}`)"
          >
            {{ formatCell(field, selected[field as keyof StoreOrder]) }}
          </a-descriptions-item>
        </a-descriptions>
        <template v-if="selected.status === 'AWAITING_TRANSFER'">
          <ProofForm />
          <a-popconfirm
            :ok-text="$t('seller.confirm')"
            :cancel-text="$t('seller.cancel')"
            :title="$t('store.confirmProof')"
            @confirm="action('proof')"
          >
            <a-button
              class="mr-2"
              type="primary"
              :loading="busy"
              data-testid="store-proof-submit"
            >
              {{ $t('store.submitProof') }}
            </a-button>
          </a-popconfirm>
          <a-popconfirm
            :ok-text="$t('seller.confirm')"
            :cancel-text="$t('seller.cancel')"
            :title="$t('store.confirmCancel')"
            @confirm="action('cancel')"
          >
            <a-button danger :loading="busy" data-testid="store-cancel-order">
              {{ $t('seller.cancel') }}
            </a-button>
          </a-popconfirm>
        </template>
        <a-space
          v-if="
            selected.status === 'APPROVED' &&
            license?.status === 'LICENSE_STATUS_ACTIVE' &&
            !license.bound
          "
          class="mt-4"
        >
          <a-button
            :loading="busy"
            data-testid="store-claim"
            @click="action('claim')"
          >
            {{ $t('store.claim') }}
          </a-button>
          <a-popconfirm
            :ok-text="$t('seller.confirm')"
            :cancel-text="$t('seller.cancel')"
            :title="$t('store.reclaimWarning')"
            @confirm="action('reclaim')"
          >
            <a-button danger :loading="busy" data-testid="store-reclaim">
              {{ $t('store.reclaim') }}
            </a-button>
          </a-popconfirm>
        </a-space>
        <a-alert
          v-if="code"
          type="success"
          :message="$t('store.codeOnce')"
          class="mt-4"
        >
          <template #description>
            <p class="break-all font-mono" data-testid="store-activation-code">
              {{ code }}
            </p>
            <p>
              {{ expires ? formatDateTime(expires) : '' }}
            </p>
          </template>
        </a-alert>
      </template>
    </Drawer>
    <BindingDrawer ref="bindingManagement" @changed="grid.reload()" />
  </Page>
</template>
