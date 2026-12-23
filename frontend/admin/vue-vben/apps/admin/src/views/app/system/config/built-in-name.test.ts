// 内置参数显示中文名，改过名的保持原样。
import { describe, expect, it, vi } from 'vitest';

import { builtInConfigName } from './built-in-name';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

describe('built-in config names', () => {
  it('translates untouched built-in names only', () => {
    expect(
      builtInConfigName('sys.password.minLen', 'Password minimum length'),
    ).toBe('page.config.builtInName.minLen');
    expect(builtInConfigName('sys.password.minLen', '自定义名称')).toBe(
      '自定义名称',
    );
    expect(builtInConfigName('other.key', 'Name')).toBe('Name');
  });
});
