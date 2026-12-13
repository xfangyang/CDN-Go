// M6-09 四层转发: the customer's own forwarding rules, groups and defaults.
import type { cdnservicev1_Stream as MyStream } from '@cdn/api/user';

import type {
  StreamApi,
  StreamInput,
  StreamRow,
} from '#/views/streams/stream-form';

import { userApi } from '#/api/client';
import { PaginationQuery } from '#/transport/rest/pagination';

export type { MyStream };

/** Fills the generated request type; unset fields stay out of the body. */
export function toStreamData(data: StreamInput): MyStream {
  return {
    aclIpRules: data.aclIpRules,
    balance: data.balance as MyStream['balance'],
    cname: undefined,
    connLimitPerIp: data.connLimitPerIp,
    createdAt: undefined,
    disableReasons: undefined,
    groupId: data.groupId,
    id: undefined,
    listen: data.listen,
    listens: undefined,
    origins: data.origins,
    proxyProtocol: data.proxyProtocol,
    remark: data.remark,
    revision: undefined,
    status: undefined,
    updatedAt: undefined,
    userId: data.userId,
    userPackageId: data.userPackageId,
  };
}

function rowOf(row: MyStream): StreamRow {
  return row as StreamRow;
}

const service = () => userApi.myStreamService;

export const myStreamApi: StreamApi = {
  batchCreate: (request) =>
    service().BatchCreate({ ...request, userId: undefined }),
  batchUpdate: (rows, data, paths) =>
    service().BatchUpdate({
      data: toStreamData(data),
      items: rows.map((row) => ({ id: row.id, revision: row.revision })),
      updateMask: paths.join(','),
    }),
  create: (data) => service().Create({ data: toStreamData(data) }),
  createGroup: (name) =>
    service().CreateGroup({
      data: { id: undefined, name, streamCount: undefined },
    }),
  async getDefaults() {
    const d = await service().GetDefaults({});
    return {
      balance: d.balance ?? 'STREAM_BALANCE_ROUND_ROBIN',
      protocol: d.protocol ?? 'STREAM_PROTOCOL_TCP',
      proxyProtocol: d.proxyProtocol ?? false,
    };
  },
  async list(request) {
    const result = await service().List({
      groupId: request.groupId,
      page: request.page,
      pageSize: request.pageSize,
      port: request.port,
    });
    return {
      items: (result.items ?? []).map((row) => rowOf(row)),
      total: Number(result.total ?? 0),
    };
  },
  async listGroups() {
    const result = await service().ListGroups({});
    return result.items ?? [];
  },
  async packages() {
    const result = await userApi.myUserPackageService.List(
      new PaginationQuery({
        orderBy: ['-id'],
        paging: { page: 1, pageSize: 100 },
      }).toRawParams(),
    );
    return (result.items ?? []).map((row) => ({
      label: `${row.name ?? row.id} · ${row.cnameFqdn ?? ''}`,
      value: row.id ?? '',
    }));
  },
  remove: (row) => service().Delete({ id: row.id, revision: row.revision }),
  removeGroup: (id) => service().DeleteGroup({ id }),
  renameGroup: (id, name) => service().UpdateGroup({ id, name }),
  setEnabled(row, enabled) {
    const request = { id: row.id, revision: row.revision };
    return enabled ? service().Enable(request) : service().Disable(request);
  },
  update: (row, data, paths) =>
    service().Update({
      data: toStreamData(data),
      id: row.id,
      revision: row.revision,
      updateMask: paths.join(','),
    }),
  updateDefaults: (data) =>
    service().UpdateDefaults({
      data: {
        balance: data.balance as MyStream['balance'] & string,
        protocol: data.protocol as 'STREAM_PROTOCOL_TCP',
        proxyProtocol: data.proxyProtocol,
      },
    }),
};
