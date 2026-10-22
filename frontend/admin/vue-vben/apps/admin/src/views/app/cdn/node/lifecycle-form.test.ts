import { describe, expect, it } from 'vitest';

import { canResumeNodeOperation, replacementMappings } from './lifecycle-form';

describe('m3-07 U-045 replacement IP mapping', () => {
  it('preserves bigint strings and only sends explicit additional-IP mappings', () => {
    expect(
      replacementMappings(
        { ip_9007199254741993: '9007199254741994' },
        ['9007199254741993', '2'],
        ['9007199254741994'],
      ),
    ).toEqual([
      { oldNodeIpId: '9007199254741993', newNodeIpId: '9007199254741994' },
    ]);
    // Only the server knows which IPs have member/snapshot references. Unreferenced IPs are optional.
    expect(replacementMappings({}, ['1'], [])).toEqual([]);
  });
  it('rejects duplicate targets, foreign targets and numeric coercion', () => {
    expect(() =>
      replacementMappings({ ip_1: '3', ip_2: '3' }, ['1', '2'], ['3']),
    ).toThrow('NODE_REPLACEMENT_IP_MAPPING_INVALID');
    expect(() => replacementMappings({ ip_1: '4' }, ['1'], ['3'])).toThrow(
      'NODE_REPLACEMENT_IP_MAPPING_INVALID',
    );
    expect(() => replacementMappings({ ip_1: 3 }, ['1'], ['3'])).toThrow(
      'NODE_REPLACEMENT_IP_MAPPING_INVALID',
    );
  });
  it('ignores stale fields after switching old nodes', () => {
    expect(replacementMappings({ ip_1: '3', ip_2: '4' }, ['2'], ['4'])).toEqual(
      [{ oldNodeIpId: '2', newNodeIpId: '4' }],
    );
  });
});

describe('m3-07 lifecycle resume visibility', () => {
  it('only offers resume for FAILED/CANCELLED tasks of an unfinished operation', () => {
    for (const taskStatus of ['FAILED', 'CANCELLED']) {
      expect(
        canResumeNodeOperation({
          id: '9007199254741993',
          status: 'WAITING',
          taskStatus,
        }),
      ).toBe(true);
      expect(
        canResumeNodeOperation({
          id: '9007199254741993',
          status: 'DONE',
          taskStatus,
        }),
      ).toBe(false);
    }
    for (const taskStatus of [
      'PENDING',
      'RETRY',
      'RUNNING',
      'SUCCEEDED',
      undefined,
    ]) {
      expect(
        canResumeNodeOperation({
          id: '9007199254741993',
          status: 'WAITING',
          taskStatus,
        }),
      ).toBe(false);
    }
    expect(canResumeNodeOperation()).toBe(false);
    expect(canResumeNodeOperation({ taskStatus: 'FAILED' })).toBe(false);
  });
});
