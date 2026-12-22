<script setup lang="ts">
import { computed } from 'vue';

import { Page } from '@vben/common-ui';
import { formatDateTime } from '@vben/utils';

import {
  useLicenseTerms,
  usePendingOrders,
  useRecentChecks,
  useSellerAuth,
  useSellerOverview,
} from '#/api';
import { endingSoon, expiryByMonth } from '#/components/ui/expiry';
import LineIcon from '#/components/ui/line-icon.vue';
import PageHeader from '#/components/ui/page-header.vue';
import StatusChip from '#/components/ui/status-chip.vue';
import { $t } from '#/locales';

import { formatCell } from '../format';

const auth = useSellerAuth();
const query = useSellerOverview();
const canLicenses = auth.can('cdn:license_license:read');
const canOrders = auth.can('cdn:license_order:read');
const canChecks = auth.can('cdn:license_check_event:read');
const terms = useLicenseTerms(canLicenses);
const orders = usePendingOrders(canOrders);
const checks = useRecentChecks(canChecks);

const count = (value: string | undefined) => Number(value ?? 0);
const total = computed(() => count(query.data.value?.licenses));
// 环形图各段：长度是百分比，起点是前面各段之和。 / Donut arcs, in percent.
const arcs = computed(() => {
  let used = 0;
  return (['active', 'suspended', 'revoked'] as const).map((state) => {
    const share = total.value
      ? (count(query.data.value?.[state]) / total.value) * 100
      : 0;
    const arc = { offset: -used, share, state };
    used += share;
    return arc;
  });
});
const soon = computed(() =>
  endingSoon(terms.data.value?.items ?? [], Date.now()),
);
const months = computed(() =>
  expiryByMonth(terms.data.value?.items ?? [], Date.now()),
);
const peak = computed(() =>
  Math.max(1, ...months.value.map((item) => item.count)),
);
const pending = computed(() => Number(orders.data.value?.total ?? 0));
function refresh() {
  void query.refetch();
  if (canLicenses) void terms.refetch();
  if (canOrders) void orders.refetch();
  if (canChecks) void checks.refetch();
}
</script>
<template>
  <Page auto-content-height>
    <div data-testid="seller-overview">
      <PageHeader :title="$t('seller.overview')">
        <a-button data-testid="seller-overview-refresh" @click="refresh">
          {{ $t('seller.refresh') }}
        </a-button>
        <RouterLink v-if="canLicenses" to="/seller/licenses">
          <a-button type="primary">{{ $t('seller.issue') }}</a-button>
        </RouterLink>
      </PageHeader>

      <a-spin v-if="query.isPending.value" data-testid="seller-loading" />
      <a-alert
        v-else-if="query.isError.value"
        :message="$t('seller.failed')"
        type="error"
        data-testid="seller-error"
      >
        <template #action>
          <a-button @click="query.refetch()">
            {{ $t('seller.retry') }}
          </a-button>
        </template>
      </a-alert>
      <div v-else data-testid="seller-overview-values">
        <div class="lc-stats">
          <article class="lc-sheet lc-stat lc-stat--blue">
            <div class="lc-stat-icon">
              <LineIcon name="key" :size="24" />
            </div>
            <a-statistic
              :title="$t('seller.validLicenses')"
              :value="query.data.value?.active || '0'"
            />
          </article>
          <article v-if="canLicenses" class="lc-sheet lc-stat lc-stat--warn">
            <div class="lc-stat-icon">
              <LineIcon name="bolt" :size="24" />
            </div>
            <div>
              <p>{{ $t('seller.endingSoon') }}</p>
              <strong>{{ terms.data.value ? soon : '—' }}</strong>
            </div>
          </article>
          <article v-if="canOrders" class="lc-sheet lc-stat lc-stat--bad">
            <div class="lc-stat-icon">
              <LineIcon name="cart" :size="24" />
            </div>
            <div>
              <p>{{ $t('seller.pendingOrders') }}</p>
              <strong>{{ orders.data.value ? pending : '—' }}</strong>
            </div>
          </article>
          <article class="lc-sheet lc-stat lc-stat--ok">
            <div class="lc-stat-icon">
              <LineIcon name="server" :size="24" />
            </div>
            <a-statistic
              :title="$t('seller.bound')"
              :value="query.data.value?.bound || '0'"
            />
          </article>
          <article class="lc-sheet lc-stat lc-stat--violet">
            <div class="lc-stat-icon">
              <LineIcon name="users" :size="24" />
            </div>
            <a-statistic
              :title="$t('seller.customers')"
              :value="query.data.value?.customers || '0'"
            />
          </article>
        </div>

        <div class="lc-charts">
          <section v-if="canLicenses" class="lc-sheet">
            <div class="lc-head">
              <h2 class="lc-sheet-title">{{ $t('seller.expiryChart') }}</h2>
              <span v-if="terms.data.value?.partial" class="lc-quiet">
                {{ $t('seller.expiryPartial') }}
              </span>
            </div>
            <a-spin v-if="terms.isPending.value" />
            <p v-else-if="terms.isError.value" class="lc-quiet">
              {{ $t('seller.failed') }}
            </p>
            <ol v-else class="lc-bars">
              <li v-for="item in months" :key="`${item.year}-${item.month}`">
                <span class="lc-bar-count">{{ item.count || '' }}</span>
                <span class="lc-bar-track">
                  <span
                    class="lc-bar-fill"
                    :style="{ height: `${(item.count / peak) * 100}%` }"
                  ></span>
                </span>
                <span class="lc-bar-month">
                  {{ $t('seller.month', { month: item.month }) }}
                </span>
              </li>
            </ol>
          </section>
          <section class="lc-sheet">
            <h2 class="lc-sheet-title">{{ $t('seller.statusChart') }}</h2>
            <div class="lc-donut">
              <div class="lc-ring">
                <svg viewBox="0 0 42 42" aria-hidden="true">
                  <circle class="lc-ring-track" cx="21" cy="21" r="15.915" />
                  <circle
                    v-for="arc in arcs"
                    :key="arc.state"
                    :class="`lc-ring--${arc.state}`"
                    cx="21"
                    cy="21"
                    r="15.915"
                    :stroke-dasharray="`${arc.share} ${100 - arc.share}`"
                    :stroke-dashoffset="arc.offset"
                  />
                </svg>
                <a-statistic
                  :title="$t('seller.licenses')"
                  :value="query.data.value?.licenses || '0'"
                />
              </div>
              <ul>
                <li class="lc-key lc-key--active">
                  <span>{{ $t('seller.active') }}</span>
                  <b>{{ query.data.value?.active || '0' }}</b>
                </li>
                <li class="lc-key lc-key--suspended">
                  <a-statistic
                    :title="$t('seller.suspended')"
                    :value="query.data.value?.suspended || '0'"
                  />
                </li>
                <li class="lc-key lc-key--revoked">
                  <a-statistic
                    :title="$t('seller.revoked')"
                    :value="query.data.value?.revoked || '0'"
                  />
                </li>
              </ul>
            </div>
          </section>
        </div>
      </div>

      <div class="lc-columns">
        <section v-if="canOrders" class="lc-sheet">
          <div class="lc-head">
            <h2 class="lc-sheet-title">{{ $t('seller.pendingOrders') }}</h2>
            <RouterLink to="/seller/orders">{{ $t('seller.all') }}</RouterLink>
          </div>
          <a-spin v-if="orders.isPending.value" />
          <p v-else-if="orders.isError.value" class="lc-quiet">
            {{ $t('seller.failed') }}
          </p>
          <p v-else-if="!orders.data.value?.items?.length" class="lc-quiet">
            {{ $t('seller.noPendingOrders') }}
          </p>
          <ul v-else class="lc-list">
            <li v-for="order in orders.data.value.items" :key="order.id">
              <span class="lc-mono">{{ order.number }}</span>
              <span>{{ order.amountDue }} {{ order.currency }}</span>
              <span class="lc-quiet">
                {{ formatDateTime(order.createdAt ?? '') }}
              </span>
            </li>
          </ul>
        </section>
        <section v-if="canChecks" class="lc-sheet">
          <div class="lc-head">
            <h2 class="lc-sheet-title">{{ $t('seller.recentChecks') }}</h2>
            <RouterLink to="/seller/check-events">
              {{ $t('seller.all') }}
            </RouterLink>
          </div>
          <a-spin v-if="checks.isPending.value" />
          <p v-else-if="checks.isError.value" class="lc-quiet">
            {{ $t('seller.failed') }}
          </p>
          <p v-else-if="!checks.data.value?.items?.length" class="lc-quiet">
            {{ $t('seller.empty') }}
          </p>
          <ul v-else class="lc-list">
            <li v-for="item in checks.data.value.items" :key="item.id">
              <StatusChip
                :value="item.result"
                :label="formatCell('result', item.result)"
              />
              <span>
                {{ $t('seller.licenseNo', { id: item.licenseId }) }}
                <span class="lc-mono lc-quiet">{{ item.sourceIp }}</span>
              </span>
              <span class="lc-quiet">
                {{ formatDateTime(item.createdAt ?? '') }}
              </span>
            </li>
          </ul>
        </section>
      </div>
    </div>
  </Page>
