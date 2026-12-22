import type { VueWrapper } from '@vue/test-utils';

import type { CcApi } from './cc-form';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';

import CcPage from './cc-page.vue';

vi.mock('#/locales', () => ({
  $t: (key: string, values?: Record<string, unknown>) =>
    values ? `${key}:${JSON.stringify(values)}` : key,
}));

const matcher = (id: string, name: string, system: boolean) => ({
  conditions: [{ field: 'uri_path', key: '', op: 'prefix', values: ['/api/'] }],
  enabled: true,
  id,
  name,
  remark: '',
  requiredCapabilities: [],
  system,
  usedByRules: '1',
});
const filter = (id: string, name: string, system: boolean) => ({
  enabled: true,
  hasSecret: false,
  id,
  name,
  params: {
    allowedFailures: 3,
    ipAuth: false,
    maxSkewSeconds: 0,
    maxUses: 0,
    mode: '',
    signParam: '',
    timeParam: '',
    totalThreshold: 0,
    urlThreshold: 0,
    windowSeconds: 60,
  },
  remark: '',
  secret: '',
  system,
  type: 'SLIDE',
  usedByRules: '1',
});
const group = (
  id: string,
  name: string,
  system: boolean,
  builtinCode?: string,
) => ({
  builtinCode,
  enabled: true,
  id,
  name,
  remark: '',
  revision: '1',
  rules: [
    {
      action: 'BLOCK',
      enabled: true,
      filter1Id: '1',
      filter2Id: '',
      matcherId: '1',
      matchMode: 'STOP',
    },
  ],
  sort: 1,
  system,
  usedBySites: '0',
  visible: true,
});

function fakeApi(): CcApi {
  const page = <T>(items: T[]) =>
    Promise.resolve({ items, limit: '10', ruleLimit: '100' });
  return {
    createFilter: vi.fn(),
    createGroup: vi.fn(),
    createMatcher: vi.fn(),
    deleteFilter: vi.fn(),
    deleteGroup: vi.fn(),
    deleteMatcher: vi.fn(),
    listFilters: () =>
      page([filter('1', 'sys-slide', true), filter('2', 'my-slide', false)]),
    listGroups: () =>
      page([
        group('1', 'sys-group', true, 'LOOSE'),
        group('2', 'my-group', false),
      ]),
    listMatchers: () =>
      page([matcher('1', 'sys-api', true), matcher('2', 'my-api', false)]),
    updateFilter: vi.fn(),
    updateGroup: vi.fn(),
    updateMatcher: vi.fn(),
  } as unknown as CcApi;
}

let wrapper: undefined | VueWrapper;
afterEach(() => {
  wrapper?.unmount();
  document.body.innerHTML = '';
});

async function mountPage(admin: boolean, api = fakeApi()) {
  wrapper = mount(CcPage, { attachTo: document.body, props: { admin, api } });
  await flushPromises();
  return api;
}

const editLinks = () =>
  [...document.body.querySelectorAll('a')].filter(
    (a) => a.textContent === 'cc.edit',
  );

describe('m7-01 CC page', () => {
  it('r-CC-05 a customer edits only their own groups; system ones are read only', async () => {
    await mountPage(false);
    expect(document.body.textContent).toContain('sys-group');
    expect(document.body.textContent).toContain('my-group');
    expect(editLinks()).toHaveLength(1);
    // The built-in system group shows its tag.
    expect(document.body.textContent).toContain('cc.builtin');
  });

  it('the admin portal edits system objects only and cannot delete a built-in group', async () => {
    await mountPage(true);
    expect(editLinks()).toHaveLength(1);
    const deletes = [...document.body.querySelectorAll('a')].filter(
      (a) => a.textContent === 'cc.delete',
    );
    expect(deletes).toHaveLength(0);
  });

  it('shows the per-user limits', async () => {
    await mountPage(false);
    expect(document.body.textContent).toContain(
      'cc.limitHint:{"rules":10,"perGroup":100}',
    );
  });

  it('r-CC-01 refuses an incomplete rule group before calling the server', async () => {
    const api = await mountPage(false);
    const create = [...document.body.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('cc.createGroup'),
    );
    create?.click();
    await flushPromises();
    const name = document.body.querySelector(
      '.ant-modal input',
    ) as HTMLInputElement;
    name.value = 'new-group';
    name.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    (
      document.body.querySelector(
        '.ant-modal-footer .ant-btn-primary',
      ) as HTMLButtonElement
    ).click();
    await flushPromises();
    expect(document.body.textContent).toContain('cc.problem.incompleteRule');
    expect(api.createGroup).not.toHaveBeenCalled();
  });

  it('a new rule shows what to pick instead of two blank selects', async () => {
    await mountPage(false);
    const create = [...document.body.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('cc.createGroup'),
    );
    create?.click();
    await flushPromises();
    const hints = [
      ...document.body.querySelectorAll(
        '.ant-modal .ant-select-selection-placeholder',
      ),
    ].map((node) => node.textContent);
    expect(hints).toContain('cc.pickMatcher');
    expect(hints).toContain('cc.pickFilter1');
  });

  it('shows a server failure instead of swallowing it', async () => {
    const api = fakeApi();
    api.listMatchers = () => Promise.reject(new Error('CC 服务不可用'));
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {});
    await mountPage(false, api);
    expect(document.body.textContent).toContain('CC 服务不可用');
    expect(spy).toHaveBeenCalled();
    spy.mockRestore();
  });

  it('m7-03 editing a URL authentication filter keeps the stored secret unless a new one is typed', async () => {
    const api = fakeApi();
    const signed = {
      ...filter('3', 'my-signed', false),
      hasSecret: true,
      params: {
        ...filter('3', 'x', false).params,
        maxSkewSeconds: 300,
        mode: 'A',
        signParam: 'sign',
        timeParam: 't',
      },
      type: 'URL_AUTH',
    };
    api.listFilters = () =>
      Promise.resolve({
        items: [signed],
        limit: '10',
        ruleLimit: '100',
      } as never);
    (api.updateFilter as ReturnType<typeof vi.fn>).mockResolvedValue(signed);
    await mountPage(false, api);
    const tab = [...document.body.querySelectorAll('.ant-tabs-tab')].find((t) =>
      t.textContent?.includes('cc.tabFilters'),
    ) as HTMLElement;
    tab.click();
    await flushPromises();
    const active = document.body.querySelector('.ant-tabs-tabpane-active');
    const edit = [...(active?.querySelectorAll('a') ?? [])].find(
      (a) => a.textContent === 'cc.edit',
    ) as HTMLElement;
    edit.click();
    await flushPromises();
    const secret = document.body.querySelector(
      '[data-testid="cc-filter-secret"]',
    ) as HTMLInputElement;
    expect(secret.placeholder).toBe('cc.secretKeep');
    expect(secret.value).toBe('');
    const save = () =>
      (
        document.body.querySelector(
          '.ant-modal-footer .ant-btn-primary',
        ) as HTMLButtonElement
      ).click();
    // A malformed new secret is refused before the server is called.
    secret.value = 'bad';
    secret.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    save();
    await flushPromises();
    expect(document.body.textContent).toContain('cc.problem.secretInvalid');
    expect(api.updateFilter).not.toHaveBeenCalled();
    // Empty keeps the stored secret: the request carries none.
    secret.value = '';
    secret.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    save();
    await flushPromises();
    expect(api.updateFilter).toHaveBeenCalledTimes(1);
    expect(
      (api.updateFilter as ReturnType<typeof vi.fn>).mock.calls[0]?.[1].secret,
    ).toBe('');
  });
});
