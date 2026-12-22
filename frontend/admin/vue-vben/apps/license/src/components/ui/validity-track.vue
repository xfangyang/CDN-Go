<script setup lang="ts">
import { computed } from 'vue';

import { $t } from '#/locales';

import { validity } from './validity';

const props = defineProps<{ from?: string; status?: string; to?: string }>();
const term = computed(() => validity(props.from, props.to, Date.now()));
// 暂停或吊销的授权不谈“剩余多少天”。 / No countdown unless the licence is live.
const live = computed(
  () => !props.status || props.status === 'LICENSE_STATUS_ACTIVE',
);
</script>
<template>
  <span
    v-if="term"
    class="lc-term"
    :class="[live ? `lc-term--${term.state}` : '']"
  >
    <span class="lc-term-bar" aria-hidden="true">
      <span :style="{ width: `${term.used}%` }"></span>
    </span>
    <span v-if="live">
      {{
        term.state === 'expired'
          ? $t('portal.expired')
          : $t('portal.daysLeft', { days: term.daysLeft })
      }}
    </span>
    <span v-else>—</span>
  </span>
  <span v-else>—</span>
</template>
<style scoped>
.lc-term {
  display: inline-flex;
  gap: 10px;
  align-items: center;
  color: var(--lc-muted);
  white-space: nowrap;
}

.lc-term-bar {
  position: relative;
  width: 72px;
  height: 5px;
  overflow: hidden;
  background: var(--lc-line);
  border-radius: 3px;
}

.lc-term-bar > span {
  position: absolute;
  inset: 0 auto 0 0;
  background: currentcolor;
}

.lc-term--running {
  color: var(--lc-ok);
}

.lc-term--ending {
  color: var(--lc-warn);
}

.lc-term--expired {
  color: var(--lc-bad);
}
</style>
