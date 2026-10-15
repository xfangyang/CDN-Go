import type { VueWrapper } from '@vue/test-utils';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import Home from './home.vue';

const { read } = vi.hoisted(() => ({ read: vi.fn() }));
vi.mock('#/api/client', () => ({ apiClient: { portal: { read } } }));
vi.mock('#/api/store-client', () => ({
  storeClient: {
    storeCatalogService: { Packages: async () => ({ items: [], total: '0' }) },
  },
}));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
}));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));

let wrapper: undefined | VueWrapper;
let queryClient: QueryClient;

function mountHome() {
  queryClient = new QueryClient({
    defaultOptions: { queries: { gcTime: Infinity } },
  });
  wrapper = mount(Home, {
    global: {
      plugins: [[VueQueryPlugin, { queryClient }]],
      stubs: {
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
      },
    },
  });
  return wrapper;
}

beforeEach(() => {
  read.mockReset();
});
afterEach(() => {
  wrapper?.unmount();
  queryClient?.clear();
  vi.restoreAllMocks();
});

// M0-07：验证展示状态和测试适配器边界。 / Verify presentation states and test adapter boundaries.
describe('m0-07 portal presentation', () => {
  it('shows loading until the adapter resolves and then an honest empty state', async () => {
    let resolve: ((value: null) => void) | undefined;
    read.mockImplementation(
      () =>
        new Promise<null>((done) => {
          resolve = done;
        }),
    );
    const page = mountHome();
    expect(page.find('[data-testid="portal-loading"]').exists()).toBe(true);
    expect(page.text()).toContain('store.paymentRule');
    resolve?.(null);
    await flushPromises();
    expect(page.find('[data-testid="portal-loading"]').exists()).toBe(false);
    expect(page.find('[data-testid="portal-empty"]').exists()).toBe(true);
  });

  it('logs the original failure and retries to a successful presentation', async () => {
    const failure = new Error('Test-only portal failure');
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    read.mockRejectedValueOnce(failure).mockResolvedValueOnce({
      title: 'Test-only response',
      description: 'Test-only content',
    });
    const page = mountHome();
    await flushPromises();
    expect(page.find('[data-testid="portal-error"]').exists()).toBe(true);
    expect(log).toHaveBeenCalledWith('[PortalContent]', failure);
    await page.get('[data-testid="portal-retry"]').trigger('click');
    await flushPromises();
    expect(read).toHaveBeenCalledTimes(2);
    expect(page.find('[data-testid="portal-error"]').exists()).toBe(false);
    expect(page.get('[data-testid="portal-success"]').text()).toContain(
      'Test-only response',
    );
  });

  it('renders content as text and refreshes through the same adapter', async () => {
    read.mockResolvedValue({
      title: '<script>test-only</script>',
      description: 'Test-only content',
    });
    const page = mountHome();
    await flushPromises();
    expect(page.get('[data-testid="portal-success"]').text()).toContain(
      '<script>test-only</script>',
    );
    expect(page.find('script').exists()).toBe(false);
    await page.get('[data-testid="portal-refresh"]').trigger('click');
    await flushPromises();
    expect(read).toHaveBeenCalledTimes(2);
  });
});
