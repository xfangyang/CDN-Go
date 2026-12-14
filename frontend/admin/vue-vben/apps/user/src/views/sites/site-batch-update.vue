<script setup lang="ts">
// M6-05 批量修改: one change applied to the selected sites, each through the
// normal update checks. Keep this file the same in apps/admin and apps/user.
import type { SiteBatchSection, SiteFormValues } from '@cdn/api';

import { ref, watch } from 'vue';

import { emptySiteForm, formToSiteBatch, SiteFormError } from '@cdn/api';
import {
  Alert,
  Button,
  Checkbox,
  Form,
  FormItem,
  Modal,
  Select,
  Space,
  Table,
  Textarea,
} from 'ant-design-vue';

import { $t } from '#/locales';

import SiteEditor from './site-editor.vue';

type Data = ReturnType<typeof formToSiteBatch>['data'];
export interface SiteBatchUpdateApi {
  batchUpdate: (request: {
    data: Data;
    items: { id?: string; revision?: string }[];
    paths: string[];
  }) => Promise<{
    failed?: number;
    results?: { id?: string; message?: string; reason?: string }[];
    updated?: number;
  }>;
}

const props = defineProps<{
  api: SiteBatchUpdateApi;
  groups?: { label: string; value: string }[];
  sites: { domains?: string[]; id?: string; revision?: string }[];
}>();
const emit = defineEmits<{ done: [] }>();
const open = defineModel<boolean>('open', { required: true });

const sectionNames: SiteBatchSection[] = [
  'origin',
  'cache',
  'listen',
  'advanced',
  'group',
];
const sections = ref<SiteBatchSection[]>([]);
const values = ref<SiteFormValues>(emptySiteForm());
const busy = ref(false);
const error = ref('');
const results = ref<{ domain: string; id: string; reason: string }[]>([]);

watch(open, (value) => {
  if (!value) return;
  sections.value = [];
  values.value = emptySiteForm();
  results.value = [];
  error.value = '';
});

function toggle(section: SiteBatchSection, on: boolean) {
  sections.value = on
    ? [...sections.value, section]
    : sections.value.filter((s) => s !== section);
}

async function submit() {
  error.value = '';
  busy.value = true;
  try {
    const { data, paths } = formToSiteBatch(values.value, sections.value);
    const result = await props.api.batchUpdate({
      data,
      items: props.sites.map((s) => ({ id: s.id, revision: s.revision })),
      paths,
    });
    const domains = new Map(
      props.sites.map((s) => [s.id ?? '', (s.domains ?? [])[0] ?? '']),
    );
    results.value = (result.results ?? []).map((r) => ({
      domain: domains.get(r.id ?? '') ?? '',
      id: r.id ?? '',
      reason: r.reason ? (r.message ?? r.reason) : $t('site.batchUpdateOk'),
    }));
    emit('done');
  } catch (error_) {
    console.error(error_);
    error.value = $t('site.saveFailed');
    if (error_ instanceof SiteFormError)
      error.value = $t('site.batchUpdatePick');
    else if (error_ instanceof Error) error.value = error_.message;
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <Modal
    v-model:open="open"
    :footer="null"
    :title="$t('site.batchUpdate')"
    width="760px"
    data-testid="site-batch-update"
  >
    <Alert
      class="mb-4"
      type="info"
      :message="$t('site.batchUpdateHelp', { count: sites.length })"
    />
    <Space class="mb-4" wrap>
      <Checkbox
        v-for="section in sectionNames"
        v-show="section !== 'group' || groups"
        :key="section"
        :checked="sections.includes(section)"
        :data-testid="`site-batch-section-${section}`"
        @change="toggle(section, $event.target.checked)"
      >
        {{ $t(`site.batchSection.${section}`) }}
      </Checkbox>
    </Space>
    <Form layout="vertical">
      <FormItem
        v-if="sections.includes('origin')"
        :label="$t('site.origins')"
        :extra="$t('site.originsHelp')"
      >
        <Textarea
          v-model:value="values.origins"
          :auto-size="{ minRows: 2, maxRows: 8 }"
          data-testid="site-batch-origins"
        />
      </FormItem>
      <FormItem v-if="sections.includes('group')" :label="$t('site.group')">
        <Select v-model:value="values.groupId" :options="groups" allow-clear />
      </FormItem>
    </Form>
    <SiteEditor
      v-if="sections.some((s) => s !== 'group')"
      v-model="values"
      :certificates="[]"
      creating
      template
    />
    <Alert v-if="error" class="mb-4" type="error" :message="error" />
    <Button
      type="primary"
      :loading="busy"
      :disabled="sites.length === 0"
      data-testid="site-batch-update-submit"
      @click="submit"
    >
      {{ $t('site.batchUpdateSubmit') }}
    </Button>
    <Table
      v-if="results.length > 0"
      class="mt-4"
      row-key="id"
      size="small"
      :pagination="false"
      :data-source="results"
      :columns="[
        { dataIndex: 'id', title: 'ID' },
        { dataIndex: 'domain', title: $t('site.domains') },
        { dataIndex: 'reason', title: $t('site.batchUpdateResult') },
      ]"
    />
  </Modal>
</template>
