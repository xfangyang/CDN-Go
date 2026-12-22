import { describe, expect, it, vi } from 'vitest';

import { gridMaxHeight } from './vxe-table';

vi.mock('@vben/plugins/vxe-table', () => ({
  setupVbenVxeTable: vi.fn(),
  useVbenVxeGrid: vi.fn(),
}));
vi.mock('./form', () => ({ useVbenForm: vi.fn() }));

describe('portal grid height', () => {
  it('lets a grid use the window below the header', () => {
    expect(gridMaxHeight(1103)).toBe(1015);
  });

  it('never squeezes a grid on a short window', () => {
    expect(gridMaxHeight(400)).toBe(480);
  });
});
