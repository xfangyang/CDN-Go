import type { VueWrapper } from '@vue/test-utils';

import type { WafApi, WafRow } from './waf-form';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { emptyRule, emptyWaf } from './waf-form';
import WafPage from './waf-page.vue';

vi.mock('#/locales', () => ({
  $t: (key: string, values?: Record<string, unknown>) =>
    values ? `${key}:${JSON.stringify(values)}` : key,
}));

const library = (id: string, name: string, extra: Partial<WafRow>): WafRow => {
  const rule = emptyRule();
  rule.id = 'm1';
  rule.name = 'block admin';
  const c = rule.groups[0]?.[0];
  if (c) c.values = ['/admin'];
  return {
    ...emptyWaf(),
    id,
    name,
    revision: '1',
    ruleCount: 1,
    rules: [rule],
    usedBySites: '2',
    ...extra,
  };
};

const rows = [
  library('1', 'global-manual', { system: true }),
  library('2', 'feed', {
    lastSyncError: 'network down',
    subscriptionUrl: 'https://example.com/rules.json',
    system: true,
  }),
  library('3', 'preset', { builtin: true, system: true }),
  library('4', 'my-lib', {}),
];

function fakeApi(): WafApi {
  return {
    create: vi.fn(),
    delete: vi.fn(),
    get: vi.fn((id: string) =>
      Promise.resolve(rows.find((r) => r.id === id) as WafRow),
    ),
    list: () =>
      Promise.resolve({
        items: rows,
        limit: '20',
        manualRuleLimit: '50',
        subscriptionRuleLimit: '5000',
      }),
    sync: vi.fn((id: string) =>
      Promise.resolve(rows.find((r) => r.id === id) as WafRow),
    ),
    update: vi.fn(),
  } as unknown as WafApi;
}

let wrapper: undefined | VueWrapper;
afterEach(() => {
  wrapper?.unmount();
  document.body.innerHTML = '';
});

async function mountPage(admin: boolean, api = fakeApi()) {
  wrapper = mount(WafPage, { attachTo: document.body, props: { admin, api } });
  await flushPromises();
  return api;
}

const links = (text: string) =>
  [...document.body.querySelectorAll('a')].filter(
    (a) => a.textContent === text,
  );

describe('m7-09 WAF page', () => {
  it('r-WAF-01 a customer edits only their own libraries; global ones are read only', async () => {
    await mountPage(false);
    expect(document.body.textContent).toContain('global-manual');
    expect(document.body.textContent).toContain('my-lib');
    expect(links('waf.edit')).toHaveLength(1);
    expect(links('waf.view')).toHaveLength(4);
    expect(links('waf.syncNow')).toHaveLength(0);
  });

  it('r-WAF-03 the admin portal edits global libraries but not the preset, and updates a subscription at once', async () => {
    const api = await mountPage(true);
    expect(links('waf.edit')).toHaveLength(2);
    expect(links('waf.delete')).toHaveLength(2);
    expect(links('waf.syncNow')).toHaveLength(1);
    expect(document.body.textContent).toContain('waf.followsRelease');
    expect(document.body.textContent).toContain('network down');
    links('waf.syncNow')[0]?.click();
    await flushPromises();
    expect(api.sync).toHaveBeenCalledWith('2');
  });

  it('does not offer the subscription update on the user portal', async () => {
    const api = fakeApi();
    delete api.sync;
    await mountPage(false, api);
    expect(links('waf.syncNow')).toHaveLength(0);
  });

  it('loads a library with its rules before editing (the list carries a count only)', async () => {
    const api = await mountPage(false);
    links('waf.edit')[0]?.click();
    await flushPromises();
    expect(api.get).toHaveBeenCalledWith('4');
    const name = document.body.querySelector(
      '.ant-modal input',
    ) as HTMLInputElement;
    expect(name.value).toBe('my-lib');
    expect(document.body.textContent).toContain('waf.ruleNo:{"no":1}');
  });

  it('shows the rules of a library read only', async () => {
    await mountPage(false);
    links('waf.view')[0]?.click();
    await flushPromises();
    expect(document.body.textContent).toContain('block admin');
    expect(document.body.textContent).toContain('/admin');
  });

  it('shows the per-user limits to a customer only', async () => {
    await mountPage(false);
    expect(document.body.textContent).toContain(
      'waf.limitHint:{"limit":20,"rules":50}',
    );
    wrapper?.unmount();
    await mountPage(true);
    expect(document.body.textContent).not.toContain('waf.limitHint');
  });

  it('does not call the server for a rule without a value', async () => {
    const api = await mountPage(false);
    const create = [...document.body.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('waf.create'),
    );
    create?.click();
    await flushPromises();
    const name = document.body.querySelector(
      '.ant-modal input',
    ) as HTMLInputElement;
    name.value = 'new-lib';
    name.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    const add = [...document.body.querySelectorAll('.ant-modal button')].find(
      (b) => b.textContent?.includes('waf.addRule'),
    ) as HTMLButtonElement;
    add.click();
    await flushPromises();
    (
      document.body.querySelector(
        '.ant-modal-footer .ant-btn-primary',
      ) as HTMLButtonElement
    ).click();
    await flushPromises();
    expect(document.body.textContent).toContain('waf.problem.ruleName');
    expect(api.create).not.toHaveBeenCalled();
  });

  it('shows a server failure instead of swallowing it', async () => {
    const api = fakeApi();
    api.list = () => Promise.reject(new Error('WAF 服务不可用'));
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {});
    await mountPage(false, api);
    expect(document.body.textContent).toContain('WAF 服务不可用');
    expect(spy).toHaveBeenCalled();
    spy.mockRestore();
  });
});
