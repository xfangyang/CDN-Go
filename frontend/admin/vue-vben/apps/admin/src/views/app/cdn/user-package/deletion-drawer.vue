<script setup lang="ts">
import type { UserPackageDeleteMode, UserPackageDeletePreview } from '#/api';

import { computed, ref, shallowRef } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import {
  useDeleteUserPackage,
  userPackageDeleteModes,
  useUserPackageDeletePreview,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import DeletionImpact from './deletion-impact.vue';

type DeleteError =
  | 'denied'
  | 'hasReferences'
  | 'previewFailed'
  | 'resourcesUnavailable'
  | 'stale'
  | 'submitFailed';

const emit = defineEmits<{ saved: [] }>();
const { packageOnly, withResources } = userPackageDeleteModes;
const modeLabels = {
  [packageOnly]: 'soldPackages.deletion.packageOnly',
  [withResources]: 'soldPackages.deletion.withResources',
} as const;
const previewRequest = useUserPackageDeletePreview();
const deleteRequest = useDeleteUserPackage();
const loading = previewRequest.isPending;
const saving = ref(false);
const targetId = ref('');
const mode = ref<UserPackageDeleteMode>();
const preview = shallowRef<UserPackageDeletePreview>();
const actionError = ref<DeleteError>();
let serial = 0;

const [Drawer, drawer] = useVbenDrawer({
  onBeforeClose: () => !saving.value,
  onOpenChange(open) {
    serial++;
    targetId.value = open ? drawer.getData<{ id: string }>().id : '';
    mode.value = undefined;
    preview.value = undefined;
    actionError.value = undefined;
    previewRequest.reset();
    deleteRequest.reset();
  },
  showConfirmButton: false,
});

const previewRejection = computed(() => {
  const summary = preview.value;
  if (!summary || summary.allowed === true) return '';
  if (summary.reason === 'PACKAGE_REFERENCES_EXIST') return 'hasReferences';
  if (summary.reason === 'PACKAGE_DELETE_REFERENCE_UNAVAILABLE')
    return 'resourcesUnavailable';
  return 'denied';
});
const resourcesVerified = computed(
  () =>
    preview.value?.allowed === true ||
    (preview.value?.reason === 'PACKAGE_REFERENCES_EXIST' &&
      (preview.value.resources?.length ?? 0) > 0),
);

function deleteError(error: unknown, fallback: DeleteError): DeleteError {
  if (!error || typeof error !== 'object') return fallback;
  if ('reason' in error) {
    switch (error.reason) {
      case 'PACKAGE_DELETE_PREVIEW_CHANGED': {
        return 'stale';
      }
      case 'PACKAGE_DELETE_REFERENCE_UNAVAILABLE': {
        return 'resourcesUnavailable';
      }
      case 'PACKAGE_REFERENCES_EXIST': {
        return 'hasReferences';
      }
    }
  }
  if ('code' in error && (error.code === 401 || error.code === 403)) {
    return 'denied';
  }
  return fallback;
}

async function load(next: UserPackageDeleteMode) {
  const id = targetId.value;
  if (!id || loading.value || saving.value) return;
  const request = ++serial;
  mode.value = next;
  preview.value = undefined;
  actionError.value = undefined;
  try {
    const result = await previewRequest.mutateAsync({ id, mode: next });
    if (request !== serial) return;
    if (
      result.id !== id ||
      result.mode !== next ||
      !result.revision ||
      (result.allowed === true && !result.confirmation)
    ) {
      throw new Error('INVALID_PACKAGE_DELETE_PREVIEW');
    }
    if (
      result.resources?.some(
        ({ id, kind }) => !id || (kind !== 'SITE' && kind !== 'STREAM'),
      )
    ) {
      actionError.value = 'resourcesUnavailable';
      return;
    }
    preview.value = result;
  } catch (error) {
    console.error(safeCdnRequestError(error));
    if (request === serial) {
      actionError.value = deleteError(error, 'previewFailed');
    }
  }
}

async function submit(summary?: UserPackageDeletePreview) {
  const id = targetId.value;
  const reviewedMode = mode.value;
  if (
    saving.value ||
    summary !== preview.value ||
    summary?.allowed !== true ||
    !summary.confirmation ||
    !summary.revision ||
    !id ||
    !reviewedMode
  ) {
    return;
  }

  saving.value = true;
  drawer.setState({
    closable: false,
    closeOnClickModal: false,
    closeOnPressEscape: false,
  });
  try {
    const result = await deleteRequest.mutateAsync({
      confirmation: summary.confirmation,
      id,
      mode: reviewedMode,
      revision: summary.revision,
    });
    const deleted = result.package;
    if (
      !deleted ||
      deleted.id !== id ||
      deleted.status !== 'USER_PACKAGE_STATUS_DELETED'
    ) {
      throw new Error('INVALID_PACKAGE_DELETE_RESULT');
    }
    notification.success({
      description:
        deleted.dnsStatus === 'USER_PACKAGE_DNS_STATUS_CLEANUP_PENDING'
          ? $t('soldPackages.deletion.cleanupPending')
          : undefined,
      message: $t('soldPackages.deletion.deleted', {
        name: deleted.name || id,
      }),
    });
  } catch (error) {
    console.error(safeCdnRequestError(error));
    preview.value = undefined;
    previewRequest.reset();
    deleteRequest.reset();
    actionError.value = deleteError(error, 'submitFailed');
    return;
  } finally {
    saving.value = false;
    drawer.setState({
      closable: true,
      closeOnClickModal: true,
      closeOnPressEscape: true,
    });
  }
  emit('saved');
  drawer.close();
}
</script>

<template>
  <Drawer
    class="w-[min(760px,100vw)]"
    :cancel-text="$t('ui.button.close')"
    :title="$t('soldPackages.deletion.title')"
  >
    <p class="mb-3">{{ $t('soldPackages.deletion.chooseMode') }}</p>
    <a-space class="mb-4" wrap>
      <a-button
        :disabled="loading || saving"
        :type="mode === packageOnly ? 'primary' : 'default'"
        data-testid="sold-package-delete-only"
        @click="load(packageOnly)"
      >
        {{ $t(modeLabels[packageOnly]) }}
      </a-button>
      <a-button
        :disabled="loading || saving"
        :type="mode === withResources ? 'primary' : 'default'"
        data-testid="sold-package-delete-with-resources"
        @click="load(withResources)"
      >
        {{ $t(modeLabels[withResources]) }}
      </a-button>
    </a-space>
    <a-alert
      v-if="loading"
      :message="$t('soldPackages.deletion.loading')"
      data-testid="sold-package-delete-loading"
      type="info"
    />
    <a-alert
      v-else-if="actionError"
      :message="$t(`soldPackages.deletion.${actionError}`)"
      data-testid="sold-package-delete-error"
      type="error"
    >
      <template #action>
        <a-button @click="mode && load(mode)">
          {{ $t('soldPackages.deletion.reload') }}
        </a-button>
      </template>
    </a-alert>
    <template v-else-if="preview && mode">
      <a-alert
        v-if="previewRejection"
        class="mb-3"
        :message="$t(`soldPackages.deletion.${previewRejection}`)"
        data-testid="sold-package-delete-blocked"
        type="warning"
      />
      <DeletionImpact
        :mode-label="$t(modeLabels[mode])"
        :preview="preview"
        :resources-verified="resourcesVerified"
      />
      <p v-if="preview.allowed && preview.cname" class="mt-3">
        {{ $t('soldPackages.deletion.cnameEffect') }}
      </p>
      <a-popconfirm
        v-if="preview.allowed && preview.confirmation"
        :key="preview.confirmation"
        :cancel-text="$t('ui.button.cancel')"
        :disabled="saving"
        :ok-button-props="{ danger: true }"
        :ok-text="$t('soldPackages.deletion.confirm')"
        :title="
          $t(
            mode === packageOnly
              ? 'soldPackages.deletion.confirmPackageOnly'
              : 'soldPackages.deletion.confirmWithResources',
            { name: preview.name || preview.id },
          )
        "
        @confirm="submit(preview)"
      >
        <a-button
          class="mt-4"
          :loading="saving"
          data-testid="sold-package-delete-continue"
          danger
          type="primary"
        >
          {{ $t('soldPackages.deletion.review') }}
        </a-button>
      </a-popconfirm>
    </template>
  </Drawer>
</template>
