import { describe, expect, it, vi } from 'vitest';

import { withPackageNames } from './owner-name';

const fetchUserPackages = vi.hoisted(() => vi.fn());
vi.mock('#/api', () => ({ fetchCdnCustomers: vi.fn(), fetchUserPackages }));

describe('列表里的套餐名', () => {
  it('按编号查名称时用接口接受的排序字段', async () => {
    fetchUserPackages.mockResolvedValue({
      items: [{ package: { id: '1', name: 'test package' } }],
    });
    const result = await withPackageNames({
      items: [{ userPackageId: '1' }],
    });
    expect(fetchUserPackages.mock.calls[0]?.[0].orderBy).toEqual(['-id']);
    expect(result.items?.[0]).toMatchObject({ packageName: 'test package' });
  });
});
