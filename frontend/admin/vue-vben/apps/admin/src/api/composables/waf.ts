// M7-09 WAF 规则库: 管理端维护全局规则库（手工或订阅）.
import type { cdnservicev1_WafLibrary as ApiWaf } from '@cdn/api/cdn/admin';

import type { WafApi, WafRow } from '#/views/app/cdn/waf/waf-form';

import { cdnApiClient } from '#/api/cdn-client';
import { wafListOf, wafOf, wafRulesData } from '#/views/app/cdn/waf/waf-map';

const service = () => cdnApiClient.wafService;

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

export const cdnWafApi: WafApi = {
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
  async sync(id) {
    return wafOf(await service().SyncNow({ id }));
  },
  async update(id, data) {
    return wafOf(await service().Update({ data: wafData(data), id }));
  },
};
