import { describe, expect, it, vi } from 'vitest';

import zh from '../locales/langs/zh-CN/values.json';
import { valueLabel } from './value-label';

vi.mock('#/locales', () => {
  const read = (key: string) => {
    let node: any = { values: zh };
    for (const part of key.split('.')) node = node?.[part];
    return node;
  };
  return { $t: read, $te: (key: string) => typeof read(key) === 'string' };
});

describe('admin lists show words, not internal values', () => {
  it('translates task, DNS, notification and setting values', () => {
    expect(valueLabel('status', 'SUCCEEDED')).toBe('成功');
    expect(valueLabel('task', 'PACKAGE_DNS')).toBe('套餐域名解析');
    expect(valueLabel('dnsKind', 'LINE_A')).toBe('线路记录');
    expect(valueLabel('dnsOperation', 'UPSERT')).toBe('写入');
    expect(valueLabel('channel', 'INTERNAL')).toBe('站内信');
    expect(valueLabel('messageType', 'CERT_EXPIRY')).toBe('证书到期');
    expect(valueLabel('source', 'DEFAULT')).toBe('默认值');
  });

  // R-NODE-07：升级进度里的原因码（node_upgrade_repo.go）都要有说明。
  it('r-NODE-07 explains every node upgrade reason code', () => {
    for (const code of [
      'CONTROLLER_TASK_FAILED',
      'DISPATCH_LEASE_LOST',
      'HEALTH_TIMEOUT',
      'HEALTH_VERSION_CHANGED',
      'LOCAL_HEALTH_FAILED',
      'NODE_OFFLINE',
      'NODE_UNAVAILABLE',
      'TARGET_LEASE_LOST',
      'TARGET_TASK_CANCELLED',
      'TASK_CANCELLED',
      'UPGRADE_STOPPED',
      'UPGRADE_UNCONFIRMED',
      'VERSION_CHANGED',
    ]) {
      expect(valueLabel('upgradeReason', code)).not.toBe(code);
    }
  });

  it('keeps empty and unknown values as they came', () => {
    expect(valueLabel('task', 'M2-05 Test-only PENDING')).toBe(
      'M2-05 Test-only PENDING',
    );
    expect(valueLabel('status', undefined)).toBe('');
  });
});
