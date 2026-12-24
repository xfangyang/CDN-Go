import { readonly, ref } from 'vue';

import { flushPromises, mount } from '@vue/test-utils';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import SectionForm from './section-form.vue';

const save = vi.fn();
const saved = { logo: '', name: 'TEST ONLY site', timeZone: 'UTC' };

vi.mock('#/adapter/form', () => ({
  useVbenForm: () => [
    { template: '<div />' },
    {
      // 与真实表单一致：返回只读对象，直接往里写会被忽略。
      getValues: async () => readonly({ ...saved }),
      setFieldValue: vi.fn(),
      setValues: vi.fn(),
      validate: async () => ({ valid: true }),
    },
  ],
}));
vi.mock('#/api', () => ({
  systemMessageTypes: [],
  useSystemSection: () => ({
    data: ref({ revision: '1', values: saved }),
    isError: ref(false),
    isPending: ref(false),
    refetch: vi.fn(),
  }),
  useUpdateSystemSection: () => ({ isPending: ref(false), mutateAsync: save }),
}));
vi.mock('#/branding', () => ({ loadBranding: vi.fn() }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));

const LogoStub = {
  emits: ['update:modelValue'],
  template:
    '<button data-testid="pick" @click="$emit(\'update:modelValue\', \'data:image/png;base64,eA==\')" />',
};

describe('site settings save (M7)', () => {
  beforeEach(() => save.mockReset());

  it('sends the chosen logo although the form values are read-only', async () => {
    const wrapper = mount(SectionForm, {
      props: { section: 'site' },
      global: {
        mocks: { $t: (key: string) => key },
        stubs: {
          LogoField: LogoStub,
          'a-alert': true,
          'a-button': {
            template: '<button><slot /></button>',
          },
          'a-card': { template: '<div><slot /></div>' },
          'a-popconfirm': true,
          'a-typography-text': true,
        },
      },
    });
    await wrapper.get('[data-testid="pick"]').trigger('click');
    await wrapper.get('[data-testid="section-save"]').trigger('click');
    await flushPromises();
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({
        values: { logo: 'data:image/png;base64,eA==' },
      }),
    );
  });
});
