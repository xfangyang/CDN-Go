<script setup lang="ts">
import type { CdnAnnouncement } from '#/api';

import { computed, nextTick, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { EditorType } from '#/adapter/component/Editor';
import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAnnouncement,
  useCreateCdnAnnouncement,
  useUpdateCdnAnnouncement,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

const create = useCreateCdnAnnouncement();
const update = useUpdateCdnAnnouncement();
const current = ref<CdnAnnouncement>();
const error = ref('');
const ready = ref(false);
const keys = [
  'title',
  'content',
  'link',
  'popup',
  'style',
  'visible',
  'sort',
] as const;
const [Form, form] = useVbenForm({
  showDefaultActions: false,
  schema: [
    {
      fieldName: 'title',
      component: 'Input',
      label: $t('system.fields.title'),
      rules: 'required',
      componentProps: { 'data-testid': 'announcement-title' },
    },
    {
      fieldName: 'content',
      component: 'Editor',
      label: $t('system.fields.content'),
      rules: 'required',
      componentProps: {
        editorType: EditorType.RICH_TEXT,
        'data-testid': 'announcement-content',
        height: '240px',
      },
    },
    {
      fieldName: 'link',
      component: 'Input',
      label: $t('system.fields.link'),
      componentProps: { 'data-testid': 'announcement-link' },
    },
    {
      fieldName: 'popup',
      component: 'Switch',
      label: $t('system.fields.popup'),
      componentProps: { 'data-testid': 'announcement-popup' },
    },
    {
      fieldName: 'visible',
      component: 'Switch',
      label: $t('system.fields.visible'),
      componentProps: { 'data-testid': 'announcement-visible' },
    },
    {
      fieldName: 'style',
      component: 'Select',
      label: $t('system.fields.style'),
      componentProps: {
        options: ['INFO', 'SUCCESS', 'WARNING', 'ERROR'].map((value) => ({
          value,
          label: $t(`system.styles.${value}`),
        })),
      },
    },
    {
      fieldName: 'sort',
      component: 'InputNumber',
      label: $t('system.fields.sort'),
    },
  ],
});
let generation = 0;
const [Drawer, drawer] = useVbenDrawer({
  onOpenChange: async (open) => {
    const version = ++generation;
    if (!open) return;
    error.value = '';
    ready.value = false;
    current.value = undefined;
    drawer.setState({ loading: true });
    try {
      const data = drawer.getData<{ id?: string }>();
      const row = data?.id ? await fetchCdnAnnouncement(data.id) : undefined;
      if (version !== generation) return;
      current.value = row;
      await form.resetForm(
        {
          values: row || {
            title: '',
            content: '',
            link: '',
            popup: false,
            visible: false,
            style: 'INFO',
            sort: 0,
          },
        },
        { force: true },
      );
      await nextTick();
      if (version !== generation) return;
      ready.value = true;
    } catch (error_) {
      console.error(safeCdnRequestError(error_));
      error.value = $t('system.failed');
    } finally {
      if (version === generation) drawer.setState({ loading: false });
    }
  },
  onConfirm: async () => {
    if (!ready.value) return;
    const validation = await form.validate();
    if (!validation.valid) return;
    error.value = '';
    drawer.setState({ loading: true });
    try {
      const values = await form.getValues();
      const data = Object.fromEntries(
        keys.map((key) => [key, values[key]]),
      ) as Partial<CdnAnnouncement>;
      if (current.value?.id) {
        const changed = Object.fromEntries(
          keys
            .filter((key) => data[key] !== current.value?.[key])
            .map((key) => [key, data[key]]),
        );
        if (Object.keys(changed).length > 0)
          await update.mutateAsync({
            id: current.value.id,
            revision: current.value.revision || '',
            values: changed,
          });
      } else await create.mutateAsync(data);
      notification.success({ message: $t('system.saved') });
      drawer.close();
    } catch (error_) {
      console.error(safeCdnRequestError(error_));
      error.value =
        error_ instanceof Error ? error_.message : $t('system.failed');
    } finally {
      drawer.setState({ loading: false });
    }
  },
});
const title = computed(() =>
  $t(current.value ? 'system.editAnnouncement' : 'system.createAnnouncement'),
);
</script>
<template>
  <Drawer :title="title">
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="announcement-error"
    />
    <a-alert
      v-if="!ready && !error"
      type="info"
      :message="$t('system.loading')"
    />
    <div v-show="ready" data-testid="announcement-form"><Form /></div>
  </Drawer>
</template>
