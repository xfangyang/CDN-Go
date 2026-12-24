import { beforeEach, describe, expect, it, vi } from 'vitest';

import { fetchLicenseOptions, fetchTemplateOptions } from './seller-options';

const { fetchResource } = vi.hoisted(() => ({ fetchResource: vi.fn() }));
vi.mock('./resources', () => ({ fetchResource }));
vi.mock('#/transport/rest/pagination', () => ({
  PaginationQuery: class {
    formValues: Record<string, unknown>;
    constructor(data: { formValues: Record<string, unknown> }) {
      this.formValues = data.formValues;
    }
  },
}));

const asked = () =>
  fetchResource.mock.calls.map(([resource, query]) => [
    resource,
    query.formValues,
  ]);

describe('m7 license portal reference options', () => {
  beforeEach(() => {
    fetchResource.mockReset();
  });

  it('finds licenses by customer name', async () => {
    fetchResource.mockImplementation(async (resource, query) => {
      if (resource === 'licenses') {
        return { items: [{ id: '3', customerId: '2' }] };
      }
      return query.formValues.id__in || query.formValues.name
        ? { items: [{ id: '2', name: 'test-only customer' }] }
        : { items: [] };
    });
    await expect(fetchLicenseOptions('test-only')).resolves.toEqual([
      { label: '#3 · test-only customer', value: '3' },
    ]);
    expect(asked()).toContainEqual(['licenses', { customerId__in: ['2'] }]);
  });

  it('offers enabled templates and still resolves one by number', async () => {
    fetchResource.mockResolvedValue({ items: [{ id: '4', name: 'basic' }] });
    await expect(fetchTemplateOptions('4')).resolves.toEqual([
      { label: 'basic (#4)', value: '4' },
    ]);
    expect(asked()).toEqual([
      ['templates', { id: '4' }],
      ['templates', { enabled: true, name: '4' }],
    ]);
  });

  it('returns nothing to show when the list cannot be read', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    fetchResource.mockRejectedValue(new Error('denied'));
    await expect(fetchTemplateOptions()).resolves.toBeUndefined();
  });
});
