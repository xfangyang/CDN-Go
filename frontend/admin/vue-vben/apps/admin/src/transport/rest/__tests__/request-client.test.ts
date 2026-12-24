import { describe, expect, it, vi } from 'vitest';

import { RequestClient } from '../request-client';

// R-CERT-04：页面要能显示申请证书失败的原因。
describe('请求失败时抛出的错误', () => {
  const rejected = async (data: unknown) => {
    const client = new RequestClient({}, {
      getErrorMsg: () => '翻译后的原因',
    } as any);
    // 跳过真实网络：让底层实例直接返回一个失败响应。
    (client as any).instance = vi
      .fn()
      .mockRejectedValue({ response: { data, status: 400 } });
    return client.request('/x', {}).catch((error: unknown) => error);
  };

  it('是带后端字段的 Error', async () => {
    const error = (await rejected({
      code: 400,
      message: 'raw',
      metadata: { domain: 'example.invalid' },
      reason: 'CERTIFICATE_CNAME_NOT_READY',
    })) as { metadata: unknown; reason: string } & Error;
    expect(error).toBeInstanceOf(Error);
    expect(error.message).toBe('翻译后的原因');
    expect(error.reason).toBe('CERTIFICATE_CNAME_NOT_READY');
    expect(error.metadata).toEqual({ domain: 'example.invalid' });
    expect('response' in error).toBe(false);
  });

  it('响应体不是对象时仍是 Error', async () => {
    const error = (await rejected('<html>bad gateway</html>')) as Error;
    expect(error).toBeInstanceOf(Error);
    expect(error.message).toBe('翻译后的原因');
    expect(Object.keys(error)).not.toContain('0');
  });
});
