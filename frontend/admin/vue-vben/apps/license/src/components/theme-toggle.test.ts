import { ref } from 'vue';

import { mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import ThemeToggle from './theme-toggle.vue';

const { update } = vi.hoisted(() => ({ update: vi.fn() }));
const isDark = ref(true);
vi.mock('@vben/preferences', () => ({
  updatePreferences: update,
  usePreferences: () => ({ isDark }),
}));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));

describe('portal theme switch', () => {
  it('switches between dark and light mode', async () => {
    const wrapper = mount(ThemeToggle, {
      global: { stubs: { AButton: { template: '<button><slot /></button>' } } },
    });
    expect(wrapper.text()).toBe('portal.lightMode');
    await wrapper.trigger('click');
    expect(update).toHaveBeenLastCalledWith({ theme: { mode: 'light' } });
    isDark.value = false;
    await wrapper.vm.$nextTick();
    expect(wrapper.text()).toBe('portal.darkMode');
    await wrapper.trigger('click');
    expect(update).toHaveBeenLastCalledWith({ theme: { mode: 'dark' } });
  });
});
