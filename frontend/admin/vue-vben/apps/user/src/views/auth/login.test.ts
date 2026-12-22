import { flushPromises, mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import Login from './login.vue';

vi.mock('#/api', () => ({
  userApi: {
    userAuthService: {
      Captcha: vi.fn().mockResolvedValue({
        captchaId: 'test-only-captcha',
        imageBase64: 'data:image/png;base64,AA==',
      }),
    },
  },
  useUserLogin: () => ({ isPending: { value: false } }),
}));
// 表单替身只渲染各字段的后缀，验证码图片就在那里。
vi.mock('#/adapter/form', async () => {
  const { h } = await import('vue');
  return {
    useVbenForm: (options: { schema: { suffix?: () => unknown }[] }) => [
      {
        render: () =>
          h(
            'form',
            options.schema.map((field) =>
              field.suffix ? h(field.suffix) : null,
            ),
          ),
      },
      {},
    ],
  };
});
vi.mock('#/stores/auth', () => ({ useUserAuth: () => ({}) }));
vi.mock('#/transport/rest/client', () => ({ setCaptchaHeaders: vi.fn() }));
vi.mock('#/utils/crypto', () => ({ encryptPassword: vi.fn() }));
vi.mock('#/locales', () => ({ $t: (key: string) => key }));
vi.mock('vue-router', () => ({ useRouter: () => ({}) }));

describe('user login captcha layout (S9 D1)', () => {
  it('keeps the captcha image outside the fixed-height refresh button', async () => {
    const page = mount(Login, {
      global: {
        mocks: { $t: (key: string) => key, $route: { query: {} } },
        stubs: {
          ACard: { template: '<section><slot /></section>' },
          ASpace: { template: '<div><slot /></div>' },
          AAlert: true,
          AButton: { template: '<button><slot /></button>' },
          RouterLink: { template: '<a><slot /></a>' },
        },
      },
    });
    await flushPromises();
    expect(page.find('[data-testid="user-captcha"]').exists()).toBe(true);
    expect(page.find('button [data-testid="user-captcha"]').exists()).toBe(
      false,
    );
    page.unmount();
  });
});
