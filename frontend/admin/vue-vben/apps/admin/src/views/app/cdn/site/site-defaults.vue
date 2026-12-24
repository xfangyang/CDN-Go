<script setup lang="ts">
// R-SITE-02 默认设置: edit the template new sites copy. Keep this file the
// same in apps/admin and apps/user.
import type { SiteFormValues } from '@cdn/api';

import { ref, watch } from 'vue';

import {
  applySiteTemplate,
  emptySiteForm,
  formToSiteTemplate,
  SiteFormError,
} from '@cdn/api';
import {
  Alert,
  Button,
  Form,
  FormItem,
  Modal,
  Popconfirm,
  Select,
  Space,
  Tag,
} from 'ant-design-vue';

import EntitySelect from '#/components/entity-select.vue';
import { $t } from '#/locales';
import { fetchAreaOptions, fetchOwnerOptions } from '#/utils/owner-options';

import SiteEditor from './site-editor.vue';

type Template = NonNullable<Parameters<typeof applySiteTemplate>[1]>;
export interface SiteDefaultsApi {
  get: (
    scope: string,
    scopeId: string,
  ) => Promise<{ stored?: boolean; template?: Template }>;
  remove: (scope: string, scopeId: string) => Promise<unknown>;
  update: (
    scope: string,
    scopeId: string,
    template: Template,
  ) => Promise<{ stored?: boolean; template?: Template }>;
}

const props = defineProps<{ admin?: boolean; api: SiteDefaultsApi }>();
const open = defineModel<boolean>('open', { required: true });

const scope = ref(
  props.admin ? 'SITE_DEFAULT_SCOPE_GLOBAL' : 'SITE_DEFAULT_SCOPE_USER',
);
const scopeId = ref('');
const values = ref<SiteFormValues>(emptySiteForm());
const previous = ref<Template>();
const stored = ref(false);
const loaded = ref(false);
const busy = ref(false);
const error = ref('');
const scopes = [
  'SITE_DEFAULT_SCOPE_GLOBAL',
  'SITE_DEFAULT_SCOPE_AREA',
  'SITE_DEFAULT_SCOPE_USER',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));

function message(error_: unknown) {
  console.error(error_);
  if (error_ instanceof SiteFormError)
    return $t('site.formError', {
      field: $t(`site.${error_.field}`),
      line: error_.line || '-',
    });
  return error_ instanceof Error ? error_.message : $t('site.saveFailed');
}

function show(result: { stored?: boolean; template?: Template }) {
  previous.value = result.template;
  stored.value = !!result.stored;
  values.value = applySiteTemplate(emptySiteForm(), result.template);
  loaded.value = true;
}

async function run(action: () => Promise<void>) {
  error.value = '';
  busy.value = true;
  try {
    await action();
  } catch (error_) {
    error.value = message(error_);
  } finally {
    busy.value = false;
  }
}

const load = () =>
  run(async () => {
    loaded.value = false;
    show(await props.api.get(scope.value, scopeId.value.trim()));
  });
const save = () =>
  run(async () => {
    const template = formToSiteTemplate(values.value, previous.value);
    show(await props.api.update(scope.value, scopeId.value.trim(), template));
  });
const reset = () =>
  run(async () => {
    await props.api.remove(scope.value, scopeId.value.trim());
    show(await props.api.get(scope.value, scopeId.value.trim()));
  });

watch(open, (value) => {
  if (value && (!props.admin || scope.value === 'SITE_DEFAULT_SCOPE_GLOBAL'))
    void load();
});
</script>

<template>
  <Modal
    v-model:open="open"
    :footer="null"
    :title="$t('site.defaults')"
    width="760px"
    data-testid="site-defaults"
  >
    <Alert class="mb-4" type="info" :message="$t('site.defaultsHelp')" />
    <Form v-if="admin" layout="inline" class="mb-4">
      <FormItem :label="$t('site.defaultsScope')">
        <Select
          v-model:value="scope"
          :options="scopes"
          style="width: 160px"
          data-testid="site-defaults-scope"
        />
      </FormItem>
      <FormItem
        v-if="scope !== 'SITE_DEFAULT_SCOPE_GLOBAL'"
        :label="
          $t(
            scope === 'SITE_DEFAULT_SCOPE_AREA'
              ? 'site.defaultsAreaId'
              : 'site.userId',
          )
        "
      >
        <EntitySelect
          :load="
            scope === 'SITE_DEFAULT_SCOPE_AREA'
              ? fetchAreaOptions
              : fetchOwnerOptions
          "
          :scope="scope"
          :value="scopeId"
          data-testid="site-defaults-scope-id"
          style="width: 240px"
          @update:value="scopeId = $event ?? ''"
        />
      </FormItem>
      <FormItem>
        <Button :loading="busy" @click="load">
          {{ $t('site.defaultsLoad') }}
        </Button>
      </FormItem>
    </Form>
    <Alert v-if="error" class="mb-4" type="error" :message="error" />
    <template v-if="loaded">
      <Tag class="mb-2" :color="stored ? 'green' : 'default'">
        {{ $t(stored ? 'site.defaultsStored' : 'site.defaultsInherited') }}
      </Tag>
      <SiteEditor v-model="values" :certificates="[]" creating template />
      <Space>
        <Button
          type="primary"
          :loading="busy"
          data-testid="site-defaults-save"
          @click="save"
        >
          {{ $t('site.save') }}
        </Button>
        <Popconfirm
          v-if="stored"
          :title="$t('site.defaultsResetConfirm')"
          @confirm="reset"
        >
          <Button :loading="busy">{{ $t('site.defaultsReset') }}</Button>
        </Popconfirm>
      </Space>
    </template>
  </Modal>
</template>
