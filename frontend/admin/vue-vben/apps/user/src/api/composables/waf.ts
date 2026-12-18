// M7-09 WAF 规则库: 用户端维护自己的规则库，可引用全局的.
import type { cdnservicev1_WafLibrary as ApiWaf } from '@cdn/api/user';

import type { WafApi, WafRow } from '#/views/waf/waf-form';

import { userApi } from '#/api/client';
import { wafListOf, wafOf, wafRulesData } from '#/views/waf/waf-map';

const service = () => userApi.myWafService;

/** Fills the generated request type; server-owned fields stay unset. */
const wafData = (w: WafRow): ApiWaf => ({
  builtinCode: undefined,
  createdAt: undefined,
  id: undefined,
  lastSyncError: undefined,
  name: w.name,
  remark: w.remark,
  revision: w.revision,
  ruleCount: undefined,
  rules: wafRulesData(w.rules),
  scope: undefined,
  subscriptionIntervalMinutes: w.intervalMinutes,
  subscriptionUrl: w.subscriptionUrl.trim(),
  system: undefined,
  updatedAt: undefined,
  usedBySites: undefined,
});

export const myWafApi: WafApi = {
  async create(data) {
    return wafOf(await service().Create({ data: wafData(data) }));
  },
  async delete(id) {
    await service().Delete({ id });
  },
  async get(id) {
    return wafOf(await service().Get({ id }));
  },
  async list() {
    return wafListOf(await service().List({}));
  },
  async update(id, data) {
    return wafOf(await service().Update({ data: wafData(data), id }));
  },
};
