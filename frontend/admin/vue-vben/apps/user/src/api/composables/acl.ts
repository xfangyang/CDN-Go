// M7-06 ACL: 用户端维护自己的 ACL，可引用系统级的.
import type { cdnservicev1_Acl as ApiAcl } from '@cdn/api/user';

import type { AclApi, AclRow } from '#/views/acl/acl-form';

import { userApi } from '#/api/client';
import { aclListOf, aclOf } from '#/views/acl/acl-map';

const service = () => userApi.myAclService;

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

export const myAclApi: AclApi = {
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
