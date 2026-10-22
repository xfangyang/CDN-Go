import { createApp, effectScope, nextTick, ref } from 'vue';

import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query';
import { describe, expect, it, vi } from 'vitest';

import { useNodeUpgrade } from './node-upgrade';

const methods = vi.hoisted(() => ({
  Get: vi.fn(),
  List: vi.fn(),
  Create: vi.fn(),
}));
vi.mock('#/api/cdn-client', () => ({
  cdnApiClient: { nodeUpgradeService: methods },
}));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));

describe('m3-08 upgrade progress isolation', () => {
  it('keeps bigint identity strings in the real pagination contract and represents empty history', async () => {
    methods.List.mockResolvedValue({ items: [], total: '0' });
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const app = createApp({});
    app.use(VueQueryPlugin, { queryClient: client });
    const scope = effectScope();
    const id = ref('');
    const node = ref('9007199254742101');
    const open = ref(true);
    const query = app.runWithContext(() =>
      scope.run(() => useNodeUpgrade(id, node, open)),
    );
    if (!query) throw new Error('TEST ONLY query scope unavailable');
    try {
      await vi.waitFor(() => expect(query.data.value).toBeNull());
      expect(JSON.stringify(methods.List.mock.calls[0]?.[0])).toContain(
        node.value,
      );
      expect(JSON.stringify(methods.List.mock.calls[0]?.[0])).toContain(
        'node_id',
      );
    } finally {
      scope.stop();
      client.clear();
    }
  });
  it('does not show a late response from a previous upgrade after switching plans', async () => {
    let release: (value: { id: string; status: string }) => void = () => {};
    const old = new Promise<{ id: string; status: string }>((resolve) => {
      release = resolve;
    });
    methods.Get.mockImplementation(({ id }: { id: string }) =>
      id === '1' ? old : Promise.resolve({ id, status: 'OBSERVING' }),
    );
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const app = createApp({});
    app.use(VueQueryPlugin, { queryClient: client });
    const scope = effectScope();
    const id = ref('1');
    const query = app.runWithContext(() =>
      scope.run(() => useNodeUpgrade(id, ref(''), ref(true))),
    );
    if (!query) throw new Error('TEST ONLY query scope unavailable');
    try {
      await vi.waitFor(() =>
        expect(methods.Get).toHaveBeenCalledWith({ id: '1' }),
      );
      id.value = '2';
      await vi.waitFor(() => expect(query.data.value?.id).toBe('2'));
      release({ id: '1', status: 'FAILED' });
      await nextTick();
      expect(query.data.value?.id).toBe('2');
      expect(query.data.value?.status).toBe('OBSERVING');
    } finally {
      scope.stop();
      client.clear();
    }
  });
});
