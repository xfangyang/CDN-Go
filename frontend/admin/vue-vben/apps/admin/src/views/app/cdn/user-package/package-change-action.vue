<script setup lang="ts">
import type {
  ChangeResult,
  PackageChangeReview,
  PackageChangeViolation,
} from '@cdn/api';
import type { cdnservicev1_PackageChangeTarget as Target } from '@cdn/api/cdn/admin';

import { computed, ref, shallowRef } from 'vue';

import {
  changedPackageViolations,
  formatPackageChangeAmount,
  packageChangeErrorKey,
  packageChangeFailure,
  packageChangeLabel,
  replacementPackageChangeQuote,
} from '@cdn/api';
import { Checkbox, notification } from 'ant-design-vue';

import {
  usePackageChangeAction,
  usePackageChangeTargets,
} from '#/api/composables/package-change';
import { $t } from '#/locales';

const props = defineProps<{
  blocked: boolean;
  eligible: boolean;
  id: string;
}>();
const emit = defineEmits<{
  editing: [active: boolean];
  saved: [];
  saving: [active: boolean];
}>();
const action = usePackageChangeAction(props.id);
const review = shallowRef<PackageChangeReview>();
const unresolved = shallowRef(action.pending());
const result = shallowRef<ChangeResult>();
const violations = shallowRef<PackageChangeViolation[]>([]);
const error = ref('');
const changed = ref(false);
const editing = ref(false);
const quoting = ref(false);
const saving = ref(false);
const waive = ref(false);
const page = ref(1);
const pageSize = 10;
const targetId = computed(() =>
  editing.value && !review.value ? props.id : undefined,
);
const targets = usePackageChangeTargets(targetId, page, pageSize);
const columns = [
  { dataIndex: 'name', title: $t('packageChange.name') },
  { dataIndex: 'mode', title: $t('packageChange.modeLabel') },
  { dataIndex: 'action', title: '' },
];
const amounts = [
  'remainingValue',
  'newCost',
  'difference',
  'chargedAmount',
  'refundedAmount',
  'termAmount',
] as const;

function clearReview() {
  review.value = undefined;
  violations.value = [];
  changed.value = false;
  error.value = '';
}

function open() {
  if (props.blocked) return;
  clearReview();
  result.value = undefined;
  page.value = 1;
  unresolved.value = action.pending();
  review.value = unresolved.value;
  editing.value = true;
  emit('editing', true);
  waive.value = review.value?.quote.waive ?? false;
}

function close() {
  clearReview();
  editing.value = false;
  emit('editing', false);
}

function report(error_: unknown, fallback: 'apply' | 'quote') {
  const failure = packageChangeFailure(error_);
  console.error('[PackageChange]', failure.status, failure.reason);
  return $t(packageChangeErrorKey(error_, fallback));
}

async function quote(target: Target) {
  if (
    !target.planId ||
    target.available !== true ||
    quoting.value ||
    saving.value
  )
    return;
  clearReview();
  quoting.value = true;
  try {
    const next = await action.quote(target.planId, waive.value);
    violations.value = next.violations;
    if (next.quote) {
      review.value = {
        quote: next.quote,
        targetName: target.name || target.planId,
      };
    }
  } catch (error_) {
    error.value = report(error_, 'quote');
  } finally {
    quoting.value = false;
  }
}

async function confirm() {
  const current = review.value;
  if (!current || saving.value) return;
  saving.value = true;
  emit('saving', true);
  error.value = '';
  try {
    result.value = await action.apply(current);
    unresolved.value = undefined;
    close();
    emit('saved');
    notification.success({ message: $t('packageChange.success') });
  } catch (error_) {
    const message = report(error_, 'apply');
    unresolved.value = action.pending();
    if (unresolved.value) {
      review.value = unresolved.value;
      return;
    }
    clearReview();
    try {
      const replacement = replacementPackageChangeQuote(error_, current);
      if (replacement) {
        violations.value = replacement.violations;
        if (replacement.quote) {
          review.value = {
            quote: replacement.quote,
            targetName: current.targetName,
          };
          changed.value = true;
        }
        return;
      }
      const refreshedViolations = changedPackageViolations(error_);
      if (refreshedViolations?.length) {
        violations.value = refreshedViolations;
        return;
      }
      error.value = message;
    } catch (metadataError) {
      console.error(
        '[PackageChange]',
        metadataError instanceof Error
          ? metadataError.message
          : 'INVALID_PACKAGE_CHANGE_METADATA',
      );
      error.value = $t('packageChange.errors.refreshQuote');
    }
  } finally {
    saving.value = false;
    emit('saving', false);
  }
}

function violationText(item: PackageChangeViolation) {
  const name = $t(packageChangeLabel('resource', item.code));
  return item.used !== undefined && item.limit !== undefined
    ? $t('packageChange.overLimit', {
        limit: item.limit,
        name,
        used: item.used,
      })
    : $t('packageChange.unsupported', { name });
}
</script>

