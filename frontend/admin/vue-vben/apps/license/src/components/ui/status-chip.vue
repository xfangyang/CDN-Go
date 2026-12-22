<script setup lang="ts">
import { computed } from 'vue';

const props = defineProps<{ label: string; value?: string }>();
const tones: Record<string, 'bad' | 'ok' | 'warn'> = {
  APPROVED: 'ok',
  AWAITING_TRANSFER: 'warn',
  EXPIRED: 'bad',
  FAILED: 'bad',
  HTTPS_REQUIRED: 'bad',
  INVALID_REQUEST: 'bad',
  IP_MISMATCH: 'bad',
  LICENSE_STATUS_ACTIVE: 'ok',
  LICENSE_STATUS_REVOKED: 'bad',
  LICENSE_STATUS_SUSPENDED: 'warn',
  MACHINE_MISMATCH: 'bad',
  OK: 'ok',
  PENDING_REVIEW: 'warn',
  REJECTED: 'bad',
  RETRY: 'warn',
  REVOKED: 'bad',
  SUCCEEDED: 'ok',
  SUSPENDED: 'warn',
  UNAVAILABLE: 'warn',
};
const tone = computed(() => tones[props.value ?? ''] ?? 'none');
</script>
<template>
  <span class="lc-chip" :class="[`lc-chip--${tone}`]">{{ label }}</span>
</template>
<style scoped>
.lc-chip {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 1px 9px;
  font-size: 12.5px;
  line-height: 20px;
  color: var(--lc-muted);
  white-space: nowrap;
  background: color-mix(in srgb, currentcolor 12%, transparent);
  border-radius: 6px;
}

.lc-chip::before {
  width: 6px;
  height: 6px;
  content: '';
  background: currentcolor;
  border-radius: 50%;
}

.lc-chip--ok {
  color: var(--lc-ok);
}

.lc-chip--warn {
  color: var(--lc-warn);
}

.lc-chip--bad {
  color: var(--lc-bad);
}
</style>
