import type { authenticationservicev1_LoginResponse } from '@cdn/api/user';

import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it } from 'vitest';

import { userQueryClient } from '#/plugins/vue-query';

import { useUserAuth } from './auth';

function response(
  values: Partial<authenticationservicev1_LoginResponse>,
): authenticationservicev1_LoginResponse {
  return {
    access_token: undefined,
    expires_in: undefined,
    mustChangePassword: false,
    token_type: 'bearer',
    ...values,
  };
}
describe('m2-01 R-AUTH-01/05 user session and tickets', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    localStorage.clear();
    sessionStorage.clear();
    userQueryClient.clear();
  });
  it('keeps initial-password and MFA tickets out of business session and storage', () => {
    const auth = useUserAuth();
    expect(
      auth.accept(
        response({
          initialPasswordTicket: 'test-only-initial',
          mustChangePassword: true,
        }),
      ),
    ).toBe('/auth/initial-password');
    expect(auth.token).toBe('');
    expect(auth.accept(response({ mfa_operation_id: 'test-only-mfa' }))).toBe(
      '/auth/mfa',
    );
    expect(auth.initialTicket).toBe('');
    expect(auth.token).toBe('');
    expect(localStorage.length + sessionStorage.length).toBe(0);
  });
  it('clears only the user namespace and query cache on logout', () => {
    const auth = useUserAuth();
    sessionStorage.setItem(
      'test-only-license-session',
      'test-only-other-portal',
    );
    expect(
      auth.accept(response({ access_token: 'test-only-user-access' })),
    ).toBe('/account/security');
    userQueryClient.setQueryData(['user', 'private'], {
      label: 'test-only-customer',
    });
    auth.clear();
    expect(auth.token).toBe('');
    expect(auth.mfaOperation).toBe('');
    expect(auth.initialTicket).toBe('');
    expect(userQueryClient.getQueryCache().getAll()).toHaveLength(0);
    expect(sessionStorage.getItem('test-only-license-session')).toBe(
      'test-only-other-portal',
    );
  });
  it('rejects a response with no usable session or operation ticket', () => {
    expect(() => useUserAuth().accept(response({}))).toThrow(
      'INVALID_LOGIN_RESPONSE',
    );
  });
});
