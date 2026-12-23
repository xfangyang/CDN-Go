<script setup lang="ts">
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  nodeActionName,
  nodeOperationIsCurrent,
  nodeOperationPhaseName,
  nodeOperationStatusColor,
  nodeOperationStatusName,
  useCdnNodeOperation,
  useResumeCdnNodeOperation,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';
import { valueLabel } from '#/utils/value-label';

import { canResumeNodeOperation } from './lifecycle-form';

const nodeId = ref('');
const resumeError = ref('');
const resumeRequest = useResumeCdnNodeOperation();
let resumeTarget: { nodeId: string; operationId: string } | undefined;
const open = ref(false);
const expectedOperationId = ref('');
const state = useCdnNodeOperation(nodeId, open, expectedOperationId);
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(value) {
    const data = value
      ? drawer.getData<{ expectedOperationId?: string; nodeId: string }>()
      : undefined;
    nodeId.value = data?.nodeId ?? '';
    expectedOperationId.value = data?.expectedOperationId ?? '';
    open.value = value;
    resumeError.value = '';
    resumeTarget = undefined;
  },
});
async function refresh() {
  if (!open.value || !nodeId.value) return;
  const result = await state.refetch();
  if (result.error) console.error(safeCdnRequestError(result.error));
}
function prepareResume() {
  const operationId = state.data.value?.id;
  resumeTarget = operationId
    ? { nodeId: nodeId.value, operationId }
    : undefined;
}
async function resume() {
  if (!resumeTarget) return;
  resumeError.value = '';
  try {
    await resumeRequest.mutateAsync(resumeTarget);
    notification.success({ message: $t('lifecycle.resumed') });
  } catch (error) {
    console.error(safeCdnRequestError(error));
    resumeError.value = $t('lifecycle.resumeFailed');
  } finally {
    await refresh();
  }
}
</script>
<template>
  <Drawer class="w-[700px]" :title="$t('lifecycle.progress')">
    <a-alert
      v-if="
        state.isPending.value ||
        (!state.isError.value &&
          !nodeOperationIsCurrent(state.data.value, expectedOperationId))
      "
      type="info"
      :message="$t('lifecycle.loading')"
      data-testid="lifecycle-loading"
    />
    <a-spin :spinning="state.isFetching.value" data-testid="lifecycle-spinner">
      <a-alert
        v-if="state.isError.value"
        type="error"
        :message="$t('nodes.failed')"
        data-testid="lifecycle-load-error"
      >
        <template #action>
          <a-button data-testid="lifecycle-load-retry" @click="refresh">
            {{ $t('cdn.retry') }}
          </a-button>
        </template>
      </a-alert>
      <template
        v-else-if="
          state.data.value &&
          nodeOperationIsCurrent(state.data.value, expectedOperationId)
        "
      >
        <a-button class="mb-4" data-testid="lifecycle-refresh" @click="refresh">
          {{ $t('publish.refresh') }}
        </a-button>
        <a-empty
          v-if="!state.data.value.id"
          :description="$t('lifecycle.empty')"
          data-testid="lifecycle-empty"
        />
        <template v-else>
          <a-tag
            :color="nodeOperationStatusColor(state.data.value.status)"
            data-testid="lifecycle-status"
          >
            {{ nodeOperationStatusName(state.data.value.status) }}
          </a-tag>
          <a-alert
            v-if="state.data.value.status === 'DONE'"
            type="success"
            :message="$t('lifecycle.completed')"
            data-testid="lifecycle-completed"
            class="my-4"
          />
          <a-alert
            v-else
            type="info"
            :message="$t('lifecycle.pendingHelp')"
            class="my-4"
          />
          <a-alert
            v-if="
              state.data.value.lastError && state.data.value.status !== 'DONE'
            "
            type="warning"
            :message="valueLabel('nodeWaiting', state.data.value.lastError)"
            data-testid="lifecycle-error"
            class="my-4"
          />
          <a-alert
            v-if="resumeError"
            type="error"
            :message="resumeError"
            data-testid="lifecycle-resume-error"
            class="my-4"
          />
          <template v-if="canResumeNodeOperation(state.data.value)">
            <a-alert
              type="warning"
              :message="$t('lifecycle.resumeHelp')"
              class="my-4"
            />
            <a-popconfirm
              :title="$t('lifecycle.confirmResume')"
              @confirm="resume"
            >
              <a-button
                v-access:code="['cdn:node:manage']"
                :loading="resumeRequest.isPending.value"
                data-testid="lifecycle-resume"
                class="mb-4"
                @click="prepareResume"
              >
                {{ $t('lifecycle.resume') }}
              </a-button>
            </a-popconfirm>
          </template>
          <a-descriptions bordered :column="1">
            <a-descriptions-item :label="$t('lifecycle.operationId')">
              {{ state.data.value.id }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('cdn.id')">
              {{ state.data.value.nodeId }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('cdn.actions')">
              {{ nodeActionName(state.data.value.action) }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('lifecycle.phase')">
              <span data-testid="lifecycle-phase">{{
                nodeOperationPhaseName(state.data.value.phase)
              }}</span>
            </a-descriptions-item>
            <a-descriptions-item
              v-if="state.data.value.oldNodeId"
              :label="$t('lifecycle.oldNode')"
            >
              {{ state.data.value.oldNodeId }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('publish.desired')">
              {{ state.data.value.desiredVersion ?? '—' }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('lifecycle.taskId')">
              {{ state.data.value.taskId || '—' }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('lifecycle.firewall')">
              {{
                state.data.value.firewallStatus ||
                $t('lifecycle.firewallUnreported')
              }}
            </a-descriptions-item>
          </a-descriptions>
        </template>
      </template>
    </a-spin>
  </Drawer>
</template>
