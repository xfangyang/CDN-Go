import type { StoreProfile } from '#/api';

import { defineStore } from 'pinia';

import { sellerQueryClient } from '#/plugins/vue-query';

const storageKey = 'cdn-license:store:session:v1';
// 客户会话与销售方隔离；密码、验证码、激活码和 TOTP 材料只在页面内存。
export const useStoreAuth = defineStore('license-store-auth', {
  state: () => ({
    token: sessionStorage.getItem(storageKey) || '',
    profile: null as null | StoreProfile,
  }),
  actions: {
    setToken(token: string) {
      this.token = token;
      sessionStorage.setItem(storageKey, token);
    },
    clear() {
      sellerQueryClient.removeQueries({ queryKey: ['store'] });
      this.token = '';
      this.profile = null;
      sessionStorage.removeItem(storageKey);
    },
  },
});
