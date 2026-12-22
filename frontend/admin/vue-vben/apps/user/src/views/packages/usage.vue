<script setup lang="ts">
import { computed, ref, watch } from 'vue';

import { Page } from '@vben/common-ui';

import { useMyPackages } from '#/api';

import PackageListState from './package-list-state.vue';
import PackagePages from './package-pages.vue';
import HistoryPanel from './usage/history-panel.vue';
import MonitorSummary from './usage/monitor-summary.vue';

const page = ref(1);
const pageSize = 20;
const id = ref<string>();
const own = useMyPackages(page, pageSize);
const choices = computed(() =>
  (own.data.value?.items ?? []).flatMap((item) =>
    item.id ? [{ label: `${item.name} (#${item.id})`, value: item.id }] : [],
  ),
);

// 有套餐时默认选中第一个，打开页面即可看到用量，不必先手动选择。
watch(
  choices,
  (list) => {
    if (!id.value && list.length > 0) id.value = list[0]?.value;
  },
  { immediate: true },
);

function goTo(value: number) {
  id.value = undefined;
  page.value = value;
}
</script>

<template>
  <Page auto-content-height :title="$t('packageUsage.usageTitle')">
    <a-card class="mb-4" data-testid="my-package-usage">
      <PackageListState
        :empty="choices.length === 0"
        :empty-text="$t('packageUsage.noPackages')"
        :failed="own.isError.value"
        :loading="own.isPending.value"
        test-id="my-package-usage"
        @retry="own.refetch()"
      >
        <div class="flex flex-wrap items-center gap-3">
          <a-select
            v-model:value="id"
            class="w-full sm:w-96"
            :aria-label="$t('packageUsage.selectPackage')"
            :options="choices"
            :placeholder="$t('packageUsage.selectPackage')"
            data-testid="my-package-usage-select"
          />
          <a-button :loading="own.isFetching.value" @click="own.refetch()">
            {{ $t('packageUsage.refresh') }}
          </a-button>
        </div>
      </PackageListState>
      <PackagePages
        :page="page"
        :page-size="pageSize"
        :total="own.data.value?.total ?? 0"
        @change="goTo"
      />
    </a-card>
    <div v-if="id" :key="id">
      <MonitorSummary :id="id" />
      <HistoryPanel :id="id" />
    </div>
  </Page>
</template>
