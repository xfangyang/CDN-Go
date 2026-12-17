import type { SiteFormValues } from '@cdn/api';

import { emptySiteForm } from '@cdn/api';
import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';

import SiteEditor from './site-editor.vue';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

afterEach(() => {
  document.body.innerHTML = '';
});

async function mountEditor(values: SiteFormValues, extra = {}) {
  const wrapper = mount(SiteEditor, {
    attachTo: document.body,
    props: {
      acls: [{ label: 'office', value: '12' }],
      ccGroups: [{ label: 'strict', value: '5' }],
      certificates: [],
      creating: true,
      modelValue: values,
      ...extra,
    },
  });
  await flushPromises();
  return wrapper;
}

const tab = (wrapper: Awaited<ReturnType<typeof mountEditor>>, text: string) =>
  wrapper.findAll('.ant-tabs-tab').find((t) => t.text() === text);

// M7-05 §9.12: the CC tab and the ACL choice of the site editor.
describe('m7-05 site editor access tabs', () => {
  it('shows the CC settings only once a rule group is chosen', async () => {
    const values = emptySiteForm();
    const wrapper = await mountEditor(values);
    expect(tab(wrapper, 'site.tabCc')).toBeTruthy();
    await tab(wrapper, 'site.tabCc')?.trigger('click');
    await flushPromises();
    expect(
      document.body.querySelector('[data-testid=site-cc-group]'),
    ).toBeTruthy();
    expect(
      document.body.querySelector('[data-testid=site-cc-exceptions]'),
    ).toBeNull();
    wrapper.unmount();

    const chosen = emptySiteForm();
    chosen.ccGroupId = '5';
    const again = await mountEditor(chosen);
    await tab(again, 'site.tabCc')?.trigger('click');
    await flushPromises();
    for (const id of [
      'site-cc-exceptions',
      'site-cc-whitelist',
      'site-cc-blacklist',
      'site-cc-ban-seconds',
      'site-cc-cookie-domain',
    ])
      expect(document.body.querySelector(`[data-testid=${id}]`)).toBeTruthy();
    expect(
      document.body.querySelector('[data-testid=site-cc-switch-qps]'),
    ).toBeNull();
    again.unmount();
  });

  it('offers the ACLs on the advanced tab, and no CC tab in a template', async () => {
    const wrapper = await mountEditor(emptySiteForm());
    await tab(wrapper, 'site.tabAdvanced')?.trigger('click');
    await flushPromises();
    expect(document.body.querySelector('[data-testid=site-acl]')).toBeTruthy();
    wrapper.unmount();
    const template = await mountEditor(emptySiteForm(), { template: true });
    expect(tab(template, 'site.tabCc')).toBeUndefined();
    template.unmount();
  });
});
