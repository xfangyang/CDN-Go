import type { VueWrapper } from '@vue/test-utils';

import type { AclApi } from './acl-form';

import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';

import AclPage from './acl-page.vue';

vi.mock('#/locales', () => ({
  $t: (key: string, values?: Record<string, unknown>) =>
    values ? `${key}:${JSON.stringify(values)}` : key,
}));

const acl = (id: string, name: string, system: boolean) => ({
  defaultAction: 'ALLOW',
  enabled: true,
  id,
  name,
  remark: '',
  revision: '1',
  rules: [
    {
      action: 'DENY',
      conditions: [
        { field: 'ip', key: '', op: 'in_cidr', values: ['203.0.113.0/24'] },
      ],
    },
  ],
  system,
  usedBySites: '2',
});

function fakeApi(): AclApi {
  return {
    create: vi.fn(),
    delete: vi.fn(),
    list: () =>
      Promise.resolve({
        items: [acl('1', 'sys-acl', true), acl('2', 'my-acl', false)],
        limit: '10',
        ruleLimit: '100',
      }),
    update: vi.fn(),
  } as unknown as AclApi;
}

let wrapper: undefined | VueWrapper;
afterEach(() => {
  wrapper?.unmount();
  document.body.innerHTML = '';
});

async function mountPage(admin: boolean, api = fakeApi()) {
  wrapper = mount(AclPage, { attachTo: document.body, props: { admin, api } });
  await flushPromises();
  return api;
}

const links = (text: string) =>
  [...document.body.querySelectorAll('a')].filter(
    (a) => a.textContent === text,
  );

describe('m7-06 ACL page', () => {
  it('a customer edits only their own ACLs; system ones are read only', async () => {
    await mountPage(false);
    expect(document.body.textContent).toContain('sys-acl');
    expect(document.body.textContent).toContain('my-acl');
    expect(links('acl.edit')).toHaveLength(1);
  });

  it('opens a list row for editing (rows are reactive proxies, which structuredClone refuses)', async () => {
    await mountPage(false);
    links('acl.edit')[0]?.click();
    await flushPromises();
    const name = document.body.querySelector(
      '.ant-modal input',
    ) as HTMLInputElement;
    expect(name.value).toBe('my-acl');
  });

  it('the admin portal edits system ACLs only', async () => {
    await mountPage(true);
    expect(links('acl.edit')).toHaveLength(1);
    expect(document.body.textContent).not.toContain('acl.limitHint');
  });

  it('shows the per-user limits to a customer', async () => {
    await mountPage(false);
    expect(document.body.textContent).toContain(
      'acl.limitHint:{"limit":10,"rules":100}',
    );
  });

  it('r-ACL-02 does not call the server for an ACL without values', async () => {
    const api = await mountPage(false);
    const create = [...document.body.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('acl.create'),
    );
    create?.click();
    await flushPromises();
    const name = document.body.querySelector(
      '.ant-modal input',
    ) as HTMLInputElement;
    name.value = 'new-acl';
    name.dispatchEvent(new Event('input', { bubbles: true }));
    await flushPromises();
    (
      document.body.querySelector(
        '.ant-modal-footer .ant-btn-primary',
      ) as HTMLButtonElement
    ).click();
    await flushPromises();
    expect(document.body.textContent).toContain('acl.problem.noValues');
    expect(api.create).not.toHaveBeenCalled();
  });

  it('shows a server failure instead of swallowing it', async () => {
    const api = fakeApi();
    api.list = () => Promise.reject(new Error('ACL 服务不可用'));
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {});
    await mountPage(false, api);
    expect(document.body.textContent).toContain('ACL 服务不可用');
    expect(spy).toHaveBeenCalled();
    spy.mockRestore();
  });
});
