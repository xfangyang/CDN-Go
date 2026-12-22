<script setup lang="ts">
import type { SiteFormValues } from '@cdn/api';

import type { CdnCertificate, CdnSite } from '#/api';

import { computed, ref, watch } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';

import {
  applySiteTemplate,
  emptySiteForm,
  formToSite,
  SiteFormError,
  siteToForm,
  siteUpdatePaths,
} from '@cdn/api';

import {
  createCdnSite,
  fetchCdnCertificates,
  fetchCdnSite,
  fetchSiteAccessChoices,
  PaginationQuery,
  resolveCdnSiteDefaults,
  updateCdnSite,
} from '#/api';
import { $t } from '#/locales';
import {
  fetchOwnerOptions,
  fetchPackageOptions,
  type Option,
} from '#/utils/owner-options';
import { safeCdnRequestError } from '#/utils/request-error';

import SiteEditor from './site-editor.vue';

const original = ref<CdnSite>();
const values = ref<SiteFormValues>(emptySiteForm());
const certificates = ref<CdnCertificate[]>([]);
const acls = ref<{ label: string; value: string }[]>([]);
const ccGroups = ref<{ label: string; value: string }[]>([]);
const wafLibraries = ref<{ label: string; value: string }[]>([]);
const error = ref('');
const owners = ref<Option[]>();
const packages = ref<Option[]>();
const certificateOptions = computed(() =>
  certificates.value.map((row) => ({
    label: `${row.name || row.id} (${(row.domains ?? []).join(', ')})`,
    value: row.id ?? '',
  })),
);

const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    if (open) void load(drawer.getData<{ id?: string }>()?.id);
  },
});

async function loadCertificates(userId: string) {
  certificates.value = [];
  if (!/^[1-9]\d*$/.test(userId)) return;
  const result = await fetchCdnCertificates(
    new PaginationQuery({
      formValues: { userId },
      orderBy: ['-id'],
      paging: { page: 1, pageSize: 100 },
    }),
  );
  certificates.value = result.items ?? [];
}

async function loadAccessChoices(userId: string) {
  const choices = await fetchSiteAccessChoices(userId, $t('site.systemObject'));
  acls.value = choices.acls;
  ccGroups.value = choices.ccGroups;
  wafLibraries.value = choices.wafLibraries;
}

async function loadOwners(keyword = '') {
  owners.value = await fetchOwnerOptions(keyword);
}

async function loadPackages(userId: string) {
  const options = await fetchPackageOptions(userId);
  if (values.value.userId !== userId) return;
  packages.value = options;
  // 换了归属用户后，原来选的套餐不再适用。 / Drop a package of the previous owner.
  if (
    !original.value &&
    options &&
    !options.some((item) => item.value === values.value.userPackageId)
  )
    values.value.userPackageId = '';
}

// Certificates, ACLs and rule groups follow the site owner, so the lists follow the owner field.
watch(
  () => values.value.userId,
  (userId) => {
    void loadPackages(userId);
    void loadCertificates(userId).catch((error_) =>
      console.error(safeCdnRequestError(error_)),
    );
    void loadAccessChoices(userId).catch((error_) =>
      console.error(safeCdnRequestError(error_)),
    );
  },
);

// R-SITE-02: a new site starts from the 默认设置 its package resolves to.
let defaultsTimer: ReturnType<typeof setTimeout> | undefined;
watch(
  () => values.value.userPackageId,
  (id) => {
    clearTimeout(defaultsTimer);
    if (original.value || !/^[1-9]\d*$/.test(id)) return;
    defaultsTimer = setTimeout(async () => {
      try {
        const result = await resolveCdnSiteDefaults(id);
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
  drawer.setState({ loading: true, showConfirmButton: false });
  void loadOwners();
  try {
    original.value = id ? await fetchCdnSite(id) : undefined;
    values.value = original.value
      ? siteToForm(original.value)
      : emptySiteForm();
    void loadAccessChoices(values.value.userId).catch((error_) =>
      console.error(safeCdnRequestError(error_)),
    );
    drawer.setState({ showConfirmButton: true });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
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
    await (original.value
      ? updateCdnSite(site, siteUpdatePaths(site, original.value))
      : createCdnSite(site));
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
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
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      class="mb-4"
      type="error"
      :message="error"
      data-testid="site-drawer-error"
    />
    <SiteEditor
      v-model="values"
      admin
      :acls="acls"
      :cc-groups="ccGroups"
      :waf-libraries="wafLibraries"
      :certificates="certificateOptions"
      :creating="!original"
      :owners="owners"
      :packages="packages"
      @search-owner="loadOwners"
    />
  </Drawer>
</template>
