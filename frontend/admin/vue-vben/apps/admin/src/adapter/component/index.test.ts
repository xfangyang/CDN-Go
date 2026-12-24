import { globalShareState } from '@vben/common-ui';

import { mount } from '@vue/test-utils';
import { beforeAll, describe, expect, it, vi } from 'vitest';

import { initComponentAdapter } from '.';

vi.mock('@vben/common-ui', () => {
  let components: Record<string, unknown> = {};
  return {
    ApiComponent: {},
    IconPicker: {},
    globalShareState: {
      defineMessage: () => {},
      getComponents: () => components,
      setComponents: (value: Record<string, unknown>) => (components = value),
    },
  };
});
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('./ApiTree', () => ({ ApiTree: {} }));
vi.mock('./CdnCustomerSelect.vue', () => ({ default: {} }));
vi.mock('#/components/entity-select.vue', () => ({ default: {} }));
vi.mock('./Editor', () => ({ Editor: {} }));

const component = (name: string) =>
  (globalShareState.getComponents() as Record<string, any>)[name];

describe('admin form controls', () => {
  beforeAll(() => initComponentAdapter());

  it.each(['Select', 'TreeSelect', 'InputNumber', 'DatePicker'])(
    '%s fills the column so its options are not cut off',
    (name) => {
      const wrapper = mount(component(name));
      expect(wrapper.classes()).toContain('w-full');
    },
  );

  it('keeps the width a page asks for', () => {
    const wrapper = mount(component('Select'), { attrs: { class: 'w-32' } });
    expect(wrapper.classes()).toContain('w-32');
    expect(wrapper.classes()).not.toContain('w-full');
  });

  it('does not stretch a switch across the row', () => {
    const wrapper = mount(component('Switch'));
    expect(wrapper.classes()).not.toContain('w-full');
  });
});
