import type { BaseFormComponentType } from '@vben/common-ui';

import type { Component, StyleValue } from 'vue';
import { defineComponent, h } from 'vue';

import { globalShareState } from '@vben/common-ui';

import {
  Input,
  InputNumber,
  InputPassword,
  Select,
  Switch,
  Textarea,
} from 'ant-design-vue';

import EntitySelect from '#/components/entity-select.vue';

export type ComponentType =
  | 'EntitySelect'
  | 'Input'
  | 'InputNumber'
  | 'InputPassword'
  | 'Select'
  | 'Switch'
  | 'Textarea'
  | BaseFormComponentType;

// Select 和 InputNumber 默认只有内容那么宽（下拉项会被截断），这里统一撑满一行。
// Ant Design sizes these to their content, which truncates dropdown options.
function fullWidth(component: Component) {
  return defineComponent({
    inheritAttrs: false,
    setup(_, { attrs, slots }) {
      // 用行内样式：Ant Design 运行时注入的 90px 宽度会盖过 w-full 类。
      // Inline, because Ant Design's injected width beats a utility class.
      return () =>
        h(
          component,
          { ...attrs, style: [{ width: '100%' }, attrs.style as StyleValue] },
          slots,
        );
    },
  });
}

export function initComponentAdapter() {
  globalShareState.setComponents({
    EntitySelect: fullWidth(EntitySelect),
    Input,
    InputNumber: fullWidth(InputNumber),
    InputPassword,
    Select: fullWidth(Select),
    Switch,
    Textarea,
  });
}
