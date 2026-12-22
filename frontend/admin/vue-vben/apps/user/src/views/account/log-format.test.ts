import { describe, expect, it } from 'vitest';

import zh from '../../locales/langs/zh-CN/logs.json';
import { formatLogValue } from './log-format';

const t = (key: string) => {
  let node: any = zh;
  for (const part of key.split('.').slice(1)) node = node?.[part];
  return String(node);
};

describe('account logs show words, not internal values', () => {
  it('translates actions, resources and reasons', () => {
    expect(formatLogValue('action', 'LOGIN', t)).toBe('登录');
    expect(formatLogValue('resourceType', 'mysite', t)).toBe('网站');
    expect(formatLogValue('reason', 'INVALID_PASSWORD', t)).toBe(
      '账号或密码错误',
    );
  });

  it('keeps empty and unknown values as they came', () => {
    expect(formatLogValue('reason', '', t)).toBe('');
    expect(formatLogValue('reason', 'SOMETHING_NEW', t)).toBe('SOMETHING_NEW');
  });
});
