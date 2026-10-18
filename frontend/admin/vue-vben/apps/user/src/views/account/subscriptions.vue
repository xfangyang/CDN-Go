<script setup lang="ts">
import type { UserSubscription } from '#/api';

import { onBeforeUnmount, ref, watch } from 'vue';

import { Page } from '@vben/common-ui';

import { saveUserSubscription, useSubscriptions } from '#/api';
import { SubscriptionController } from '#/api/composables/subscription-controller';
import { $t } from '#/locales';

const query = useSubscriptions();
const rows = ref<UserSubscription[]>([]);
const busy = ref<Record<string, boolean>>({});
const errors = ref<Record<string, unknown>>({});
const saved = ref('');
const controller = new SubscriptionController(
  saveUserSubscription,
  (r, b, e) => {
    rows.value = r;
    busy.value = b;
    errors.value = e;
  },
);
watch(
  query.data,
  (data) => {
    if (data) controller.load(data.items || [], true);
  },
  { immediate: true },
);
onBeforeUnmount(() => controller.dispose());
async function change(
  row: UserSubscription,
  key: 'emailEnabled' | 'smsEnabled',
  value: boolean,
) {
  saved.value = '';
  try {
    await controller.change(row.messageType || '', key, value);
    saved.value = $t('system.consentSaved');
  } catch (error) {
    console.error(
      error instanceof Error
        ? new Error(error.message)
        : new Error('SUBSCRIPTION_SAVE_FAILED'),
    );
  }
}
async function retry(row: UserSubscription) {
  try {
    const result = await query.refetch();
    if (result.error) throw result.error;
    controller.load(result.data?.items || [], true);
    await controller.retry(row.messageType || '');
    saved.value = $t('system.consentSaved');
  } catch (error) {
    console.error(
      error instanceof Error
        ? new Error(error.message)
        : new Error('SUBSCRIPTION_SAVE_FAILED'),
    );
  }
}
const columns = [
  { key: 'type', title: $t('system.fields.type'), dataIndex: 'messageType' },
  { key: 'email', title: $t('system.email') },
  { key: 'sms', title: $t('system.sms') },
];
</script>
<template>
  <Page auto-content-height>
    <a-card
      :title="$t('system.subscriptions')"
      data-testid="user-subscriptions"
    >
      <a-alert type="info" :message="$t('system.consentHint')" />
      <a-alert
        v-if="query.isPending.value"
        type="info"
        :message="$t('system.loading')"
        data-testid="subscriptions-loading"
      />
      <a-alert
        v-else-if="query.isError.value"
        type="error"
        :message="$t('system.failed')"
        data-testid="subscriptions-error"
      >
        <template #action>
          <a-button @click="query.refetch()">
            {{ $t('system.retry') }}
          </a-button>
        </template>
      </a-alert>
      <a-alert
        v-if="saved"
        type="success"
        :message="saved"
        data-testid="subscriptions-saved"
      />
      <a-table
        v-if="query.data.value"
        :columns="columns"
        :data-source="rows"
        :pagination="false"
        row-key="messageType"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'type'">
            {{
              $t(
                `system.types.${record.messageType.replace(
                  'MESSAGE_TYPE_',
                  '',
                )}`,
              )
            }}<a-alert
              v-if="errors[record.messageType]"
              type="error"
              :message="$t('system.failed')"
            >
              <template #action>
                <a-button
                  data-testid="subscription-retry"
                  @click="retry(record)"
                >
                  {{ $t('system.retry') }}
                </a-button>
              </template>
            </a-alert>
          </template>
          <template v-else-if="column.key === 'email'">
            <a-checkbox
              :checked="record.emailEnabled"
              :data-testid="`subscription-email-${record.messageType}`"
              @change="change(record, 'emailEnabled', $event.target.checked)"
            >
              {{ $t('system.email') }}
            </a-checkbox>
            <a-tag :data-testid="`delivery-email-${record.messageType}`">
              {{
                busy[record.messageType]
                  ? $t('system.saving')
                  : record.emailDeliverable
                    ? $t('system.deliverable')
                    : $t(
                        `system.reasons.${
                          record.emailReason || 'UNSUBSCRIBED'
                        }`,
                      )
              }}
            </a-tag>
          </template>
          <template v-else-if="column.key === 'sms'">
            <a-checkbox
              :checked="record.smsEnabled"
              :data-testid="`subscription-sms-${record.messageType}`"
              @change="change(record, 'smsEnabled', $event.target.checked)"
            >
              {{ $t('system.sms') }}
            </a-checkbox>
            <a-tag>
              {{
                busy[record.messageType]
                  ? $t('system.saving')
                  : record.smsDeliverable
                    ? $t('system.deliverable')
                    : $t(
                        `system.reasons.${
                          record.smsReason || 'CHANNEL_UNAVAILABLE'
                        }`,
                      )
              }}
            </a-tag>
          </template>
        </template>
      </a-table>
    </a-card>
  </Page>
</template>
