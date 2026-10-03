import { defineStore } from 'pinia';

import {
  type identityservicev1_ListOrgUnitResponse as ListOrgUnitResponse,
  type identityservicev1_ListUserResponse as ListUserResponse,
} from '#/api';
import {
  fetchListOrgUnits,
  fetchListUsers,
  PaginationQuery,
} from '#/api';

interface UserViewState {
  loading: boolean; // 加载状态

  currentOrgUnitId: number | undefined; // 当前选中的组织ID

  userList: ListUserResponse; // 用户列表
  orgUnitList: ListOrgUnitResponse; // 组织列表
}

/**
 * 用户视图状态管理
 */
export const useUserViewStore = defineStore('user-view', {
  state: (): UserViewState => ({
    currentOrgUnitId: undefined,
    loading: false,
    userList: { items: [], total: 0 },
    orgUnitList: { items: [], total: 0 },
  }),

  actions: {
    /**
     * 获取组织列表
     */
    async fetchOrgUnitList(formValues?: any): Promise<ListOrgUnitResponse> {
      this.loading = true;
      try {
        this.orgUnitList = await fetchListOrgUnits(
          new PaginationQuery({
            formValues: {
              ...formValues,
              status: 'ON',
            },
          }),
        );
      } catch (error) {
        console.error('获取组织失败:', error);
        this.resetOrgUnitList();
      } finally {
        this.loading = false;
      }

      return this.orgUnitList;
    },

    /**
     * 根据组织获取用户列表
     */
    async fetchUserList(
      currentPage: number,
      pageSize: number,
      formValues: any,
    ): Promise<ListUserResponse> {
      this.loading = true;
      try {
        this.userList = await fetchListUsers(
          new PaginationQuery({
            paging: { page: currentPage, pageSize },
            formValues: {
              ...formValues,
              org_unit_id: this.currentOrgUnitId,
            },
          }),
        );
      } catch (error) {
        console.error(
          `获取组织[${this.currentOrgUnitId}]的用户失败:`,
          error,
        );
        this.resetUserList();
      } finally {
        this.loading = false;
      }

      return this.userList;
    },

    resetOrgUnitList() {
      this.orgUnitList = { items: [], total: 0 };
    },

    resetUserList() {
      this.userList = { items: [], total: 0 };
    },

    setCurrentOrgUnitId(orgUnitId: number | undefined) {
      this.currentOrgUnitId = orgUnitId;
    },

  },
});
