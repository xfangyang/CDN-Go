import type { BaseFormComponentType } from '@vben/common-ui';

import { globalShareState } from '@vben/common-ui';

import {
  Input,
  InputNumber,
  InputPassword,
  Select,
  Switch,
  Textarea,
} from 'ant-design-vue';

export type ComponentType =
  | 'Input'
  | 'InputNumber'
  | 'InputPassword'
  | 'Select'
  | 'Switch'
  | 'Textarea'
  | BaseFormComponentType;
export function initComponentAdapter() {
  globalShareState.setComponents({
    Input,
    InputNumber,
    InputPassword,
    Select,
    Switch,
    Textarea,
  });
}
