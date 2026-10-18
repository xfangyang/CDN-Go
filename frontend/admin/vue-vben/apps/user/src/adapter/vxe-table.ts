import { setupVbenVxeTable, useVbenVxeGrid } from '@vben/plugins/vxe-table';

import { toPaginationTotal } from '#/transport/rest/pagination';

import { useVbenForm } from './form';

setupVbenVxeTable({
  useVbenForm,
  configVxeTable(ui) {
    ui.setConfig({
      grid: {
        minHeight: 180,
        height: 'auto',
        border: false,
        showOverflow: true,
        formConfig: { enabled: false },
        proxyConfig: {
          autoLoad: true,
          response: {
            result: 'items',
            list: 'items',
            total: ({ data }) => toPaginationTotal(data?.total),
          },
          showResponseMsg: false,
        },
      },
    });
  },
});
export { useVbenVxeGrid };
export type * from '@vben/plugins/vxe-table';
