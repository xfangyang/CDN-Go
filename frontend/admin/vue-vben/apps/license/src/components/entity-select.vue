<script setup lang="ts">
// 引用别的记录时按名称搜索着选，不用先去别的页面查编号。
// Keep this file the same in apps/admin, apps/user and apps/license.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';

import { $t } from '#/locales';

type Option = { label: string; value: string };

const props = defineProps<{
  disabled?: boolean;
  /** 返回 undefined 或抛错表示读不到列表，这时退回手填编号。 */
  load: (keyword: string) => Promise<Option[] | undefined>;
  placeholder?: string;
  /** 可选范围变化（例如换了所属用户）时重新读取。 */
  scope?: string;
  value?: null | number | string;
}>();
const emit = defineEmits<{
  /** 选定或填完之后。 */
  change: [value: string | undefined];
  'update:value': [value: string | undefined];
}>();

const options = ref<Option[]>([]);
const picked = ref<Option>();
const loading = ref(false);
const failed = ref(false);
let serial = 0;

const current = computed(() =>
  props.value === undefined || props.value === null || props.value === ''
    ? undefined
    : String(props.value),
);
// 选中项不在本次搜索结果里时也要显示名称。
const shown = computed(() => {
  const keep = picked.value;
  return keep &&
    keep.value === current.value &&
    !options.value.some((item) => item.value === keep.value)
    ? [keep, ...options.value]
    : options.value;
});

async function read(keyword: string) {
  try {
    return await props.load(keyword);
  } catch (error) {
    console.warn('[EntitySelect]', error);
    return undefined;
  }
}
async function search(keyword = '') {
  const version = ++serial;
  loading.value = true;
  const result = await read(keyword.trim());
  if (version !== serial) return;
  loading.value = false;
  failed.value = !result;
  if (!result) return;
  options.value = result;
  await name();
}
// 编辑已有记录时，按编号把名称找回来。
async function name() {
  const value = current.value;
  if (!value || shown.value.some((item) => item.value === value)) return;
  const matches = await read(value);
  const found = matches?.find((item) => item.value === value);
  if (value === current.value) {
    picked.value = found ?? { label: `#${value}`, value };
  }
}
function choose(value: unknown) {
  const text = value === undefined || value === null ? undefined : `${value}`;
  picked.value = shown.value.find((item) => item.value === text);
  emit('update:value', text);
  emit('change', text);
}

watch(current, () => void name());
watch(
  () => props.scope,
  () => {
    picked.value = undefined;
    options.value = [];
    void search();
  },
);
// 每次展开都重读，刚新建的记录马上能选到。
function opened(open: boolean) {
  if (open) void search();
}
onMounted(() => void search());
onBeforeUnmount(() => {
  serial++;
});
</script>

<template>
  <a-input
    v-if="failed"
    :disabled="disabled"
    :placeholder="$t('picker.manual')"
    :value="current"
    inputmode="numeric"
    @blur="emit('change', current)"
    @press-enter="emit('change', current)"
    @update:value="emit('update:value', $event || undefined)"
  />
  <a-select
    v-else
    :disabled="disabled"
    :filter-option="false"
    :loading="loading"
    :options="shown"
    :placeholder="placeholder ?? $t('picker.search')"
    :value="current"
    allow-clear
    class="min-w-40"
    show-search
    @dropdown-visible-change="opened"
    @search="search"
    @update:value="choose"
  />
</template>
