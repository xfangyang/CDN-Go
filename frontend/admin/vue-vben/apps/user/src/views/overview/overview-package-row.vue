<script setup lang="ts">
import type { UserPackage } from '#/api';

import { computed, ref, toRef } from 'vue';

import { StatusPill } from '@vben/icons/cdn';

import {
  amountText,
  byteAmount,
  useOwnedTrafficPacks,
  usePackagePurchaseOptions,
} from '#/api';
import { $t } from '#/locales';

const props = defineProps<{ expires: string; item: UserPackage }>();

const id = toRef(() => props.item.id);
// 生效额度含已购升级包；套餐快照只是购买时的额度。 / R-PKG-07
const options = usePackagePurchaseOptions(id);
const packs = useOwnedTrafficPacks(id, ref(1), 100);

const used = computed(() => Number(props.item.usedBytes ?? 0));
const quota = computed(() =>
  Number(
    options.data.value?.effectiveSnapshot?.trafficQuotaBytes ??
      props.item.snapshot?.trafficQuotaBytes ??
      0,
  ),
);
const packLeft = computed(() =>
  (packs.data.value?.items ?? []).reduce(
    (sum, pack) => sum + Number(pack.remainingBytes ?? 0),
    0,
  ),
);
const exhausted = computed(() =>
  (props.item.disableReasons ?? []).includes(
    'USER_PACKAGE_DISABLE_REASON_TRAFFIC_EXHAUSTED',
  ),
);
const percent = computed(() =>
  quota.value > 0
    ? Math.min(100, Math.round((used.value / quota.value) * 100))
    : 0,
);
// 流量包还有余量时，月额度用满不代表会停服。 / R-PKG-09
const alarm = computed(
  () => exhausted.value || (percent.value >= 90 && packLeft.value === 0),
);
</script>
<template>
  <div class="mb-4">
    <div class="flex justify-between gap-3 text-sm">
      <span class="font-medium">{{ item.name }}</span>
      <StatusPill v-if="quota > 0" :tone="alarm ? 'red' : 'blue'">
        {{ exhausted ? $t('overview.trafficExhausted') : `${percent}%` }}
      </StatusPill>
    </div>
    <div class="text-muted-foreground mt-1 flex justify-between text-xs">
      <span>
        {{ $t('overview.used', { value: amountText(byteAmount(used)) }) }}
      </span>
      <span>
        {{
          quota > 0
            ? amountText(byteAmount(quota))
            : $t('overview.unlimitedTraffic')
        }}
      </span>
    </div>
    <a-progress
      :percent="percent"
      :show-info="false"
      :status="alarm ? 'exception' : 'normal'"
      :stroke-color="alarm ? undefined : { from: '#1668dc', to: '#4fb0f5' }"
      size="small"
    />
    <div class="text-muted-foreground flex justify-between text-xs">
      <span>
        {{
          quota > 0 && packLeft > 0
            ? $t('overview.packRemaining', {
                value: amountText(byteAmount(packLeft)),
              })
            : ''
        }}
      </span>
      <span>{{ expires }}</span>
    </div>
  </div>
</template>
