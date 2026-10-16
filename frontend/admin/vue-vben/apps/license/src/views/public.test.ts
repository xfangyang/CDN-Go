import type { VueWrapper } from '@vue/test-utils';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import Home from './home.vue';
import Guide from './install-guide.vue';

const { site, packages } = vi.hoisted(() => ({
  site: vi.fn(),
  packages: vi.fn(),
}));
vi.mock('#/api/public-client', () => ({
  publicClient: { storeCatalogService: { Site: site, Packages: packages } },
}));
vi.mock('@vben/common-ui', () => ({
  Page: { template: '<main><slot /></main>' },
}));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));

let wrapper: undefined | VueWrapper;
let query: QueryClient;
function render(component: typeof Guide | typeof Home) {
  query = new QueryClient({
    defaultOptions: { queries: { gcTime: Infinity } },
  });
  wrapper = mount(component, {
    global: {
      plugins: [[VueQueryPlugin, { queryClient: query }]],
      stubs: {
        Page: { template: '<main><slot /></main>' },
        RouterLink: { template: '<a><slot /></a>' },
        ACard: { template: '<section><slot /></section>' },
        ASpace: { template: '<section><slot /></section>' },
        AAlert: {
          props: ['message'],
          template: '<section>{{message}}<slot name="action" /></section>',
        },
        AEmpty: {
          props: ['description'],
          template: '<section>{{description}}</section>',
        },
        ASpin: { template: '<section><slot /></section>' },
        AButton: { template: '<button><slot /></button>' },
        ADescriptions: { template: '<section><slot /></section>' },
        ADescriptionsItem: { template: '<section><slot /></section>' },
        ATooltip: { template: '<section><slot /></section>' },
      },
    },
  });
  return wrapper;
}
beforeEach(() => {
  site.mockReset();
  packages.mockReset();
  packages.mockResolvedValue({ items: [], total: '0' });
});
afterEach(() => {
  wrapper?.unmount();
  query?.clear();
  vi.restoreAllMocks();
});

// M1-08 / §14.1 / §17.1: replace the old demo tests with real API adapters.
describe('m1-08 public presentation states', () => {
  it('shows loading followed by an honest empty site and catalog', async () => {
    let finish: (value: object) => void = () => {};
    site.mockImplementation(
      () =>
        new Promise<object>((resolve) => {
          finish = resolve;
        }),
    );
    const page = render(Home);
    expect(page.find('[data-testid="portal-loading"]').exists()).toBe(true);
    finish({});
    await flushPromises();
    expect(page.find('[data-testid="portal-empty"]').exists()).toBe(true);
    expect(page.find('[data-testid="catalog-empty"]').exists()).toBe(true);
  });
  it('logs original errors and retries to a text-only public site', async () => {
    const failure = new Error('TEST ONLY public failure');
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    site.mockRejectedValueOnce(failure).mockResolvedValueOnce({
      title: '<script>TEST ONLY</script>',
      description: 'TEST ONLY product',
    });
    const page = render(Home);
    await flushPromises();
    expect(page.find('[data-testid="portal-error"]').exists()).toBe(true);
    expect(log).toHaveBeenCalledWith('[PublicSite]', failure);
    await page.get('[data-testid="portal-retry"]').trigger('click');
    await flushPromises();
    expect(page.get('[data-testid="portal-success"]').text()).toContain(
      '<script>TEST ONLY</script>',
    );
    expect(page.find('script').exists()).toBe(false);
    await page.get('[data-testid="portal-refresh"]').trigger('click');
    await flushPromises();
    expect(site).toHaveBeenCalledTimes(3);
  });
  it('does not render a stale purchasable catalog after a refresh error', async () => {
    site.mockResolvedValue({});
    packages
      .mockResolvedValueOnce({
        items: [
          {
            id: '9007199254740993',
            name: 'TEST ONLY package',
            price: '10.123456',
          },
        ],
      })
      .mockRejectedValue(new Error('TEST ONLY catalog unavailable'));
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const page = render(Home);
    await flushPromises();
    expect(page.get('[data-testid="catalog-package"]').text()).toContain(
      '10.12',
    );
    await query.refetchQueries({ queryKey: ['public', 'catalog'] });
    await flushPromises();
    expect(page.find('[data-testid="catalog-error"]').exists()).toBe(true);
    expect(page.find('[data-testid="catalog-package"]').exists()).toBe(false);
  });
  it('provides guide loading, empty, error, retry and escaped successful content', async () => {
    let finish: (value: object) => void = () => {};
    site.mockImplementationOnce(
      () =>
        new Promise<object>((resolve) => {
          finish = resolve;
        }),
    );
    const page = render(Guide);
    expect(page.find('[data-testid="guide-loading"]').exists()).toBe(true);
    finish({ title: 'TEST ONLY' });
    await flushPromises();
    expect(page.find('[data-testid="guide-empty"]').exists()).toBe(true);
    site.mockRejectedValueOnce(new Error('TEST ONLY guide unavailable'));
    vi.spyOn(console, 'error').mockImplementation(() => {});
    await query.refetchQueries({ queryKey: ['public', 'site'] });
    await flushPromises();
    expect(page.find('[data-testid="guide-error"]').exists()).toBe(true);
    site.mockResolvedValueOnce({
      installationGuide: '<img src=x onerror=TEST_ONLY>',
    });
    await page.get('[data-testid="guide-error"] button').trigger('click');
    await flushPromises();
    expect(page.get('[data-testid="store-install-guide"]').text()).toContain(
      '<img',
    );
    expect(page.find('img').exists()).toBe(false);
  });
});
