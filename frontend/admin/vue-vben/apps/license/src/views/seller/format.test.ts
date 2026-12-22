import { describe, expect, it, vi } from 'vitest';

import { formatCell, formatIds } from './format';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

describe('seller table values', () => {
  it('never shows internal enum names, booleans or [object Object]', () => {
    expect(formatCell('status', 'LICENSE_STATUS_ACTIVE')).toBe('seller.active');
    expect(formatCell('enabled', true)).toBe('seller.yes');
    expect(formatCell('totpEnabled', undefined)).toBe('seller.no');
    expect(formatCell('result', 'OK')).toBe('seller.passed');
    expect(formatCell('result', 'LICENSE_EXPIRED')).toBe('LICENSE_EXPIRED');
    expect(formatCell('action', 'license:node-limit')).toBe(
      'seller.log_license_node_limit',
    );
    expect(formatCell('action', 'future:thing')).toBe('future:thing');
    expect(
      formatCell('details', { after_status: 'LICENSE_STATUS_REVOKED', n: '2' }),
    ).toBe('seller.detail_after_status=seller.revoked; n=2');
    expect(formatCell('details', {})).toBe('');
  });

  it('words order, mail and check states instead of raw codes', () => {
    expect(formatCell('status', 'PENDING_REVIEW')).toBe(
      'store.status_PENDING_REVIEW',
    );
    expect(formatCell('kind', 'RENEWAL')).toBe('store.kind_RENEWAL');
    expect(formatCell('result', 'IP_MISMATCH')).toBe(
      'seller.result_IP_MISMATCH',
    );
    expect(formatCell('bound', undefined)).toBe('seller.no');
    expect(formatCell('features', ['a', 'b'])).toBe('a, b');
    expect(formatCell('licenseId', '0')).toBe('—');
    expect(formatCell('details', { smtp_password_changed: 'false' })).toBe(
      'seller.detail_smtp_password_changed=seller.no',
    );
    // 名称里恰好出现状态字样时保持原样。
    expect(formatCell('name', 'FAILED')).toBe('FAILED');
  });

  it('shows role and permission names for ID lists', () => {
    expect(formatIds(['1', '9'], { 1: 'super_admin' })).toBe('super_admin, 9');
    expect(formatIds(undefined, {})).toBe('');
  });
});
