import type {
  authenticationservicev1_LoginResponse,
  cdnservicev1_MasterAccount,
} from '@cdn/api/user';

import { defineStore } from 'pinia';

import { userQueryClient } from '#/plugins/vue-query';

// R-AUTH-01/05: business tokens and operation tickets stay in this portal's memory.
export const useUserAuth = defineStore('cdn-user-auth', {
  state: () => ({
    token: '',
    sessionVersion: 0,
    menuKeys: [] as string[],
    navigationReady: false,
    navigationError: false,
    mfaOperation: '',
    initialTicket: '',
    profile: null as cdnservicev1_MasterAccount | null,
  }),
  actions: {
    accept(response: authenticationservicev1_LoginResponse) {
      this.clear();
      this.token = response.access_token || '';
      this.mfaOperation = response.mfa_operation_id || '';
      this.initialTicket = response.initialPasswordTicket || '';
      if (this.initialTicket) return '/auth/initial-password';
      if (this.mfaOperation) return '/auth/mfa';
      if (!this.token) throw new Error('INVALID_LOGIN_RESPONSE');
      return '/account/security';
    },
    clear() {
      this.sessionVersion++;
      this.token = '';
      this.profile = null;
      this.menuKeys = [];
      this.navigationReady = false;
      this.navigationError = false;
      this.mfaOperation = '';
      this.initialTicket = '';
      userQueryClient.clear();
    },
  },
});
