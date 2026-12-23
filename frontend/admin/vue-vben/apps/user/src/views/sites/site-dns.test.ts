import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import SiteDns from './site-dns.vue';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('ant-design-vue', () => ({
  Alert: { props: ['message'], template: '<div>{{ message }}</div>' },
  Button: { template: '<button><slot /></button>' },
  Modal: { template: '<div><slot /></div>' },
  Table: { template: '<div />' },
  Tag: { template: '<span><slot /></span>' },
}));

function open(autoResolve: boolean) {
  const api = {
    checkDns: vi.fn().mockResolvedValue({ results: [] }),
    resolveDns: vi.fn().mockResolvedValue({
      records: [
        {
          domain: 'www.example.test',
          result: 'SITE_DNS_RESOLVE_RESULT_CREATED',
        },
      ],
    }),
  };
  const wrapper = mount(SiteDns, {
    global: { mocks: { $t: (key: string) => key } },
    props: { api, autoResolve, open: false, siteId: '7' },
  });
  return { api, wrapper };
}

describe('site DNS dialog', () => {
  it('only adds records when asked (R-SITE-13)', async () => {
    const { api, wrapper } = open(false);
    await wrapper.setProps({ open: true });
    await flushPromises();
    expect(api.resolveDns).not.toHaveBeenCalled();
    await wrapper.find('[data-testid="site-dns-resolve"]').trigger('click');
    await flushPromises();
    expect(api.resolveDns).toHaveBeenCalledWith('7');
    expect(wrapper.text()).toContain(
      'site.dnsResolve.SITE_DNS_RESOLVE_RESULT_CREATED',
    );
  });

  it('adds records at once after a new site (R-SITE-13)', async () => {
    const { api, wrapper } = open(true);
    await wrapper.setProps({ open: true });
    await flushPromises();
    expect(api.resolveDns).toHaveBeenCalledWith('7');
    expect(wrapper.text()).toContain('www.example.test');
  });
});
