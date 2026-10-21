<script setup lang="ts">
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  publicationStatusColor,
  publicationStatusName,
  useConfigPublication,
  useRetryConfigPublication,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const nodeId = ref('');
const open = ref(false);
const state = useConfigPublication(nodeId, open);
const retry = useRetryConfigPublication();
const [Drawer, drawer] = useVbenDrawer({
  showConfirmButton: false,
  onOpenChange(value) {
    nodeId.value = value ? drawer.getData<{ nodeId: string }>().nodeId : '';
    open.value = value;
  },
});
async function refresh() {
  const result = await state.refetch();
  if (result.error) console.error(safeCdnRequestError(result.error));
}
async function republish() {
  try {
    await retry.mutateAsync(nodeId.value);
    notification.success({ message: $t('publish.queued') });
  } catch (error) {
    console.error(safeCdnRequestError(error));
    notification.error({ message: $t('publish.failed') });
  } finally {
    await refresh();
  }
}
</script>
<template>
  <Drawer class="w-[680px]" :title="$t('publish.title')">
    <a-alert
      v-if="state.isPending.value"
      type="info"
      :message="$t('publish.loading')"
      data-testid="publish-loading"
    />
    <a-spin :spinning="state.isFetching.value" data-testid="publish-spinner">
      <a-alert
        v-if="state.isError.value"
        type="error"
        :message="$t('publish.failed')"
        data-testid="publish-error"
      >
        <template #action>
          <a-button data-testid="publish-load-retry" @click="refresh">
            {{ $t('cdn.retry') }}
          </a-button>
        </template>
      </a-alert>
      <template v-else-if="state.data.value">
        <a-space class="mb-4">
          <a-tag
            :color="publicationStatusColor(state.data.value.status)"
            data-testid="publish-status"
          >
            {{ publicationStatusName(state.data.value.status) }}
          </a-tag>
          <a-button data-testid="publish-refresh" @click="refresh">
            {{ $t('publish.refresh') }}
          </a-button>
          <a-button
            v-access:code="['cdn:node:manage']"
            :disabled="state.data.value.waitingForInitialization"
            :loading="retry.isPending.value"
            data-testid="publish-retry"
            @click="republish"
          >
            {{ $t('publish.retry') }}
          </a-button>
        </a-space>
        <a-alert
          v-if="state.data.value.waitingForInitialization"
          type="info"
          :message="$t('publish.waitingInitialization')"
          data-testid="publish-initialization"
        />
        <a-alert
          v-else-if="
            !state.data.value.online &&
            state.data.value.desiredVersion !== state.data.value.appliedVersion
          "
          type="warning"
          :message="$t('publish.offline')"
          data-testid="publish-offline"
        />
        <a-alert
          v-if="state.data.value.lastError"
          type="error"
          :message="
            $t('publish.nodeFailed', {
              nodeId,
              reason: state.data.value.lastError,
            })
          "
          data-testid="publish-failure"
        />
        <a-descriptions bordered :column="1" class="mt-4">
          <a-descriptions-item :label="$t('cdn.id')">
            {{ nodeId }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('publish.desired')">
            <span data-testid="publish-desired">{{
              state.data.value.desiredVersion
            }}</span>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('publish.applied')">
            <span data-testid="publish-applied">{{
              state.data.value.appliedVersion
            }}</span>
          </a-descriptions-item>
          <a-descriptions-item :label="$t('publish.digest')">
            {{ state.data.value.blobSha256 || '—' }}
          </a-descriptions-item>
        </a-descriptions>
        <a-empty
          v-if="state.data.value.desiredVersion === '0'"
          :description="$t('publish.noVersion')"
          data-testid="publish-empty"
        />
      </template>
    </a-spin>
  </Drawer>
</template>
