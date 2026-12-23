import type { UserPackage } from '#/api';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { useUserAuth } from '#/stores/auth';

import PackageRow from './overview-package-row.vue';

const { options, packs } = vi.hoisted(() => ({
  options: vi.fn(),
  packs: vi.fn(),
}));
vi.mock('#/api/client', () => ({
  userApi: {
    myUserPackageService: {
      GetPurchaseOptions: options,
      ListOwnedTrafficPacks: packs,
    },
  },
}));
vi.mock('#/locales', () => ({
  $t: (key: string, values?: { value?: string }) =>
    values?.value ? `${key} ${values.value}` : key,
}));

const stubs = {
  AProgress: {
    props: ['percent', 'status'],
    template: '<i data-testid="bar">{{ percent }} {{ status }}</i>',
  },
};

async function mountRow(item: object) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { gcTime: Infinity, retry: false } },
  });
  const page = mount(PackageRow, {
    props: { expires: '2027-01-01 00:00:00', item: item as UserPackage },
    global: { plugins: [[VueQueryPlugin, { queryClient }]], stubs },
  });
  await flushPromises();
  return page;
}

const sold = {
  id: '1',
  name: 'test-only-package',
  snapshot: { trafficQuotaBytes: '204800' },
  usedBytes: '376453',
};

describe('overview package row', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    useUserAuth().token = 'test-only-token';
    options.mockReset();
    packs.mockReset();
    options.mockResolvedValue({
      effectiveSnapshot: { trafficQuotaBytes: '307200' },
    });
    packs.mockResolvedValue({ items: [], total: '0' });
  });

  it('r-PKG-07 counts upgrade packs in the quota', async () => {
    const page = await mountRow(sold);
    expect(page.text()).toContain('300.00 KB');
    expect(page.text()).not.toContain('200.00 KB');
  });

  it('r-PKG-09 shows what is left in traffic packs and does not raise the alarm', async () => {
    packs.mockResolvedValue({
      items: [{ remainingBytes: '104857600' }, { remainingBytes: '0' }],
      total: '2',
    });
    const page = await mountRow(sold);
    expect(page.text()).toContain('overview.packRemaining 100.00 MB');
    expect(page.get('[data-testid="bar"]').text()).toBe('100 normal');
  });

  it('r-PKG-10 marks an exhausted package', async () => {
    const page = await mountRow({
      ...sold,
      disableReasons: ['USER_PACKAGE_DISABLE_REASON_TRAFFIC_EXHAUSTED'],
    });
    expect(page.text()).toContain('overview.trafficExhausted');
    expect(page.get('[data-testid="bar"]').text()).toBe('100 exception');
  });

  it('r-PKG-10 warns when the quota is nearly used and no pack is left', async () => {
    const page = await mountRow({ ...sold, usedBytes: '290000' });
    expect(page.get('[data-testid="bar"]').text()).toBe('94 exception');
  });
});
