import { setupVbenVxeTable, useVbenVxeGrid } from '@vben/plugins/vxe-table';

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
export { useVbenVxeGrid };
export type * from '@vben/plugins/vxe-table';
