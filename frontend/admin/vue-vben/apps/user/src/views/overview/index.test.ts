import type { VueWrapper } from '@vue/test-utils';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { useUserAuth } from '#/stores/auth';

import Overview from './index.vue';

const { read, network, top, summary } = vi.hoisted(() => ({
  network: vi.fn(),
  read: vi.fn(),
  summary: vi.fn(),
  top: vi.fn(),
}));
vi.mock('#/api/client', () => ({
  userApi: {
    userPortalService: {
      GetNetwork: network,
      GetOverview: read,
      GetSummary: summary,
      GetTop: top,
    },
  },
}));
vi.mock('@vben/plugins/echarts', () => ({
  EchartsUI: { template: '<div />' },
  useEcharts: () => ({ renderEcharts: vi.fn() }),
}));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
}));
vi.mock('#/locales', () => ({
  $t: (key: string, values?: { name?: string }) => values?.name || key,
}));

let wrapper: undefined | VueWrapper;
let queryClient: QueryClient;

function mountOverview() {
  queryClient = new QueryClient({
    defaultOptions: { queries: { gcTime: Infinity } },
  });
  wrapper = mount(Overview, {
    global: {
      plugins: [[VueQueryPlugin, { queryClient }]],
      stubs: {
        ARow: { template: '<section><slot /></section>' },
        ACol: { template: '<section><slot /></section>' },
        ADescriptions: { template: '<section><slot /></section>' },
        ADescriptionsItem: { template: '<section><slot /></section>' },
        ATypographyTitle: { template: '<section><slot /></section>' },
        RouterLink: { template: '<a><slot /></a>' },
        ASpace: { template: '<section><slot /></section>' },
        ACard: { template: '<section><slot /></section>' },
        AAlert: {
          props: ['message', 'description'],
          template: '<section>{{ message }} {{ description }}</section>',
        },
        AEmpty: {
          props: ['description'],
          template: '<section>{{ description }}</section>',
        },
        ASpin: { template: '<section><slot /></section>' },
        AButton: { template: '<button><slot /></button>' },
        ARangePicker: true,
        ASegmented: true,
        ASelect: true,
        ATable: {
          props: ['dataSource'],
          template:
            '<ul><li v-for="row in dataSource" :key="row.id">{{ row.name }} {{ row.bytes }}</li></ul>',
        },
      },
    },
  });
  return wrapper;
}

beforeEach(() => {
  read.mockReset();
  network.mockReset().mockResolvedValue({ current: {}, previous: {} });
  summary.mockReset().mockResolvedValue({ usage: {} });
  top.mockReset().mockResolvedValue({ available: true, items: [] });
  setActivePinia(createPinia());
  useUserAuth().token = 'test-only-portal-session';
});
afterEach(() => {
  wrapper?.unmount();
  queryClient?.clear();
  vi.restoreAllMocks();
});

// M0-07：验证展示状态和测试适配器边界。 / Verify presentation states and test adapter boundaries.
describe('m2-07 R-STAT-01 real portal states and safe text', () => {
  it('shows loading until the API resolves and then an honest empty state', async () => {
    let resolve: ((value: null) => void) | undefined;
    read.mockImplementation(
      () =>
        new Promise<null>((done) => {
          resolve = done;
        }),
    );
    const page = mountOverview();
    expect(page.find('[data-testid="portal-loading"]').exists()).toBe(true);
    resolve?.(null);
    await flushPromises();
    expect(page.find('[data-testid="portal-loading"]').exists()).toBe(false);
    expect(page.find('[data-testid="portal-empty"]').exists()).toBe(true);
  });

  it('keeps a request failure visible and retries to a successful presentation', async () => {
    const failure = new Error('Test-only portal failure');
    read.mockRejectedValueOnce(failure).mockResolvedValueOnce({
      account: { username: 'Test-only response' },
      announcements: '0',
      unreadMessages: '0',
      messages: '0',
    });
    const page = mountOverview();
    await flushPromises();
    expect(page.find('[data-testid="portal-error"]').exists()).toBe(true);
    await page.get('[data-testid="portal-retry"]').trigger('click');
    await flushPromises();
    expect(read).toHaveBeenCalledTimes(2);
    expect(page.find('[data-testid="portal-error"]').exists()).toBe(false);
    expect(page.get('[data-testid="portal-success"]').text()).toContain(
      'Test-only response',
    );
  });

  it('renders content as text and refreshes through the generated user API', async () => {
    read.mockResolvedValue({
      account: { username: '<script>test-only</script>' },
      announcements: '0',
      unreadMessages: '0',
      messages: '0',
    });
    const page = mountOverview();
    await flushPromises();
    expect(page.get('[data-testid="portal-success"]').text()).toContain(
      '<script>test-only</script>',
    );
    expect(page.find('script').exists()).toBe(false);
    await page.get('[data-testid="portal-refresh"]').trigger('click');
    await flushPromises();
    expect(read).toHaveBeenCalledTimes(2);
  });
  it('m2-07 shows the real announcement preview as escaped text and keeps the full-list link', async () => {
    read.mockResolvedValue({
      account: { username: 'test-only-reader' },
      announcements: '1',
      messages: '0',
      unreadMessages: '0',
      recentAnnouncements: [
        { id: '17', title: '<script>test-only-announcement</script>' },
      ],
    });
    const page = mountOverview();
    await flushPromises();
    expect(
      page.get('[data-testid="overview-announcement-preview"]').text(),
    ).toContain('<script>test-only-announcement</script>');
    expect(page.find('script').exists()).toBe(false);
    // Section C: no placeholder cards for data the portal does not have.
    expect(page.text()).not.toContain('overview.notConnected');
    expect(page.find('[data-testid="overview-balance"]').exists()).toBe(false);
    expect(page.find('[data-testid="overview-packages"]').exists()).toBe(false);
  });

  it('m8-06 R-STAT-01 shows the account figures it was given and no invented ones', async () => {
    read.mockResolvedValue({
      account: { id: 3, username: 'test-only-reader' },
    });
    summary.mockResolvedValue({
      lastLogin: { ip: '203.0.113.4', time: '2026-12-22T00:00:00Z' },
      timeZone: 'Asia/Shanghai',
      usage: { domains: '2' },
    });
    top.mockResolvedValue({
      available: true,
      items: [{ key: 'one.example.test', requests: '3', bytes: '2048' }],
    });
    const page = mountOverview();
    await flushPromises();
    expect(page.text()).toContain('203.0.113.4');
    expect(page.text()).toContain('2026-12-22 08:00:00');
    expect(page.get('[data-testid="overview-usage"]').text()).toContain('2');
    expect(page.text()).not.toContain('overview.usageItem.streams');
    expect(page.text()).toContain('one.example.test 2.00 KB');
    expect(page.text()).toContain('overview.noTraffic');
  });

  it('m8-06 the refresh button rereads the figures as well as the account', async () => {
    read.mockResolvedValue({
      account: { id: 3, username: 'test-only-reader' },
    });
    const page = mountOverview();
    await flushPromises();
    const before = [network.mock.calls.length, top.mock.calls.length];
    await page.get('[data-testid="portal-refresh"]').trigger('click');
    await flushPromises();
    expect(network.mock.calls.length).toBeGreaterThan(before[0] ?? 0);
    expect(top.mock.calls.length).toBeGreaterThan(before[1] ?? 0);
    expect(read).toHaveBeenCalledTimes(2);
  });
});
