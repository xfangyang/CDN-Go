import { describe, expect, it } from 'vitest';

import {
  formatStreamACL,
  formatStreamOrigins,
  parseStreamACL,
  parseStreamOrigins,
} from './stream-form';

// M6-09 / §9.15: origins are IPs; ACL rules are matched in order.
describe('stream form', () => {
  it('parses origins with default port and weight', () => {
    const origins = parseStreamOrigins('192.0.2.1\n\n192.0.2.2:9000 3', 8080);
    expect(origins).toEqual([
      { ip: '192.0.2.1', port: 8080, weight: 1 },
      { ip: '192.0.2.2', port: 9000, weight: 3 },
    ]);
    expect(formatStreamOrigins(origins)).toBe(
      '192.0.2.1:8080\n192.0.2.2:9000 3',
    );
    expect(() => parseStreamOrigins('192.0.2.1')).toThrow(
      'STREAM_ORIGIN_FORMAT',
    );
    expect(() => parseStreamOrigins('192.0.2.1:0', 80)).toThrow();
    expect(() => parseStreamOrigins('', 80)).toThrow();
    expect(() => parseStreamOrigins('192.0.2.1:80 1 x')).toThrow();
  });

  it('parses ACL lines', () => {
    const rules = parseStreamACL('deny 198.51.100.0/24\nALLOW 203.0.113.9');
    expect(rules).toEqual([
      { action: 'STREAM_ACL_ACTION_DENY', cidr: '198.51.100.0/24' },
      { action: 'STREAM_ACL_ACTION_ALLOW', cidr: '203.0.113.9' },
    ]);
    expect(formatStreamACL(rules)).toBe(
      'deny 198.51.100.0/24\nallow 203.0.113.9',
    );
    expect(parseStreamACL('  ')).toEqual([]);
    expect(() => parseStreamACL('block 1.2.3.4')).toThrow('STREAM_ACL_FORMAT');
  });
});
