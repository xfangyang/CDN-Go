<script setup lang="ts">
import type { L2ConditionKind, L2ConditionNode } from '#/api';

import { computed } from 'vue';

import {
  filterL2LabelOption,
  l2ConditionKind,
  newL2Condition,
  normalizeNodeLabels,
} from '#/api';
import { $t } from '#/locales';

const props = withDefaults(
  defineProps<{
    areas: { label: string; value: string }[];
    depth?: number;
    disabled?: boolean;
  }>(),
  { depth: 0, disabled: false },
);
const model = defineModel<L2ConditionNode>({ required: true });
const kind = computed(() => l2ConditionKind(model.value));
const kinds: L2ConditionKind[] = [
  'overseas',
  'area_eq',
  'area_in',
  'labels_any',
  'labels_all',
  'all',
  'any',
];
const options = computed(() =>
  kinds.map((value) => ({
    value,
    label: $t(`l2.kind${value}`),
    disabled: props.depth >= 16 && (value === 'all' || value === 'any'),
  })),
);
const children = computed(() => {
  const node = model.value;
  if ('all' in node) return node.all;
  if ('any' in node) return node.any;
  return [];
});
const areaValue = computed(() => {
  const node = model.value;
  if (!('area_id' in node)) return undefined;
  return 'eq' in node.area_id ? node.area_id.eq : node.area_id.in;
});
const labels = computed(() => {
  const node = model.value;
  if (!('labels' in node)) return [];
  return 'all' in node.labels ? node.labels.all : node.labels.any;
});
function setKind(value: L2ConditionKind) {
  model.value = newL2Condition(value);
}
function setArea(value: string | string[]) {
  model.value =
    kind.value === 'area_eq'
      ? { area_id: { eq: String(value) } }
      : { area_id: { in: Array.isArray(value) ? value : [value] } };
}
function setLabels(value: string[]) {
  // Empty tag input represents an incomplete draft, validated before save.
  const normalized = normalizeNodeLabels(value.filter((label) => label.trim()));
  model.value =
    kind.value === 'labels_all'
      ? { labels: { all: normalized } }
      : { labels: { any: normalized } };
}
function replaceChildren(value: L2ConditionNode[]) {
  model.value = kind.value === 'all' ? { all: value } : { any: value };
}
function patchChild(index: number, value: L2ConditionNode) {
  replaceChildren(
    children.value.map((child, at) => (at === index ? value : child)),
  );
}
</script>
<template>
  <a-card size="small" class="mb-3" data-testid="l2-builder-node">
    <a-space class="mb-3" wrap>
      <a-select
        :value="kind"
        :options="options"
        :disabled="disabled"
        :aria-label="$t('l2.operation')"
        class="w-64"
        data-testid="l2-builder-kind"
        @update:value="setKind"
      />
      <a-button
        v-if="kind === 'all' || kind === 'any'"
        :disabled="disabled || depth >= 16"
        data-testid="l2-builder-add"
        @click="replaceChildren([...children, { is_overseas: true }])"
      >
        {{ $t('l2.addRule') }}
      </a-button>
    </a-space>
    <a-select
      v-if="kind === 'overseas'"
      :value="'is_overseas' in model ? model.is_overseas : true"
      :disabled="disabled"
      :options="[
        { value: true, label: $t('l2.overseasTrue') },
        { value: false, label: $t('l2.overseasFalse') },
      ]"
      :aria-label="$t('l2.overseas')"
      class="w-full"
      data-testid="l2-builder-overseas"
      @update:value="(value: boolean) => (model = { is_overseas: value })"
    />
    <a-select
      v-else-if="kind === 'area_eq' || kind === 'area_in'"
      :value="areaValue"
      :mode="kind === 'area_in' ? 'multiple' : undefined"
      :options="areas"
      :disabled="disabled"
      show-search
      option-filter-prop="label"
      :aria-label="$t('l2.area')"
      :placeholder="$t('l2.chooseAreas')"
      class="w-full"
      data-testid="l2-builder-area"
      @update:value="setArea"
    />
    <a-select
      v-else-if="kind === 'labels_all' || kind === 'labels_any'"
      :value="labels"
      :disabled="disabled"
      mode="tags"
      :filter-option="filterL2LabelOption"
      :aria-label="$t('l2.labels')"
      :placeholder="$t('l2.labelsHint')"
      class="w-full"
      data-testid="l2-builder-labels"
      @update:value="setLabels"
    />
    <template v-else>
      <a-typography-paragraph>
        {{ $t(kind === 'all' ? 'l2.allHint' : 'l2.anyHint') }}
      </a-typography-paragraph>
      <a-space
        v-for="(child, index) in children"
        :key="index"
        direction="vertical"
        class="w-full"
      >
        <ConditionBuilder
          :model-value="child"
          :areas="areas"
          :depth="depth + 1"
          :disabled="disabled"
          @update:model-value="
            (value: L2ConditionNode) => patchChild(index, value)
          "
        />
        <a-button
          v-if="!disabled"
          danger
          :disabled="children.length <= 1"
          data-testid="l2-builder-remove"
          @click="replaceChildren(children.filter((_, at) => at !== index))"
        >
          {{ $t('l2.removeRule') }}
        </a-button>
      </a-space>
    </template>
  </a-card>
</template>
