<script setup lang="ts">
import { computed, ref } from 'vue';

import { useAccess } from '@vben/access';
import { Page } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  licenseDate,
  licenseModeColor,
  licenseModeName,
  useCheckMasterLicense,
  useMasterLicense,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueLabel } from '#/utils/value-label';

import ActivateLicense from './activate.vue';

const state = useMasterLicense();
const check = useCheckMasterLicense();
const { hasAccessByCodes } = useAccess();
const canManage = computed(() => hasAccessByCodes(['cdn:license:manage']));
const checkError = ref(false);
async function checkNow() {
  checkError.value = false;
  try {
    await check.mutateAsync();
    notification.success({ message: $t('license.checked') });
  } catch (error) {
    console.warn('License check failed', safeCdnRequestError(error));
    checkError.value = true;
    notification.error({ message: $t('license.failed') });
  } finally {
    await state.refetch();
  }
}
</script>
<template>
  <Page auto-content-height>
    <a-card :title="$t('license.title')" data-testid="master-license">
      <a-alert
        v-if="state.isPending.value"
        type="info"
        :message="$t('license.loading')"
        data-testid="license-loading"
      />
      <a-alert
        v-else-if="state.isError.value"
        type="error"
        :message="$t('license.failed')"
        data-testid="license-load-error"
      >
        <template #action>
          <a-button data-testid="license-retry" @click="state.refetch()">
            {{ $t('license.retry') }}
          </a-button>
        </template>
      </a-alert>
      <template v-else-if="state.data.value">
        <a-space class="mb-4">
          <a-tag
            :color="licenseModeColor(state.data.value.runtime?.mode)"
            data-testid="license-mode"
          >
            {{
              $t(
                `license.modes.${licenseModeName(state.data.value.runtime?.mode)}`,
              )
            }}
          </a-tag>
          <a-button data-testid="license-refresh" @click="state.refetch()">
            {{ $t('license.refresh') }}
          </a-button>
          <a-button
            v-if="canManage"
            :loading="check.isPending.value"
            data-testid="license-check"
            @click="checkNow"
          >
            {{ $t('license.check') }}
          </a-button>
        </a-space>
        <a-alert
          v-if="checkError"
          type="error"
          :message="$t('license.failed')"
          data-testid="license-check-error"
        />
        <a-alert
          v-if="!state.data.value.verificationKeyConfigured"
          type="warning"
          :message="$t('license.keyMissing')"
          data-testid="license-key-missing"
        />
        <a-alert
          v-if="
            !state.data.value.licenseId || state.data.value.licenseId === '0'
          "
          type="info"
          :message="$t('license.empty')"
          data-testid="license-empty"
        />
        <a-descriptions bordered :column="1" class="my-4">
          <a-descriptions-item :label="$t('license.reason')">
            {{
              valueLabel('licenseReason', state.data.value.runtime?.reason) ||
              '—'
            }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.deployment')">
            {{ state.data.value.deploymentId }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.center')">
            {{ state.data.value.centerUrl }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.customer')">
            {{ state.data.value.customerName || '—' }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.licenseId')">
            {{ state.data.value.licenseId || '—' }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.boundIP')">
            {{ state.data.value.boundIp || '—' }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.nodeLimit')">
            {{ state.data.value.nodeLimit ?? '—' }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.features')">
            {{ state.data.value.features?.join(', ') || '—' }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.validFrom')">
            {{
              licenseDate(state.data.value.validFrom, state.data.value.timeZone)
            }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.expires')">
            {{
              licenseDate(state.data.value.expiresAt, state.data.value.timeZone)
            }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.grace')">
            {{ state.data.value.graceDays ?? '—' }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.lease')">
            {{
              licenseDate(
                state.data.value.offlineLeaseUntil,
                state.data.value.timeZone,
              )
            }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.issued')">
            {{
              licenseDate(state.data.value.issuedAt, state.data.value.timeZone)
            }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.checkedAt')">
            {{
              licenseDate(
                state.data.value.lastCheckedAt,
                state.data.value.timeZone,
              )
            }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('license.lastError')">
            {{ state.data.value.lastError || '—' }}
          </a-descriptions-item>
        </a-descriptions>
        <ActivateLicense v-if="canManage" @changed="state.refetch()" />
      </template>
    </a-card>
  </Page>
</template>
