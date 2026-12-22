<script setup lang="ts">
import type { CdnCacheTaskType } from '#/api';

import { reactive, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import {
  Form,
  FormItem,
  Input,
  RadioGroup,
  Select,
  Textarea,
} from 'ant-design-vue';

import { createCdnCacheTask } from '#/api';
import { $t } from '#/locales';
import { fetchOwnerOptions, type Option } from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

// M6-08 / R-CACHE-01: submit purge or preload for one user's sites.
const types: CdnCacheTaskType[] = [
  'CACHE_TASK_TYPE_PURGE_URL',
  'CACHE_TASK_TYPE_PURGE_DIR',
  'CACHE_TASK_TYPE_PRELOAD_URL',
];
const values = reactive({
  targets: '',
  type: 'CACHE_TASK_TYPE_PURGE_URL' as CdnCacheTaskType,
  userId: '',
});
const error = ref('');
const owners = ref<Option[]>();

async function loadOwners(keyword = '') {
  owners.value = await fetchOwnerOptions(keyword);
}

const [Drawer, drawer] = useVbenDrawer({
  onConfirm: submit,
  onOpenChange(open) {
    if (open) {
      error.value = '';
      values.targets = '';
      void loadOwners();
    }
  },
});

async function submit() {
  error.value = '';
  if (!values.userId.trim()) {
    error.value = $t('cache.userIdRequired');
    return;
  }
  if (!values.targets.trim()) {
    error.value = $t('cache.empty');
    return;
  }
  drawer.setState({ loading: true });
  try {
    await createCdnCacheTask(values.userId.trim(), values.type, values.targets);
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error ? error_.message : $t('cache.submitFailed');
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[640px]"
    :title="$t('cache.title')"
    :confirm-text="$t('cache.submit')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="cache-task-drawer-error"
    />
    <Form layout="vertical">
      <FormItem :label="$t('cache.userId')" required>
        <Select
          v-if="owners"
          :value="values.userId || undefined"
          :options="owners"
          :filter-option="false"
          show-search
          data-testid="cache-task-user-id"
          @search="loadOwners"
          @update:value="values.userId = String($event ?? '')"
        />
        <Input
          v-else
          v-model:value="values.userId"
          data-testid="cache-task-user-id"
        />
      </FormItem>
      <FormItem :label="$t('cache.type')">
        <RadioGroup
          v-model:value="values.type"
          :options="
            types.map((value) => ({ label: $t(`cache.enum.${value}`), value }))
          "
          option-type="button"
        />
      </FormItem>
      <FormItem
        :label="$t('cache.targets')"
        :extra="$t(`cache.help.${values.type}`)"
      >
        <Textarea
          v-model:value="values.targets"
          :auto-size="{ minRows: 6, maxRows: 16 }"
          :placeholder="$t(`cache.placeholder.${values.type}`)"
          data-testid="cache-task-targets"
        />
      </FormItem>
    </Form>
  </Drawer>
</template>
