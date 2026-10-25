import type { CdnLineMemberInput } from './line-group';

import { createApp, effectScope } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { describe, expect, it, vi } from 'vitest';

import {
  lineIPKey,
  lineMemberKey,
  patchLineMembers,
  useSaveLineMembers,
  useUpdateLineGroup,
} from './line-group';

const methods = vi.hoisted(() => ({ SaveMembers: vi.fn(), Update: vi.fn() }));
vi.mock('#/api/cdn-client', () => ({
  cdnApiClient: { lineGroupService: methods },
}));
vi.mock('@vben/locales', () => ({
  i18n: { global: { t: (key: string) => key } },
}));

const member = (nodeId: string, dnsLine = 'DEFAULT'): CdnLineMemberInput => ({
  nodeId,
  nodeIpId: '0',
  dnsLine,
  role: 'LINE_MEMBER_ROLE_PRIMARY',
  weight: 1,
  enabled: true,
});

describe('m4-03 member draft and revision contracts', () => {
  it('u-061 keeps unchanged frozen rows and other DNS lines while editing selected members', () => {
    const frozen = member('9007199254740993');
    const other = member('9007199254740994');
    const telecom = member('9007199254740994', 'CN_TELECOM');
    const rows = [frozen, other, telecom];
    const protectedIPs = new Set([lineIPKey(frozen)]);
    const patched = patchLineMembers(
      rows,
      new Set([lineMemberKey(other)]),
      { role: 'LINE_MEMBER_ROLE_BACKUP', weight: 80 },
      protectedIPs,
    );
    expect(patched).toEqual([
      frozen,
      { ...other, role: 'LINE_MEMBER_ROLE_BACKUP', weight: 80 },
      telecom,
    ]);
    expect(rows[1]?.weight).toBe(1);
    expect(() =>
      patchLineMembers(
        rows,
        new Set([lineMemberKey(frozen), lineMemberKey(other)]),
        null,
        protectedIPs,
      ),
    ).toThrow('LINE_MEMBER_FROZEN');
    expect(rows).toEqual([frozen, other, telecom]);
    expect(
      patchLineMembers(
        rows,
        new Set([lineMemberKey(other)]),
        null,
        protectedIPs,
      ),
    ).toEqual([frozen, telecom]);
  });
  it('does not collapse adjacent bigint node/IP identities', () => {
    const a = member('9007199254740993');
    const b = member('9007199254740992');
    expect(lineIPKey(a)).not.toBe(lineIPKey(b));
    expect(lineMemberKey(a)).not.toBe(
      lineMemberKey({ ...a, dnsLine: 'CN_TELECOM' }),
    );
  });
  it('r-LINE-01/U-061 sends field masks, revisions and the full unchanged membership set', async () => {
    const client = new QueryClient();
    const app = createApp({});
    app.use(VueQueryPlugin, { queryClient: client });
    const scope = effectScope();
    const mutations = app.runWithContext(() =>
      scope.run(() => ({
        save: useSaveLineMembers(),
        update: useUpdateLineGroup(),
      })),
    );
    if (!mutations) throw new Error('test scope unavailable');
    try {
      methods.SaveMembers.mockResolvedValue({});
      methods.Update.mockResolvedValue({});
      const members = [member('9007199254740993'), member('9007199254740994')];
      await mutations.save.mutateAsync({
        id: '9007199254740995',
        revision: '11',
        members,
      });
      expect(methods.SaveMembers).toHaveBeenCalledWith({
        id: '9007199254740995',
        revision: '11',
        members,
      });
      await mutations.update.mutateAsync({
        id: '9007199254740995',
        revision: '12',
        values: { name: 'FAKE_M403 changed' },
      });
      expect(methods.Update.mock.calls[0]?.[0]).toMatchObject({
        id: '9007199254740995',
        revision: '12',
        data: { name: 'FAKE_M403 changed' },
        updateMask: 'name',
      });
    } finally {
      scope.stop();
      client.clear();
    }
  });
});
