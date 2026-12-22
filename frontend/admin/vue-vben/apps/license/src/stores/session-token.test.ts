import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it } from 'vitest';

import { useSellerAuth } from './seller-auth';
import { useStoreAuth } from './store-auth';

describe('license-auth: sign-in survives closing the app', () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    setActivePinia(createPinia());
  });

  it.each([
    ['seller', useSellerAuth, 'cdn-license:seller:session:v1'],
    ['store', useStoreAuth, 'cdn-license:store:session:v1'],
  ])('%s session is restored by a new window', (_, useAuth, key) => {
    useAuth().setToken('TEST ONLY token');
    // 关掉应用后 sessionStorage 清空、内存状态重建。
    sessionStorage.clear();
    setActivePinia(createPinia());
    expect(useAuth().token).toBe('TEST ONLY token');

    useAuth().clear();
    expect(localStorage.getItem(key)).toBeNull();
  });

  it('keeps a newer sign-in from another tab when a stale one is dropped', () => {
    const auth = useSellerAuth();
    auth.setToken('TEST ONLY old');
    localStorage.setItem('cdn-license:seller:session:v1', 'TEST ONLY new');
    auth.clear();
    expect(auth.token).toBe('');
    expect(localStorage.getItem('cdn-license:seller:session:v1')).toBe(
      'TEST ONLY new',
    );
  });
});
