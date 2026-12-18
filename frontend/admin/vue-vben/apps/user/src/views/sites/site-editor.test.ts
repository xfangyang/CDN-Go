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
      wafLibraries: [{ label: 'known', value: '3' }],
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

// M7-10 §9.14: the WAF tab of the site editor.
describe('m7-10 site editor WAF tab', () => {
  it('shows the switch, ten modules, batch buttons, libraries and allow rules', async () => {
    const wrapper = await mountEditor(emptySiteForm());
    await tab(wrapper, 'site.tabWaf')?.trigger('click');
    await flushPromises();
    for (const id of [
      'site-waf-enabled',
      'site-waf-auto-ban',
      'site-waf-batch-protect',
      'site-waf-batch-observe',
      'site-waf-batch-disabled',
      'site-waf-module-sqli',
      'site-waf-module-ssti',
      'site-waf-libraries',
      'site-waf-allow',
    ])
      expect(document.body.querySelector(`[data-testid=${id}]`)).toBeTruthy();
    expect(
      document.body.querySelector('[data-testid=site-waf-auto-ban-window]'),
    ).toBeNull();
    wrapper.unmount();
  });

  it('sets every module at once and has no WAF tab in a template', async () => {
    const values = emptySiteForm();
    const wrapper = await mountEditor(values);
    await tab(wrapper, 'site.tabWaf')?.trigger('click');
    await flushPromises();
    (
      document.body.querySelector(
        '[data-testid=site-waf-batch-observe]',
      ) as HTMLElement
    ).click();
    await flushPromises();
    expect(Object.values(values.wafModules).every((m) => m === 'observe')).toBe(
      true,
    );
    expect(Object.keys(values.wafModules)).toHaveLength(10);
    wrapper.unmount();
    const template = await mountEditor(emptySiteForm(), { template: true });
    expect(tab(template, 'site.tabWaf')).toBeUndefined();
    template.unmount();
  });

  it('shows the automatic ban fields once it is switched on', async () => {
    const values = { ...emptySiteForm(), wafAutoBanEnabled: true };
    const wrapper = await mountEditor(values);
    await tab(wrapper, 'site.tabWaf')?.trigger('click');
    await flushPromises();
    for (const id of ['window', 'threshold', 'seconds'])
      expect(
        document.body.querySelector(`[data-testid=site-waf-auto-ban-${id}]`),
      ).toBeTruthy();
    wrapper.unmount();
  });
});
