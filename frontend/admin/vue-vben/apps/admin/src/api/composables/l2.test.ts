import type { CdnL2MemberInput } from './l2';

import { createApp, effectScope } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { describe, expect, it, vi } from 'vitest';

import { PaginationQuery } from '#/transport/rest';

import {
  fetchL2Conditions,
  fetchL2Configs,
  fetchL2Configuration,
  l2MemberKey,
  setL2NodeWeight,
  useCreateL2Condition,
  useDeleteL2Condition,
  useDeleteL2Config,
  useSaveL2Members,
  useUpdateL2Condition,
  useUpdateL2Config,
  validateL2Members,
} from './l2';

const methods = vi.hoisted(() => ({
  config: {
    Configuration: vi.fn(),
    Delete: vi.fn(),
    List: vi.fn(),
    SaveMembers: vi.fn(),
    Update: vi.fn(),
  },
  condition: {
    Create: vi.fn(),
    Delete: vi.fn(),
    List: vi.fn(),
    Update: vi.fn(),
  },
}));
vi.mock('#/api/cdn-client', () => ({
  cdnApiClient: {
    l2ConfigService: methods.config,
    l2ConditionService: methods.condition,
  },
}));
vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
const member = (
  conditionId = '0',
  nodeId = '9007199254740993',
  weight = 1,
): CdnL2MemberInput => ({ nodeId, conditionId, weight });

describe('m4-06 R-L2-01 U-065 member and mutation contracts', () => {
  it('allows one node under multiple conditions with one weight and preserves full membership', () => {
    const draft = [
      member(),
      member('9007199254740994'),
      member('0', '9007199254740992'),
    ];
    expect(l2MemberKey(member())).not.toBe(
      l2MemberKey(member('9007199254740994')),
    );
    const changed = setL2NodeWeight(draft, '9007199254740993', 100);
    expect(changed.map((row) => row.weight)).toEqual([100, 100, 1]);
    expect(draft.map((row) => row.weight)).toEqual([1, 1, 1]);
    expect(
      validateL2Members([
        { nodeId: '9007199254740993', conditionId: undefined },
      ]),
    ).toEqual([member()]);
  });
  it('rejects duplicate node and condition pairs, inconsistent weights and out of range weights', () => {
    expect(() => validateL2Members([member(), member()])).toThrow(
      'L2_MEMBER_DUPLICATE',
    );
    expect(() =>
      validateL2Members([member(), member('2', undefined, 2)]),
    ).toThrow('L2_WEIGHT_CONFLICT');
    for (const weight of [0, 101, 1.5, Number.NaN])
      expect(() => validateL2Members([member('0', undefined, weight)])).toThrow(
        'L2_WEIGHT_INVALID',
      );
    expect(validateL2Members([])).toEqual([]);
  });
  it('sends exact uint64 revisions, explicit false DSL, field masks and full-set members; stale errors are not retried', async () => {
    const client = new QueryClient();
    const app = createApp({});
    app.use(VueQueryPlugin, { queryClient: client });
    const scope = effectScope();
    const mutations = app.runWithContext(() =>
      scope.run(() => ({
        update: useUpdateL2Config(),
        condition: useUpdateL2Condition(),
        create: useCreateL2Condition(),
        removeConfig: useDeleteL2Config(),
        removeCondition: useDeleteL2Condition(),
        save: useSaveL2Members(),
      })),
    );
    if (!mutations) throw new Error('M406 test scope unavailable');
    try {
      for (const service of Object.values(methods))
        for (const method of Object.values(service))
          method.mockResolvedValue({});
      const id = '9007199254740993';
      const revision = '9007199254740995';
      await mutations.update.mutateAsync({
        id,
        revision,
        values: {
          areaId: '9007199254740992',
          loadMethod: 'L2_LOAD_METHOD_URL_HASH',
        },
      });
      expect(methods.config.Update).toHaveBeenLastCalledWith({
        id,
        revision,
        data: {
          areaId: '9007199254740992',
          loadMethod: 'L2_LOAD_METHOD_URL_HASH',
        },
        updateMask: 'areaId,loadMethod',
      });
      const expressionJson = '{"version":1,"match":{"is_overseas":false}}';
      await mutations.condition.mutateAsync({
        id,
        revision,
        values: { expressionJson },
      });
      expect(methods.condition.Update).toHaveBeenLastCalledWith({
        id,
        revision,
        data: { expressionJson },
        updateMask: 'expressionJson',
      });
      await mutations.create.mutateAsync({ name: 'FAKE_M406', expressionJson });
      expect(methods.condition.Create).toHaveBeenLastCalledWith({
        data: { name: 'FAKE_M406', expressionJson },
      });
      await mutations.save.mutateAsync({
        id,
        revision,
        members: [member(), member('2')],
      });
      expect(methods.config.SaveMembers).toHaveBeenLastCalledWith({
        id,
        revision,
        members: [member(), member('2')],
      });
      await mutations.removeConfig.mutateAsync({ id, revision });
      await mutations.removeCondition.mutateAsync({ id, revision });
      expect(methods.config.Delete).toHaveBeenLastCalledWith({ id, revision });
      expect(methods.condition.Delete).toHaveBeenLastCalledWith({
        id,
        revision,
      });
      methods.config.SaveMembers.mockRejectedValueOnce(
        new Error('STALE_REVISION'),
      );
      await expect(
        mutations.save.mutateAsync({ id, revision, members: [] }),
      ).rejects.toThrow('STALE_REVISION');
      expect(methods.config.SaveMembers).toHaveBeenCalledTimes(2);
    } finally {
      scope.stop();
      client.clear();
    }
  });
  it('uses pagination and contains on names without adding ID fuzzy search', async () => {
    methods.config.List.mockResolvedValue({ items: [], total: '0' });
    methods.condition.List.mockResolvedValue({ items: [], total: '0' });
    methods.config.Configuration.mockResolvedValue({});
    const query = new PaginationQuery({
      paging: { page: 2, pageSize: 10 },
      formValues: { name: 'FAKE' },
    });
    await fetchL2Configs(query);
    await fetchL2Conditions(query);
    expect(methods.config.List).toHaveBeenLastCalledWith(
      expect.objectContaining({
        page: 2,
        pageSize: 10,
        query: '{"name__contains":"FAKE"}',
      }),
    );
    expect(methods.condition.List).toHaveBeenLastCalledWith(
      query.toRawParams(),
    );
    await fetchL2Configuration('9007199254740993');
    expect(methods.config.Configuration).toHaveBeenLastCalledWith({
      id: '9007199254740993',
    });
  });
});
