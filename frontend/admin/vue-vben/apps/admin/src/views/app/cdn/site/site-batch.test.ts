// M6-02 批量添加：管理端按账号名、套餐名选择，不再手填编号。
import { flushPromises, mount } from '@vue/test-utils';
import { Input, Modal, Select } from 'ant-design-vue';
import { describe, expect, it, vi } from 'vitest';

import SiteBatch from './site-batch.vue';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

function render(owners?: { label: string; value: string }[]) {
  const ownerOptions = vi.fn().mockResolvedValue(owners);
  const packageOptions = vi
    .fn()
    .mockResolvedValue([{ label: 'test-only plan (#7)', value: '7' }]);
  const submit = vi.fn().mockResolvedValue({ results: [] });
  const wrapper = mount(SiteBatch, {
    global: { stubs: { Modal: { template: '<div><slot /></div>' } } },
    props: {
      admin: true,
      groups: [],
      open: true,
      ownerOptions,
      packageOptions,
      submit,
    },
  });
  return { packageOptions, submit, wrapper };
}

describe('batch add sites', () => {
  it('picks the owner and package by name and submits their ids', async () => {
    const { packageOptions, submit, wrapper } = render([
      { label: 'test-only (#2)', value: '2' },
    ]);
    await flushPromises();
    wrapper.findAllComponents(Select)[0]?.vm.$emit('update:value', '2');
    await flushPromises();
    expect(packageOptions).toHaveBeenCalledWith('2');
    wrapper.findAllComponents(Select)[1]?.vm.$emit('update:value', '7');
    await flushPromises();
    wrapper.findComponent(Modal).vm.$emit('ok');
    await flushPromises();
    expect(submit).toHaveBeenCalledWith(
      expect.objectContaining({ userId: '2', userPackageId: '7' }),
    );
  });

  it('falls back to typing the numbers when names cannot be read', async () => {
    const { wrapper } = render(undefined);
    await flushPromises();
    expect(wrapper.findAllComponents(Select)).toHaveLength(0);
    expect(wrapper.findAllComponents(Input).length).toBeGreaterThan(1);
  });
});
