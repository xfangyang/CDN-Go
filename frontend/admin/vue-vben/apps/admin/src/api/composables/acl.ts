// M7-06 ACL: 管理端维护系统级 ACL.
import type { cdnservicev1_Acl as ApiAcl } from '@cdn/api/cdn/admin';

import type { AclApi, AclRow } from '#/views/app/cdn/acl/acl-form';

import { cdnApiClient } from '#/api/cdn-client';
import { aclListOf, aclOf } from '#/views/app/cdn/acl/acl-map';

const service = () => cdnApiClient.aclService;

/** Fills the generated request type; server-owned fields stay unset. */
const aclData = (a: AclRow): ApiAcl => ({
  createdAt: undefined,
  defaultAction: a.defaultAction,
  enabled: a.enabled,
  id: undefined,
  name: a.name,
  remark: a.remark,
  revision: a.revision,
  rules: a.rules.map((r) => ({
    action: r.action,
    conditions: r.conditions.map((c) => ({
      field: c.field,
      key: c.key,
      op: c.op,
      values: c.values,
    })),
  })),
  system: undefined,
  updatedAt: undefined,
  usedBySites: undefined,
});

export const cdnAclApi: AclApi = {
  async create(data) {
    return aclOf(await service().Create({ data: aclData(data) }));
  },
  async delete(id) {
    await service().Delete({ id });
  },
  async list() {
    return aclListOf(await service().List({}));
  },
  async update(id, data) {
    return aclOf(await service().Update({ data: aclData(data), id }));
  },
};
