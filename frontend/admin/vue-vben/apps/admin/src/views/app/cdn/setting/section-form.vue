<script setup lang="ts">
import { ref, watch } from 'vue';

import { useVbenForm, type VbenFormSchema } from '#/adapter/form';
import {
  systemMessageTypes,
  useSystemSection,
  useUpdateSystemSection,
} from '#/api';
import { loadBranding } from '#/branding';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import LogoField from './logo-field.vue';
import {
  changedSystemValues,
  secretSections,
  systemFormValues,
  systemSectionKeys,
} from './setting-form';

const props = defineProps<{ section: string }>();
const withSecret = secretSections.has(props.section);
const query = useSystemSection(props.section);
const save = useUpdateSystemSection();
const error = ref('');
const success = ref('');
function fieldComponent(key: string) {
  if (key === 'arrearsStopEnabled') return 'Switch' as const;
  if (props.section === 'retention' || key === 'attackQpsThreshold')
    return 'InputNumber' as const;
  return 'Input' as const;
}
const schema: VbenFormSchema[] =
  props.section === 'notification'
    ? systemMessageTypes.flatMap((type) =>
        ['subject', 'content', 'smsTemplateId'].map((field) => ({
          fieldName: `${type}_${field}`,
          component:
            field === 'content' ? ('Textarea' as const) : ('Input' as const),
          label: `${$t(`system.types.${type}`)} — ${$t(`system.fields.${field}`)}`,
          componentProps: { 'data-testid': `setting-${type}-${field}` },
        })),
      )
    : (systemSectionKeys[props.section] || [])
        .filter((key) => key !== 'logo')
        .map((key) => ({
          fieldName: key,
          component: fieldComponent(key),
          label: $t(`system.fields.${key}`),
          componentProps: {
            'data-testid': `setting-${key}`,
            ...(props.section === 'site' &&
            ['adminDomain', 'userDomain'].includes(key)
              ? { readonly: true }
              : {}),
            ...(props.section === 'retention' || key === 'attackQpsThreshold'
              ? { min: 1, max: 2_147_483_647, precision: 0 }
              : {}),
          },
          ...(key === 'name' || key === 'timeZone'
            ? { rules: 'required' }
            : {}),
        }));
if (withSecret)
  schema.push({
    fieldName: 'secret',
    component: 'InputPassword',
    label: $t(
      props.section === 'acme'
        ? 'system.fields.eabHmac'
        : 'system.fields.secret',
    ),
    componentProps: {
      'data-testid': 'setting-secret',
      autocomplete: 'new-password',
    },
  });
const logo = ref('');
const [Form, form] = useVbenForm({ showDefaultActions: false, schema });
watch(
  query.data,
  async (data) => {
    if (!data) return;
    logo.value = String(data.values?.logo || '');
    await form.setValues(systemFormValues(props.section, data.values || {}));
  },
  { immediate: true },
);
async function persist() {
  const validation = await form.validate();
  if (!validation.valid) return;
  error.value = '';
  success.value = '';
  try {
    // getValues 返回只读对象，要拷一份才能写入 logo。
    const values: Record<string, unknown> = { ...(await form.getValues()) };
    if (props.section === 'site') values.logo = logo.value;
    const changed = changedSystemValues(
      props.section,
      values,
      query.data.value?.values || {},
    );
    const secret =
      withSecret && values.secret ? String(values.secret) : undefined;
    if (Object.keys(changed).length > 0 || secret !== undefined)
      await save.mutateAsync({
        section: props.section,
        revision: query.data.value?.revision || '',
        values: changed,
        secret,
      });
    if (withSecret) await form.setFieldValue('secret', '');
    await query.refetch();
    if (props.section === 'site') await loadBranding();
    success.value = $t('system.saved');
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error ? error_.message : $t('system.failed');
  }
}
async function clearSecret() {
  error.value = '';
  success.value = '';
  try {
    await save.mutateAsync({
      section: props.section,
      revision: query.data.value?.revision || '',
      values: {},
      secret: '',
    });
    await query.refetch();
    success.value = $t('system.saved');
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value =
      error_ instanceof Error ? error_.message : $t('system.failed');
  }
}
</script>
<template>
  <a-card
    :title="$t(`system.sections.${section}`)"
    :data-testid="`settings-${section}`"
  >
    <a-alert
      v-if="query.isPending.value"
      type="info"
      :message="$t('system.loading')"
      data-testid="section-loading"
    />
    <a-alert
      v-else-if="query.isError.value"
      type="error"
      :message="$t('system.failed')"
      data-testid="section-load-error"
    >
      <template #action>
        <a-button @click="query.refetch()">
          {{ $t('system.retry') }}
        </a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="section === 'site'"
      type="info"
      :message="$t('system.portalDomainsHint')"
    />
    <a-alert
      v-if="section === 'retention'"
      type="info"
      :message="$t('system.retentionHint')"
    />
    <a-alert
      v-if="section === 'sms'"
      type="info"
      :message="$t('system.smsHint')"
    />
    <a-alert
      v-if="section === 'acme'"
      type="info"
      :message="$t('system.acmeHint')"
    />
    <a-alert
      v-if="section === 'misc'"
      type="info"
      :message="$t('system.miscHint')"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="section-error"
    />
    <a-alert
      v-if="success"
      type="success"
      :message="success"
      data-testid="section-success"
    />
    <a-typography-text
      v-if="query.data.value?.hasSecret"
      data-testid="section-secret-set"
    >
      {{ $t('system.secretSet') }}:
      {{ query.data.value.secretLastFour }}
    </a-typography-text>
    <div v-show="!!query.data.value && !query.isError.value">
      <Form />
      <LogoField v-if="section === 'site'" v-model="logo" />
    </div>
    <a-button
      type="primary"
      :disabled="!query.data.value || query.isError.value"
      :loading="save.isPending.value"
      data-testid="section-save"
      @click="persist"
    >
      {{ $t('system.save') }}
    </a-button>
    <a-popconfirm
      v-if="withSecret && query.data.value?.hasSecret"
      :title="$t('system.confirmClearSecret')"
      @confirm="clearSecret"
    >
      <a-button danger :loading="save.isPending.value">
        {{ $t('system.clearSecret') }}
      </a-button>
    </a-popconfirm>
  </a-card>
</template>
