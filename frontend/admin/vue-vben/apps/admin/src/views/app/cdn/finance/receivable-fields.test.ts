import { setDisplayTimeZone } from '@vben/utils';

import { afterEach, describe, expect, it } from 'vitest';

import {
  receivableCreateRequest,
  receivableSettlementNote,
} from './receivable-fields';

const fields = {
  amount: ' 90071992547409.000001 ',
  dueAt: '2025-01-02 12:34:56',
  userId: '4294967295',
};

describe('m5-08 receivable input (R-FIN-07, U-079)', () => {
  afterEach(() => setDisplayTimeZone('Asia/Shanghai'));

  it('keeps the decimal amount exact and converts a past site deadline to UTC', () => {
    setDisplayTimeZone('Asia/Shanghai');
    expect(
      receivableCreateRequest({ ...fields, remark: '  FAKE audit  ' }),
    ).toEqual({
      amount: '90071992547409.000001',
      dueAt: '2025-01-02T04:34:56.000Z',
      remark: 'FAKE audit',
      userId: '4294967295',
    });
  });

  it('normalizes a blank remark and uses the configured timezone at the deadline', () => {
    setDisplayTimeZone('America/New_York');
    expect(receivableCreateRequest({ ...fields, remark: '\u0085 \t' })).toEqual(
      {
        amount: '90071992547409.000001',
        dueAt: '2025-01-02T17:34:56.000Z',
        remark: '',
        userId: '4294967295',
      },
    );
  });

  it.each(['0', '-1', '1e2', '1.0000001', '100000000000000'])(
    'rejects an invalid or out-of-range amount %s',
    (amount) => {
      expect(() => receivableCreateRequest({ ...fields, amount })).toThrow(
        'INVALID_RECEIVABLE_AMOUNT',
      );
    },
  );

  it('rejects a nonexistent local deadline', () => {
    setDisplayTimeZone('America/New_York');
    expect(() =>
      receivableCreateRequest({ ...fields, dueAt: '2026-03-08 02:30:00' }),
    ).toThrow('INVALID_RECEIVABLE_DUE_AT');
  });

  it('enforces a required trimmed settlement note and Unicode limits', () => {
    const limit = '𠮷'.repeat(512);
    expect(receivableSettlementNote(`\u0085${limit}\n `)).toBe(limit);
    expect(() => receivableSettlementNote('\n\u0085')).toThrow(
      'RECEIVABLE_SETTLEMENT_NOTE_REQUIRED',
    );
    expect(() => receivableSettlementNote(`${limit}字`)).toThrow(
      'RECEIVABLE_TEXT_TOO_LONG',
    );
    expect(() =>
      receivableCreateRequest({ ...fields, remark: `${limit}字` }),
    ).toThrow('RECEIVABLE_TEXT_TOO_LONG');
  });
});
