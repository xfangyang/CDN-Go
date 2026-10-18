import type { UserSubscription } from './system';

import { describe, expect, it } from 'vitest';

import { SubscriptionController } from './subscription-controller';

const initial = {
  messageType: 'MESSAGE_TYPE_PACKAGE_EXPIRY',
  emailEnabled: false,
  smsEnabled: false,
  revision: '1',
} as UserSubscription;
describe('m2-04 R-MSG-01 subscription response ordering', () => {
  it('serializes rapid changes, retains the latest intent and uses the returned revision', async () => {
    let release: (row: UserSubscription) => void = () => {};
    const calls: { revision?: string; values: unknown }[] = [];
    let rows: UserSubscription[] = [];
    const controller = new SubscriptionController(
      async (previous, values) => {
        calls.push({ revision: previous.revision, values });
        if (calls.length === 1)
          return new Promise<UserSubscription>((resolve) => {
            release = resolve;
          });
        return { ...previous, ...values, revision: '3' };
      },
      (r) => {
        rows = r;
      },
    );
    controller.load([initial]);
    const first = controller.change(
      initial.messageType || '',
      'emailEnabled',
      true,
    );
    const second = controller.change(
      initial.messageType || '',
      'emailEnabled',
      false,
    );
    release({ ...initial, emailEnabled: true, revision: '2' });
    await first;
    await second;
    expect(calls).toEqual([
      { revision: '1', values: { emailEnabled: true } },
      { revision: '2', values: { emailEnabled: false } },
    ]);
    expect(rows[0]?.emailEnabled).toBe(false);
    expect(rows[0]?.revision).toBe('3');
  });
  it('preserves failed desired values while refreshing revision and retrying', async () => {
    let fail = true;
    let rows: UserSubscription[] = [];
    let revision = '';
    const controller = new SubscriptionController(
      async (previous, values) => {
        revision = previous.revision || '';
        if (fail) throw new Error('test-only-save-failure');
        return { ...previous, ...values, revision: '5' };
      },
      (r) => {
        rows = r;
      },
    );
    controller.load([initial]);
    await expect(
      controller.change(initial.messageType || '', 'smsEnabled', true),
    ).rejects.toThrow('test-only-save-failure');
    controller.load([{ ...initial, revision: '4' }], true);
    fail = false;
    await controller.retry(initial.messageType || '');
    expect(revision).toBe('4');
    expect(rows[0]?.smsEnabled).toBe(true);
  });
  it('discards delayed responses after unmount or portal change', async () => {
    let release: (row: UserSubscription) => void = () => {};
    let publishes = 0;
    const controller = new SubscriptionController(
      () =>
        new Promise((resolve) => {
          release = resolve;
        }),
      () => {
        publishes++;
      },
    );
    controller.load([initial]);
    const pending = controller.change(
      initial.messageType || '',
      'emailEnabled',
      true,
    );
    controller.dispose();
    const before = publishes;
    release({ ...initial, emailEnabled: true, revision: '2' });
    await pending;
    expect(publishes).toBe(before);
  });
});
