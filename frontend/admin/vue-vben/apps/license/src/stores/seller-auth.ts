import type { licenseservicev1_SellerProfile } from '#/api';

import { defineStore } from 'pinia';

import { sellerQueryClient } from '#/plugins/vue-query';

const storageKey = 'cdn-license:seller:session:v1';
// 仅持久化销售方正式会话；票据、密码和 TOTP 初始化材料只存在页面内存。
export const useSellerAuth = defineStore('license-seller-auth', {
  state: () => ({
    token: sessionStorage.getItem(storageKey) || '',
    profile: null as licenseservicev1_SellerProfile | null,
  }),
  actions: {
    setToken(token: string) {
      this.token = token;
      sessionStorage.setItem(storageKey, token);
    },
    clear() {
      sellerQueryClient.removeQueries({ queryKey: ['seller'] });
      this.token = '';
      this.profile = null;
      sessionStorage.removeItem(storageKey);
    },
    can(permission: string) {
      return (
        this.profile?.permissions?.some(
          (p) => p === permission || p === 'sys:platform_admin',
        ) ?? false
      );
    },
  },
});
