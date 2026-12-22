<script setup lang="ts">
import type { UploadFile } from 'ant-design-vue';

import type { Release } from '#/api';

import { onBeforeUnmount, ref } from 'vue';

import { Page, useVbenDrawer } from '@vben/common-ui';
import { formatDateTime } from '@vben/utils';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { useVbenVxeGrid } from '#/adapter/vxe-table';
import {
  exchangeDownloadToken,
  fetchReleaseFile,
  fetchReleases,
  installCommand,
  PaginationQuery,
  saveReleaseFile,
  uploadRelease,
  useSellerAuth,
} from '#/api';
import PageHeader from '#/components/ui/page-header.vue';
import { $t } from '#/locales';

import { actionColumn, columnWidth } from './columns';

const props = defineProps<{ seller?: boolean }>();
const sellerIdentity = useSellerAuth();
const failed = ref(false);
const empty = ref(false);
const loading = ref(false);
const files = ref<File[]>([]);
const uploading = ref(false);
const actionBusy = ref(false);
const selected = ref<Release>();
const token = ref('');
const expires = ref('');
let panelVersion = 0;
onBeforeUnmount(() => {
  panelVersion++;
  token.value = '';
  expires.value = '';
});
const [ManifestForm, manifestForm] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'manifest',
      component: 'Textarea',
      label: $t('release.manifest'),
      rules: 'required',
      componentProps: { rows: 5, 'data-testid': 'release-manifest' },
    },
  ],
});
const [TokenForm, tokenForm] = useVbenForm({
  layout: 'vertical',
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'activationCode',
      component: 'InputPassword',
      label: $t('release.activationCode'),
      rules: 'required',
      componentProps: { autocomplete: 'off', 'data-testid': 'download-code' },
    },
  ],
});
const [Grid, grid] = useVbenVxeGrid({
  gridOptions: {
    pagerConfig: { pageSize: 10 },
    columns: [
      ...[
        'id',
        'version',
        'channel',
        'publishedAt',
        'minimumUpgradeVersion',
      ].map((field) => ({
        field,
        title: $t(`release.${field}`),
        minWidth: columnWidth(field),
        ...(field === 'publishedAt' ? { formatter: 'formatDateTime' } : {}),
      })),
      { ...actionColumn(150), field: 'actions' },
    ],
    proxyConfig: {
      ajax: {
        query: async ({
          page,
        }: {
          page: { currentPage: number; pageSize: number };
        }) => {
          failed.value = false;
          loading.value = true;
          try {
            const result = await fetchReleases(
              !!props.seller,
              new PaginationQuery({
                paging: { page: page.currentPage, pageSize: page.pageSize },
                orderBy: ['-id'],
              }),
            );
            empty.value = !result.items?.length;
            return result;
          } catch (error) {
            console.error('[ReleaseList]', error);
            failed.value = true;
            throw error;
          } finally {
            loading.value = false;
          }
        },
      },
    },
  },
});
const [Drawer, drawer] = useVbenDrawer({
  title: $t('release.details'),
  footer: false,
  onOpenChange(open) {
    if (!open) {
      panelVersion++;
      actionBusy.value = false;
      token.value = '';
      expires.value = '';
      selected.value = undefined;
      void tokenForm.resetForm();
    }
  },
});
function addFile(file: File) {
  files.value.push(file);
  return false;
}
function removeFile(file: UploadFile) {
  files.value = files.value.filter((f) => f.name !== file.name);
}
async function upload() {
  const validation = await manifestForm.validate();
  if (!validation.valid) return;
  uploading.value = true;
  try {
    const values = await manifestForm.getValues();
    await uploadRelease(values.manifest, files.value);
    files.value = [];
    await manifestForm.resetForm();
    await grid.reload();
    notification.success({ message: $t('seller.success') });
  } catch (error) {
    console.error('[ReleaseUpload]', error);
    notification.error({ message: $t('release.uploadFailed') });
  } finally {
    uploading.value = false;
  }
}
async function detail(row: Release) {
  panelVersion++;
  selected.value = row;
  token.value = '';
  expires.value = '';
  drawer.open();
  await tokenForm.resetForm();
}
async function exchange() {
  const validation = await tokenForm.validate();
  if (!validation.valid || !selected.value?.id) return;
  const version = panelVersion;
  const id = selected.value.id;
  actionBusy.value = true;
  try {
    const values = await tokenForm.getValues();
    const result = await exchangeDownloadToken(id, values.activationCode);
    if (version !== panelVersion) return;
    token.value = result.token || '';
    expires.value = result.expiresAt || '';
    await tokenForm.resetForm();
    notification.success({ message: $t('release.tokenReady') });
  } catch (error) {
    console.error('[DownloadToken]', error);
    if (version === panelVersion) {
      token.value = '';
      notification.error({ message: $t('release.tokenFailed') });
    }
  } finally {
    if (version === panelVersion) actionBusy.value = false;
  }
}
async function download(name: string) {
  if (!selected.value?.id) return;
  actionBusy.value = true;
  try {
    const blob = await fetchReleaseFile(selected.value.id, name, token.value);
    saveReleaseFile(blob, name);
    notification.success({ message: $t('seller.success') });
  } catch (error) {
    console.error('[ReleaseDownload]', error);
    notification.error({ message: $t('release.downloadDenied') });
  } finally {
    actionBusy.value = false;
  }
}
async function copy() {
  if (!selected.value) return;
  try {
    await navigator.clipboard.writeText(
      installCommand(window.location.origin, selected.value),
    );
    notification.success({ message: $t('release.copied') });
  } catch (error) {
    console.error('[InstallCommand]', error);
    notification.error({ message: $t('seller.failed') });
  }
}
</script>
<template>
  <Page auto-content-height>
    <div data-testid="release-page">
      <PageHeader
        :title="$t(seller ? 'release.manage' : 'release.downloads')"
        :note="$t('release.trialWarning')"
      >
        <a-button data-testid="release-refresh" @click="grid.reload()">
          {{ $t('seller.refresh') }}
        </a-button>
      </PageHeader>
      <section
        v-if="seller && sellerIdentity.can('cdn:license_release:upload')"
        class="lc-sheet mb-4"
      >
        <h2 class="lc-sheet-title">{{ $t('release.upload') }}</h2>
        <p class="lc-sheet-note">{{ $t('release.uploadHelp') }}</p>
        <ManifestForm />
        <a-upload
          class="mb-4 block"
          :multiple="true"
          :before-upload="addFile"
          :file-list="files.map((f, i) => ({ uid: String(i), name: f.name }))"
          @remove="removeFile"
        >
          <a-button data-testid="release-files">
            {{ $t('release.selectFiles') }}
          </a-button>
        </a-upload>
        <a-button
          type="primary"
          :loading="uploading"
          :disabled="files.length === 0"
          data-testid="release-upload"
          @click="upload"
        >
          {{ $t('release.upload') }}
        </a-button>
      </section>
      <div class="lc-sheet">
        <a-spin v-if="loading" data-testid="release-loading" />
        <a-alert
          v-if="failed"
          type="error"
          :message="$t('seller.failed')"
          data-testid="release-error"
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
              v-if="empty && !failed && !loading"
              :description="$t('seller.empty')"
              data-testid="release-empty"
            />
          </template>
          <template #actions="{ row }">
            <a-button
              class="lc-row-action"
              size="small"
              :data-testid="`release-details-${row.id}`"
              @click="detail(row)"
            >
              {{ $t('release.details') }}
            </a-button>
          </template>
        </Grid>
      </div>
    </div>
    <Drawer>
      <template v-if="selected">
        <a-descriptions :column="1" bordered>
          <a-descriptions-item :label="$t('release.version')">
            {{ selected.version }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('release.channel')">
            {{ selected.channel }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('release.minimumUpgradeVersion')">
            {{ selected.minimumUpgradeVersion }}
          </a-descriptions-item>
          <a-descriptions-item :label="$t('release.signingKey')">
            {{ selected.signingKeyId }}
          </a-descriptions-item>
        </a-descriptions>
        <a-alert type="info" :message="$t('release.admission')" class="my-4" />
        <TokenForm />
        <a-button
          :loading="actionBusy"
          data-testid="download-token"
          @click="exchange"
        >
          {{ $t('release.exchange') }}
        </a-button>
        <a-alert
          v-if="token"
          type="success"
          :message="$t('release.tokenReady')"
          :description="expires ? formatDateTime(expires) : ''"
          class="mt-4"
          data-testid="download-token-ready"
        />
        <a-card
          v-for="file in selected.files"
          :key="file.name"
          :title="file.name"
          class="my-4"
        >
          <a-descriptions :column="1" class="break-all">
            <a-descriptions-item :label="$t('release.sha256')">
              {{ file.sha256 }}
            </a-descriptions-item>
            <a-descriptions-item :label="$t('release.size')">
              {{ file.size }}
            </a-descriptions-item>
          </a-descriptions>
          <a-button
            :loading="actionBusy"
            :data-testid="`download-${file.name}`"
            @click="download(file.name || '')"
          >
            {{ $t('release.download') }}
          </a-button>
        </a-card>
        <a-button data-testid="copy-install-command" @click="copy">
          {{ $t('release.copyCommand') }}
        </a-button>
      </template>
    </Drawer>
  </Page>
</template>