</template>
<style scoped>
.lc-stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 16px;
}

.lc-stats .lc-sheet,
.lc-charts .lc-sheet,
.lc-columns .lc-sheet {
  margin: 0;
}

.lc-stat {
  --tone: var(--lc-blue);

  display: flex;
  gap: 14px;
  align-items: center;
}

.lc-stat--warn {
  --tone: var(--lc-warn);
}

.lc-stat--bad {
  --tone: var(--lc-bad);
}

.lc-stat--ok {
  --tone: var(--lc-ok);
}

.lc-stat--violet {
  --tone: var(--lc-violet);
}

.lc-stat-icon {
  display: inline-flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 46px;
  height: 46px;
  color: var(--tone);
  background: color-mix(in srgb, var(--tone) 13%, transparent);
  border-radius: 13px;
}

.lc-stat p {
  margin: 0 0 4px;
  color: var(--lc-muted);
}

.lc-stat strong,
.lc-stat :deep(.ant-statistic-content) {
  display: block;
  font-size: 28px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
  color: var(--lc-text);
}

.lc-stat :deep(.ant-statistic-title),
.lc-donut :deep(.ant-statistic-title) {
  color: var(--lc-muted);
}

.lc-charts {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
  gap: 16px;
  margin-top: 16px;
}

