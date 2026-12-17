// M7-01 CC 规则: 管理端维护系统级匹配器、过滤器和规则组.
import type {
  cdnservicev1_CcFilter as ApiFilter,
  cdnservicev1_CcRuleGroup as ApiGroup,
  cdnservicev1_CcMatcher as ApiMatcher,
} from '@cdn/api/cdn/admin';

import type {
  CcApi,
  CcFilterRow,
  CcGroupRow,
  CcMatcherRow,
} from '#/views/app/cdn/cc/cc-form';

import { cdnApiClient } from '#/api/cdn-client';
import {
  filter2ToApi,
  filterOf,
  groupOf,
  listOf,
  matcherOf,
} from '#/views/app/cdn/cc/cc-map';

const service = () => cdnApiClient.ccService;

/** Fills the generated request type; server-owned fields stay unset. */
const matcherData = (m: CcMatcherRow): ApiMatcher => ({
  conditions: m.conditions.map((c) => ({
    field: c.field,
    key: c.key,
    op: c.op,
    values: c.values,
  })),
  createdAt: undefined,
  enabled: m.enabled,
  id: undefined,
  name: m.name,
  remark: m.remark,
  requiredCapabilities: undefined,
  system: undefined,
  updatedAt: undefined,
  usedByRules: undefined,
});

const filterData = (f: CcFilterRow): ApiFilter => ({
  createdAt: undefined,
  enabled: f.enabled,
  hasSecret: undefined,
  id: undefined,
  name: f.name,
  params: f.params,
  remark: f.remark,
  secret: f.type === 'URL_AUTH' && f.secret ? f.secret : undefined,
  system: undefined,
  type: f.type,
  updatedAt: undefined,
  usedByRules: undefined,
});

const groupData = (g: CcGroupRow): ApiGroup => ({
  createdAt: undefined,
  enabled: g.enabled,
  id: undefined,
  name: g.name,
  remark: g.remark,
  revision: g.revision,
  rules: g.rules.map((r) => ({
    action: r.action,
    enabled: r.enabled,
    filter1Id: r.filter1Id,
    filter2Id: filter2ToApi(r.filter2Id),
    id: undefined,
    matcherId: r.matcherId,
    matchMode: r.matchMode,
  })),
  sort: g.sort,
  system: undefined,
  updatedAt: undefined,
  usedBySites: undefined,
  visible: g.visible,
});

export const cdnCcApi: CcApi = {
  async createFilter(data) {
    return filterOf(await service().CreateFilter({ data: filterData(data) }));
  },
  async createGroup(data) {
    return groupOf(await service().CreateRuleGroup({ data: groupData(data) }));
  },
  async createMatcher(data) {
    return matcherOf(
      await service().CreateMatcher({ data: matcherData(data) }),
    );
  },
  async deleteFilter(id) {
    await service().DeleteFilter({ id });
  },
  async deleteGroup(id) {
    await service().DeleteRuleGroup({ id });
  },
  async deleteMatcher(id) {
    await service().DeleteMatcher({ id });
  },
  async listFilters() {
    return listOf(await service().ListFilters({}), filterOf);
  },
  async listGroups() {
    return listOf(await service().ListRuleGroups({}), groupOf);
  },
  async listMatchers() {
    return listOf(await service().ListMatchers({}), matcherOf);
  },
  async updateFilter(id, data) {
    return filterOf(
      await service().UpdateFilter({ data: filterData(data), id }),
    );
  },
  async updateGroup(id, data) {
    return groupOf(
      await service().UpdateRuleGroup({ data: groupData(data), id }),
    );
  },
  async updateMatcher(id, data) {
    return matcherOf(
      await service().UpdateMatcher({ data: matcherData(data), id }),
    );
  },
};
