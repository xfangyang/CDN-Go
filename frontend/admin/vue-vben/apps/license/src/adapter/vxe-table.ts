import { onBeforeUnmount, onMounted } from 'vue';

import {
  setupVbenVxeTable,
  useVbenVxeGrid as useBaseVxeGrid,
} from '@vben/plugins/vxe-table';

import { toPaginationTotal } from '#/transport/rest/pagination';

import { useVbenForm } from './form';

setupVbenVxeTable({
  useVbenForm,
  configVxeTable: (ui) => {
    ui.formats.add('formatDateTime', {
      cellFormatMethod: ({ cellValue }) =>
        cellValue
          ? new Intl.DateTimeFormat(undefined, {
              timeZone: import.meta.env.VITE_GLOB_TIMEZONE || 'Asia/Shanghai',
              dateStyle: 'medium',
              timeStyle: 'short',
            }).format(new Date(cellValue))
          : '—',
    });
    ui.setConfig({
      grid: {
        minHeight: 260,
        formConfig: { enabled: false },
        proxyConfig: {
          autoLoad: true,
          response: {
            result: 'items',
            total: ({ data }) => {
              return toPaginationTotal(data?.total);
            },
          },
          showActiveMsg: false,
          showResponseMsg: false,
        },
      },
    });
  },
});
/** 顶部栏加内容区上下留白 / the header plus the padding around the content. */
const GRID_CHROME_HEIGHT = 88;
const GRID_MIN_MAX_HEIGHT = 480;

/**
 * 表格高度随行数增长，超过一屏后在表格内滚动（表头保持可见）。
 * A grid grows with its rows and scrolls inside only once it is taller than the
 * window. The portal layout gives pages no fixed height, so `height: 'auto'` would
 * collapse every grid to its minimum.
 */
export function gridMaxHeight(viewportHeight: number) {
  return Math.max(GRID_MIN_MAX_HEIGHT, viewportHeight - GRID_CHROME_HEIGHT);
}

export const useVbenVxeGrid: typeof useBaseVxeGrid = (options) => {
  const [Grid, api] = useBaseVxeGrid(options);
  let applied = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  function fit() {
    const maxHeight = gridMaxHeight(window.innerHeight);
    // 高度没变就不写，避免表格无谓地重装列 / only write real changes.
    if (maxHeight === applied) return;
    applied = maxHeight;
    api.setGridOptions({ maxHeight });
  }
  function resized() {
    clearTimeout(timer);
    timer = setTimeout(fit, 150);
  }
  fit();
  onMounted(() => window.addEventListener('resize', resized));
  onBeforeUnmount(() => {
    clearTimeout(timer);
    window.removeEventListener('resize', resized);
  });
  return [Grid, api] as const;
};
export type * from '@vben/plugins/vxe-table';
