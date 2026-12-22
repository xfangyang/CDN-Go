import { globalShareState } from '@vben/common-ui';

import { mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import { initComponentAdapter } from '.';

vi.mock('@vben/common-ui', () => {
  let components: Record<string, unknown> = {};
  return {
    globalShareState: {
      getComponents: () => components,
      setComponents: (value: Record<string, unknown>) => (components = value),
    },
  };
});

describe('license form controls', () => {
  it.each(['Select', 'InputNumber'])(
    '%s fills the row so its content is not cut off',
    (name) => {
      initComponentAdapter();
      const components = globalShareState.getComponents() as Record<
        string,
        any
      >;
      const wrapper = mount(components[name], {
        attrs: { style: 'color: red' },
      });
      const { style } = wrapper.element as HTMLElement;
      expect(style.width).toBe('100%');
      expect(style.color).toBe('red');
    },
  );
});
