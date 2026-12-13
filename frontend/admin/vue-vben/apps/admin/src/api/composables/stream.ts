// M6-09 四层转发: administrator access to every user's rules. Owner IDs are
// required when creating rules, groups and defaults.
import type { cdnservicev1_Stream as CdnStream } from '@cdn/api/cdn/admin';

import type {
  StreamApi,
  StreamInput,
  StreamRow,
} from '#/views/app/cdn/stream/stream-form';

import { cdnApiClient } from '#/api/cdn-client';
import { makeUpdateMask } from '#/transport/rest';

export type { CdnStream };

/** Fills the generated request type; unset fields stay out of the body. */
export function toCdnStreamData(data: StreamInput): CdnStream {
  return {
    aclIpRules: data.aclIpRules,
    balance: data.balance as CdnStream['balance'],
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

const service = () => cdnApiClient.streamService;

export const cdnStreamApi: StreamApi = {
  batchCreate: (request) => service().BatchCreate(request),
  batchUpdate: (rows, data, paths) =>
    service().BatchUpdate({
      data: toCdnStreamData(data),
      items: rows.map((row) => ({ id: row.id, revision: row.revision })),
      updateMask: makeUpdateMask(paths, false),
    }),
  create: (data) => service().Create({ data: toCdnStreamData(data) }),
  createGroup: (name, userId) =>
    service().CreateGroup({
      data: { id: undefined, name, streamCount: undefined, userId },
    }),
  async getDefaults(userId) {
    const d = await service().GetDefaults({ userId });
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
      userId: request.userId,
    });
    return {
      items: (result.items ?? []) as StreamRow[],
      total: Number(result.total ?? 0),
    };
  },
  async listGroups(userId) {
    const result = await service().ListGroups({ userId });
    return result.items ?? [];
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
      data: toCdnStreamData(data),
      id: row.id,
      revision: row.revision,
      updateMask: makeUpdateMask(paths, false),
    }),
  updateDefaults: (data) =>
    service().UpdateDefaults({
      data: {
        balance: data.balance as CdnStream['balance'] & string,
        protocol: data.protocol as 'STREAM_PROTOCOL_TCP',
        proxyProtocol: data.proxyProtocol,
        userId: data.userId,
      },
    }),
};
