import { describe, expect, it } from 'vitest';

import { parseCertificateBatchLines } from './certificate-batch-lines';

// M6-06 批量申请: one certificate per line, domains separated by spaces.
describe('parseCertificateBatchLines', () => {
  it('keeps source line numbers and splits on any whitespace', () => {
    expect(
      parseCertificateBatchLines(
        'a.example.test b.example.test\n\n  *.c.example.test\tc.example.test  \n',
      ),
    ).toEqual([
      { domains: ['a.example.test', 'b.example.test'], line: 1 },
      { domains: ['*.c.example.test', 'c.example.test'], line: 3 },
    ]);
  });

  it('returns nothing for blank input', () => {
    expect(parseCertificateBatchLines(' \n \n')).toEqual([]);
  });
});
