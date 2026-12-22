import type { licenseservicev1_SellerProfile } from '#/api';

import { defineStore } from 'pinia';

import { sellerQueryClient } from '#/plugins/vue-query';

import {
  dropSessionToken,
  readSessionToken,
  writeSessionToken,
} from './session-token';

const storageKey = 'cdn-license:seller:session:v1';
// 仅持久化销售方正式会话；票据、密码和 TOTP 初始化材料只存在页面内存。
export const useSellerAuth = defineStore('license-seller-auth', {
  state: () => ({
    token: readSessionToken(storageKey),
    profile: null as licenseservicev1_SellerProfile | null,
  }),
  actions: {
    setToken(token: string) {
      this.token = token;
      writeSessionToken(storageKey, token);
    },
    clear() {
      sellerQueryClient.removeQueries({ queryKey: ['seller'] });
      dropSessionToken(storageKey, this.token);
      this.token = '';
      this.profile = null;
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
