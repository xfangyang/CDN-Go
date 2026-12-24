import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import EntitySelect from './entity-select.vue';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

const stubs = {
  ASelect: {
    name: 'ASelect',
    props: ['options', 'value'],
    template:
      '<div class="select"><span v-for="o in options" :key="o.value">{{ o.label }};</span></div>',
  },
  AInput: { name: 'AInput', props: ['value'], template: '<input />' },
};
const create = (props: InstanceType<typeof EntitySelect>['$props']) =>
  mount(EntitySelect, { global: { stubs }, props });

describe('m7 searchable reference select', () => {
  it('searches by keyword and keeps the chosen name on screen', async () => {
    const load = vi.fn(async (keyword: string) =>
      keyword === '7'
        ? [{ label: 'old customer (#7)', value: '7' }]
        : [{ label: 'new customer (#9)', value: '9' }],
    );
    // 编辑已有记录：选中项不在最新一页里，按编号把名称找回来。
    const wrapper = create({ load, value: '7' });
    await flushPromises();
    expect(load).toHaveBeenCalledWith('');
    expect(load).toHaveBeenCalledWith('7');
    expect(wrapper.text()).toContain('old customer (#7)');
    wrapper.findComponent({ name: 'ASelect' }).vm.$emit('search', ' new ');
    await flushPromises();
    expect(load).toHaveBeenLastCalledWith('new');
    expect(wrapper.text()).toContain('old customer (#7)');
    wrapper.findComponent({ name: 'ASelect' }).vm.$emit('update:value', '9');
    expect(wrapper.emitted('update:value')).toEqual([['9']]);
    expect(wrapper.emitted('change')).toEqual([['9']]);
  });

  it('falls back to typing the number when the list cannot be read', async () => {
    const wrapper = create({ load: async () => undefined });
    await flushPromises();
    wrapper.findComponent({ name: 'AInput' }).vm.$emit('update:value', '12');
    expect(wrapper.emitted('update:value')).toEqual([['12']]);
  });

  it('reads again when the scope changes', async () => {
    const load = vi.fn(async () => []);
    const wrapper = create({ load, scope: '1' });
    await flushPromises();
    await wrapper.setProps({ scope: '2' });
    await flushPromises();
    expect(load).toHaveBeenCalledTimes(2);
  });
});
