import { describe, expect, it, vi } from 'vitest';

import { formatCell } from './format';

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
    ).toBe('after_status=seller.revoked; n=2');
    expect(formatCell('details', {})).toBe('');
  });
});