<template>
  <div
    v-if="eligible || unresolved || editing || result"
    class="my-4 space-y-3"
  >
    <a-alert
      v-if="result"
      :message="$t('packageChange.success')"
      data-testid="admin-package-change-success"
      type="success"
    >
      <template #description>
        {{ $t('packageChange.orderId') }} {{ result.orderId }}
        <a-tag>
          {{ $t(packageChangeLabel('status', result.change?.status)) }}
        </a-tag>
      </template>
    </a-alert>
    <a-button
      v-if="!editing && (eligible || unresolved)"
      :disabled="blocked"
      data-testid="admin-package-change-open"
      @click="open"
    >
      {{ $t('packageChange.title') }}
    </a-button>
    <template v-if="editing">
      <a-alert
        v-if="error"
        :message="error"
        data-testid="admin-package-change-error"
        type="error"
      />
      <a-alert
        v-if="violations.length > 0"
        :message="$t('packageChange.violations')"
        data-testid="admin-package-change-violations"
        type="warning"
      >
        <template #description>
          <ul class="list-disc ps-5">
            <li v-for="(item, index) in violations" :key="index">
              {{ violationText(item) }}
            </li>
          </ul>
        </template>
      </a-alert>
      <template v-if="review">
        <a-alert
          v-if="changed"
          :message="$t('packageChange.changed')"
          data-testid="admin-package-change-updated"
          type="warning"
        />
        <a-alert
          v-if="unresolved"
          :message="$t('packageChange.pending')"
          data-testid="admin-package-change-pending"
          type="info"
        />
        <a-descriptions
          bordered
          :column="1"
          :title="$t('packageChange.quote')"
          data-testid="admin-package-change-quote"
          size="small"
        >
          <a-descriptions-item :label="$t('packageChange.name')">
            {{ review.targetName }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('packageChange.modeLabel')">
            {{ $t(packageChangeLabel('mode', review.quote.mode)) }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('packageChange.cycleLabel')">
            {{ $t(packageChangeLabel('cycle', review.quote.cycle)) }}
          </a-descriptions-item>
          <a-descriptions-item
            v-for="amount in amounts"
            :key="amount"
            :label="$t(`packageChange.${amount}`)"
          >
            {{ formatPackageChangeAmount(review.quote[amount]) }}
          </a-descriptions-item>
          <a-descriptions-item
            v-if="review.quote.waive"
            :label="$t('packageChange.waive')"
          >
            {{ $t('packageChange.waiveHint') }}
          </a-descriptions-item>
        </a-descriptions>
        <a-space wrap>
          <a-button v-if="!unresolved" :disabled="saving" @click="clearReview">
            {{ $t('packageChange.edit') }}
          </a-button>
          <a-button
            :loading="saving"
            data-testid="admin-package-change-confirm"
            type="primary"
            @click="confirm"
          >
            {{
              $t(
                unresolved
                  ? 'packageChange.retryApply'
                  : 'packageChange.confirm',
              )
            }}
          </a-button>
        </a-space>
      </template>
      <template v-else>
        <h3 class="font-medium">{{ $t('packageChange.targets') }}</h3>
        <Checkbox
          v-model:checked="waive"
          :disabled="quoting"
          data-testid="admin-package-change-waive"
          @change="clearReview"
        >
          {{ $t('packageChange.waive') }}
        </Checkbox>
        <a-alert
          v-if="quoting"
          :message="$t('packageChange.reviewing')"
          type="info"
        />
        <a-alert
          v-if="targets.isPending.value"
          :message="$t('packageChange.loading')"
          type="info"
        />
        <a-alert
          v-else-if="targets.isError.value"
          :message="$t(packageChangeErrorKey(targets.error.value, 'quote'))"
          type="error"
        >
          <template #action>
            <a-button @click="targets.refetch()">
              {{ $t('packageChange.retry') }}
            </a-button>
          </template>
        </a-alert>
        <a-table
          v-else
          :columns="columns"
          :data-source="targets.data.value?.items ?? []"
          data-testid="admin-package-change-targets"
          :loading="targets.isFetching.value"
          :pagination="{
            current: page,
            hideOnSinglePage: true,
            pageSize,
            showSizeChanger: false,
            total: targets.data.value?.total ?? 0,
          }"
          row-key="planId"
          size="small"
          @change="page = $event.current ?? 1"
        >
          <template #emptyText>
            <a-empty :description="$t('packageChange.noTargets')" />
          </template>
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'mode'">
              {{ $t(packageChangeLabel('mode', record.mode)) }}
            </template>
            <template v-else-if="column.dataIndex === 'action'">
              <a-button
                v-if="record.available === true"
                :disabled="quoting"
                :data-testid="`admin-package-change-quote-${record.planId}`"
                type="link"
                @click="quote(record)"
              >
                {{ $t('packageChange.choose') }}
              </a-button>
              <span v-else>
                {{
                  $t(
                    record.mode === 'NONE'
                      ? 'packageChange.unavailable'
                      : 'packageChange.switchUnavailable',
                  )
                }}
              </span>
            </template>
          </template>
        </a-table>
      </template>
      <a-button :disabled="quoting || saving" @click="close">
        {{ $t('packageChange.cancel') }}
      </a-button>
    </template>
  </div>
</template>
