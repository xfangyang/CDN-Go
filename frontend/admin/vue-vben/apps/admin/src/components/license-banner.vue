<script setup lang="ts">
import { computed } from 'vue';

import { useMasterLicense } from '#/api';
import { $t } from '#/locales';

const state = useMasterLicense();
const warning = computed(
  () => state.data.value?.runtime?.mode === 'LICENSE_RUN_MODE_FULL_WARNING',
);
const blocked = computed(
  () => state.data.value && !state.data.value.runtime?.writable,
);
</script>
<template>
  <a-alert
    v-if="state.isError.value"
    type="warning"
    :message="$t('license.statusUnavailable')"
    data-testid="license-banner-unavailable"
  />
  <a-alert
    v-else-if="warning || blocked"
    :type="warning ? 'warning' : 'error'"
    :message="$t(warning ? 'license.warning' : 'license.readOnly')"
    data-testid="license-banner"
  />
</template>