.lc-head {
  display: flex;
  gap: 12px;
  align-items: baseline;
  justify-content: space-between;
}

.lc-quiet {
  color: var(--lc-muted);
}

.lc-bars {
  display: grid;
  grid-template-columns: repeat(12, minmax(0, 1fr));
  gap: 6px;
  padding: 0;
  margin: 14px 0 0;
  text-align: center;
  list-style: none;
}

.lc-bars li {
  display: flex;
  flex-direction: column;
  gap: 6px;
  align-items: center;
}

.lc-bar-count {
  height: 18px;
  font-size: 12px;
  color: var(--lc-muted);
}

.lc-bar-track {
  display: flex;
  align-items: flex-end;
  width: min(26px, 100%);
  height: 150px;
  background: var(--lc-wash);
  border-radius: 7px;
}

.lc-bar-fill {
  width: 100%;
  background: linear-gradient(var(--lc-cyan), var(--lc-blue));
  border-radius: 7px;
}

.lc-bar-month {
  font-size: 12px;
  color: var(--lc-muted);
  white-space: nowrap;
}

.lc-donut {
  display: flex;
  flex-wrap: wrap;
  gap: 24px;
  align-items: center;
  margin-top: 14px;
}

.lc-ring {
  position: relative;
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 176px;
  height: 176px;
  text-align: center;
}

.lc-ring svg {
  position: absolute;
  inset: 0;
  fill: none;
  stroke-width: 5;
  transform: rotate(-90deg);
}

.lc-ring-track {
  stroke: var(--lc-wash);
}

.lc-ring--active {
  stroke: var(--lc-blue);
}

.lc-ring--suspended {
  stroke: var(--lc-warn);
}

.lc-ring--revoked {
  stroke: var(--lc-bad);
}

.lc-ring :deep(.ant-statistic-content) {
  font-size: 30px;
  font-weight: 700;
  color: var(--lc-text);
}

.lc-donut ul {
  flex: 1;
  min-width: 150px;
  padding: 0;
  margin: 0;
  list-style: none;
}

.lc-key,
.lc-key :deep(.ant-statistic) {
  display: flex;
  gap: 9px;
  align-items: center;
}

.lc-key {
  padding: 9px 0;
  border-bottom: 1px dashed var(--lc-line);
}

.lc-key::before {
  flex: none;
  width: 9px;
  height: 9px;
  content: '';
  background: var(--lc-blue);
  border-radius: 3px;
}

.lc-key--suspended::before {
  background: var(--lc-warn);
}

.lc-key--revoked::before {
  background: var(--lc-bad);
}

.lc-key b,
.lc-key :deep(.ant-statistic-content) {
  margin-left: auto;
  font-size: 15px;
  font-weight: 700;
  color: var(--lc-text);
}

.lc-key :deep(.ant-statistic) {
  flex: 1;
}

.lc-key > span,
.lc-key :deep(.ant-statistic-title) {
  margin: 0;
  font-size: 14px;
  color: var(--lc-muted);
}

.lc-columns {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(380px, 1fr));
  gap: 16px;
  margin-top: 16px;
}

.lc-list {
  padding: 0;
  margin: 8px 0 0;
  list-style: none;
}

.lc-list li {
  display: grid;
  grid-template-columns: minmax(130px, auto) 1fr auto;
  gap: 4px 16px;
  align-items: center;
  padding: 10px 0;
  border-bottom: 1px solid var(--lc-line);
}

.lc-list li > * {
  justify-self: start;
}

.lc-list li:last-child {
  border: 0;
}

@media (max-width: 560px) {
  html .lc-charts,
  html .lc-columns {
    grid-template-columns: minmax(0, 1fr);
  }

  html .lc-list li {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
