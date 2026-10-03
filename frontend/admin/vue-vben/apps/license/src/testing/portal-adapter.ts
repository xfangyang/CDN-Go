import type { PortalContent } from '../transport/portal';

// 只由显式 E2E 开发模式加载，不读取凭据或模拟登录。 / Loaded only in explicit E2E development mode, without credentials or simulated login.
export async function readFixture(): Promise<null | PortalContent> {
  const response = await fetch('/__test__/portal-state', {
    credentials: 'omit',
  });
  if (!response.ok) {
    throw new Error(`Portal fixture request failed: ${response.status}`);
  }
  const value: unknown = await response.json();
  if (value === null) return null;
  if (
    typeof value !== 'object' ||
    !('title' in value) ||
    typeof value.title !== 'string' ||
    !('description' in value) ||
    typeof value.description !== 'string'
  ) {
    throw new Error('Invalid portal fixture content');
  }
  return { title: value.title, description: value.description };
}
