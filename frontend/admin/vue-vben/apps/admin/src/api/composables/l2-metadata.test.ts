import { createApp, effectScope } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { expect, it, vi } from 'vitest';

import { useUpdateCdnArea } from './area';
import { changedCdnFields, normalizeNodeLabels } from './l2-policy';
import { useUpdateLineGroup } from './line-group';
import { useUpdateCdnNode } from './node';

const methods = vi.hoisted(() => ({
  area: vi.fn(),
  line: vi.fn(),
  node: vi.fn(),
}));
vi.mock('#/api/cdn-client', () => ({
  cdnApiClient: {
    areaService: { Update: methods.area },
    lineGroupService: { Update: methods.line },
    nodeService: { Update: methods.node },
  },
}));
vi.mock('@vben/locales', () => ({
  $t: (key: string) => key,
  i18n: { global: { t: (key: string) => key } },
}));

it('m4-06 U-065 metadata and line references preserve uint64 identity and clear values in narrow masks', async () => {
  const client = new QueryClient();
  const app = createApp({});
  app.use(VueQueryPlugin, { queryClient: client });
  const scope = effectScope();
  const mutations = app.runWithContext(() =>
    scope.run(() => ({
      area: useUpdateCdnArea(),
      node: useUpdateCdnNode(),
      line: useUpdateLineGroup(),
    })),
  );
  if (!mutations) throw new Error('M406 scope unavailable');
  const id = '9007199254740993';
  const revision = '9007199254740995';
  try {
    for (const method of Object.values(methods)) method.mockResolvedValue({});
    await mutations.area.mutateAsync({
      id,
      revision,
      values: changedCdnFields(
        { isOverseas: true, name: 'FAKE' },
        { isOverseas: false, name: 'FAKE' },
      ),
    });
    expect(methods.area).toHaveBeenLastCalledWith({
      id,
      revision,
      data: { isOverseas: false },
      updateMask: 'isOverseas',
    });
    await mutations.node.mutateAsync({
      id,
      revision,
      values: { labels: normalizeNodeLabels([' Case ', 'Case', 'case']) },
    });
    expect(methods.node).toHaveBeenLastCalledWith({
      id,
      revision,
      data: { labels: ['Case', 'case'] },
      updateMask: 'labels',
    });
    await mutations.node.mutateAsync({ id, revision, values: { labels: [] } });
    expect(methods.node).toHaveBeenLastCalledWith({
      id,
      revision,
      data: { labels: [] },
      updateMask: 'labels',
    });
    await mutations.line.mutateAsync({
      id,
      revision,
      values: { l2ConfigId: '9007199254740992' },
    });
    expect(methods.line).toHaveBeenLastCalledWith({
      id,
      revision,
      data: { l2ConfigId: '9007199254740992' },
      updateMask: 'l2ConfigId',
    });
    await mutations.line.mutateAsync({
      id,
      revision,
      values: { l2ConfigId: '0' },
    });
    expect(methods.line).toHaveBeenLastCalledWith({
      id,
      revision,
      data: { l2ConfigId: '0' },
      updateMask: 'l2ConfigId',
    });
  } finally {
    scope.stop();
    client.clear();
  }
});
