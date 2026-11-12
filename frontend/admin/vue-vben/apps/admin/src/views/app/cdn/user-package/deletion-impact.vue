<script setup lang="ts">
import type { UserPackageDeletePreview } from '#/api';

import { computed } from 'vue';

import { $t } from '#/locales';

const props = defineProps<{
  modeLabel: string;
  preview: UserPackageDeletePreview;
  resourcesVerified: boolean;
}>();

type Resource = NonNullable<UserPackageDeletePreview['resources']>[number];

const resources = computed(() => props.preview.resources ?? []);
const siteCount = computed(
  () => resources.value.filter(({ kind }) => kind === 'SITE').length,
);
const streamCount = computed(
  () => resources.value.filter(({ kind }) => kind === 'STREAM').length,
);
const columns = [
  { dataIndex: 'kind', title: $t('soldPackages.deletion.resourceType') },
  { dataIndex: 'id', title: $t('cdn.id') },
  { dataIndex: 'name', title: $t('cdn.name') },
];

function resourceKey(resource: Resource) {
  return `${resource.kind}:${resource.id}`;
}
</script>

<template>
  <div data-testid="sold-package-delete-review" class="space-y-3">
    <a-descriptions bordered size="small" :column="{ xs: 1, sm: 2 }">
      <a-descriptions-item :label="$t('soldPackages.deletion.mode')">
        {{ modeLabel }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('cdn.name')">
        {{ preview.name }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('cdn.id')">
        {{ preview.id }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('packages.customer')">
        {{ preview.userId }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('soldPackages.deletion.revision')">
        {{ preview.revision }}
      </a-descriptions-item>
      <a-descriptions-item label="CNAME">
        <code v-if="preview.cname">{{ preview.cname }}</code>
        <span v-else>{{ $t('packages.none') }}</span>
      </a-descriptions-item>
    </a-descriptions>
    <template v-if="resourcesVerified">
      <h3 class="font-medium">{{ $t('soldPackages.deletion.resources') }}</h3>
      <a-empty
        v-if="resources.length === 0"
        data-testid="sold-package-delete-no-resources"
        :description="$t('soldPackages.deletion.noResources')"
      />
      <template v-else>
        <p data-testid="sold-package-delete-resource-counts">
          {{
            $t('soldPackages.deletion.resourceCounts', {
              sites: siteCount,
              streams: streamCount,
            })
          }}
        </p>
        <a-table
          :columns="columns"
          :data-source="resources"
          :pagination="{ hideOnSinglePage: true, pageSize: 10 }"
          :row-key="resourceKey"
          data-testid="sold-package-delete-resources"
          size="small"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.dataIndex === 'kind'">
              {{
                $t(
                  record.kind === 'SITE'
                    ? 'soldPackages.deletion.site'
                    : 'soldPackages.deletion.stream',
                )
              }}
            </template>
          </template>
        </a-table>
      </template>
    </template>
  </div>
</template>
