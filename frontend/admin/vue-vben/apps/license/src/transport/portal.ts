// 仅描述界面展示内容；业务请求与响应未来由 proto 生成。 / Presentation content only; future business requests and responses come from proto.
export interface PortalContent {
  description: string;
  title: string;
  installationGuide?: string;
}

export async function readPortalContent(): Promise<null | PortalContent> {
  // 双重编译期条件确保生产构建移除测试适配器。 / Both compile-time conditions remove the test adapter from production builds.
  if (import.meta.env.DEV && import.meta.env.MODE === 'e2e') {
    const { readFixture } = await import('../testing/portal-adapter');
    return readFixture();
  }
  const response = await fetch('/license/store/v1/catalog/site', {
    credentials: 'omit',
    cache: 'no-store',
  });
  if (!response.ok)
    throw new Error(`Store site unavailable: ${response.status}`);
  return response.json();
}
