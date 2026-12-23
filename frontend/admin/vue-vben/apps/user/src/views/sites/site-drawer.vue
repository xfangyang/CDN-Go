<script setup lang="ts">
import type { SiteFormValues } from '@cdn/api';

import type { MySite } from '#/api';

import { ref, watch } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import {
  applySiteTemplate,
  emptySiteForm,
  formToSite,
  SiteFormError,
  siteToForm,
  siteUpdatePaths,
} from '@cdn/api';

import { fetchMySiteChoices, myDNSAPIApi, mySiteApi } from '#/api';
import { $t } from '#/locales';

import SiteEditor from './site-editor.vue';

type Option = { label: string; value: string };
const original = ref<MySite>();
const values = ref<SiteFormValues>(emptySiteForm());
const certificates = ref<Option[]>([]);
const packages = ref<Option[]>([]);
const groups = ref<Option[]>([]);
const acls = ref<Option[]>([]);
const ccGroups = ref<Option[]>([]);
const wafLibraries = ref<Option[]>([]);
const error = ref('');
// R-SITE-13：有 DNS API 时，新建网站默认顺带添加解析。
const hasDnsApi = ref(false);
const autoResolve = ref(true);

const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) void load(drawer.getData<{ id?: string }>()?.id);
  },
});

// R-SITE-02: a new site starts from the 默认设置 its package resolves to.
let defaultsTimer: ReturnType<typeof setTimeout> | undefined;
watch(
  () => values.value.userPackageId,
  (id) => {
    clearTimeout(defaultsTimer);
    if (original.value || !/^[1-9]\d*$/.test(id)) return;
    defaultsTimer = setTimeout(async () => {
      try {
        const result = await mySiteApi.resolveDefaults(id);
        if (!original.value && values.value.userPackageId === id)
          values.value = applySiteTemplate(values.value, result.template);
      } catch (error_) {
        console.error(error_);
      }
    }, 300);
  },
);

async function load(id?: string) {
  error.value = '';
  hasDnsApi.value = false;
  autoResolve.value = true;
  if (!id) {
    myDNSAPIApi
      .listAll()
      .then((apis) => (hasDnsApi.value = apis.length > 0))
      .catch((error_) => console.error(error_));
  }
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const [site, choices] = await Promise.all([
      id ? mySiteApi.get(id) : undefined,
      fetchMySiteChoices(),
    ]);
    original.value = site;
    certificates.value = choices.certificates;
    packages.value = choices.packages;
    groups.value = choices.groups;
    acls.value = choices.acls;
    ccGroups.value = choices.ccGroups;
    wafLibraries.value = choices.wafLibraries;
    values.value = site ? siteToForm(site) : emptySiteForm();
    if (!site && packages.value.length === 1)
      values.value.userPackageId = packages.value[0]!.value;
    drawer.setState({ showConfirmButton: true });
  } catch {
    error.value = $t('site.loadFailed');
  } finally {
    drawer.setState({ loading: false });
  }
}

function formMessage(error_: unknown) {
  if (error_ instanceof SiteFormError)
    return $t('site.formError', {
      field: $t(`site.${error_.field}`),
      line: error_.line || '-',
    });
  return error_ instanceof Error ? error_.message : $t('site.saveFailed');
}

async function save() {
  error.value = '';
  drawer.setState({ loading: true });
  try {
    const site = formToSite(values.value, original.value);
    if (site.httpsEnabled && !values.value.certificateId)
      throw new SiteFormError('certificateId');
    if (original.value) {
      await mySiteApi.update(site, siteUpdatePaths(site, original.value));
      drawer.close();
      return;
    }
    const created = await mySiteApi.create(site);
    const { onCreated } =
      drawer.getData<{ onCreated?: (id: string) => void }>() ?? {};
    drawer.close();
    if (hasDnsApi.value && autoResolve.value && created.id)
      onCreated?.(created.id);
  } catch (error_) {
    error.value = formMessage(error_);
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[720px]"
    :title="$t(original ? 'site.edit' : 'site.create')"
    :confirm-text="$t('site.save')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="user-site-drawer-error"
    />
    <div v-if="!original && hasDnsApi" class="mb-4">
      <a-checkbox
        v-model:checked="autoResolve"
        data-testid="user-site-auto-dns"
      >
        {{ $t('site.dnsResolve.auto') }}
      </a-checkbox>
      <div class="text-muted-foreground ml-6 text-xs">
        {{ $t('site.dnsResolve.autoHelp') }}
      </div>
    </div>
    <SiteEditor
      v-model="values"
      :acls="acls"
      :cc-groups="ccGroups"
      :waf-libraries="wafLibraries"
      :certificates="certificates"
      :creating="!original"
      :groups="groups"
      :packages="packages"
    />
  </Drawer>
</template>
