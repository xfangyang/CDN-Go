import { mount } from '@vue/test-utils';
import { describe, expect, it, vi } from 'vitest';

import TotpQr from './totp-qr.vue';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

// 虚构的测试密钥 / fake test secret.
const uri =
  'otpauth://totp/CDN-Go:admin?issuer=CDN-Go&secret=FAKEFAKEFAKEFAKE&digits=6';

describe('TOTP enrollment code', () => {
  it('stays dark on light in any theme and offers the key for manual entry', () => {
    const wrapper = mount(TotpQr, {
      props: { uri },
      global: {
        stubs: {
          AQrcode: {
            props: ['value', 'color', 'bgColor', 'size'],
            template:
              '<i :data-value="value" :data-color="color" :data-bg="bgColor" />',
          },
        },
      },
    });
    const code = wrapper.get('i');
    expect(code.attributes('data-value')).toBe(uri);
    expect(code.attributes('data-color')).toBe('#000000');
    expect(code.attributes('data-bg')).toBe('#ffffff');
    expect(wrapper.get('[data-testid="totp-manual-key"]').text()).toBe(
      'FAKE FAKE FAKE FAKE',
    );
  });
});
