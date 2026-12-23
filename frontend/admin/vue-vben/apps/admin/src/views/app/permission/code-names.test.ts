// 每个按接口编码自动命名的权限点都要有中英文资源名与动作名。
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { describe, expect, it } from 'vitest';

const root = resolve(import.meta.dirname, '../../../../../../../../..');
const read = (path: string) => readFileSync(resolve(root, path), 'utf8');
const codes = (text: string, pattern: RegExp) =>
  [...text.matchAll(pattern)].map((match) => match[1] ?? '');

describe('permission code names', () => {
  // 权限编码分散在几个路由登记文件里。 / Codes live in several policy files.
  const server = 'backend/app/admin/service/internal/server';
  const routes = readdirSync(resolve(root, server))
    .filter(
      (name) => name.endsWith('route_policy.go') && !name.endsWith('_test.go'),
    )
    .flatMap((name) =>
      codes(read(`${server}/${name}`), /"([\w-]+(?::[\w-]+)+)"/g),
    );
  const preset = new Set(
    codes(
      read('backend/pkg/constants/default_data.go'),
      /Code:\s*trans\.Ptr\("([\w:-]+)"\)/g,
    ),
  );
  it.each(['zh-CN', 'en-US'])('covers every generated code in %s', (lang) => {
    const { permissionCode } = JSON.parse(
      read(
        `frontend/admin/vue-vben/apps/admin/src/locales/langs/${lang}/page.json`,
      ),
    );
    const missing = [...new Set(routes)].filter((code) => {
      if (preset.has(code)) return false;
      const at = code.lastIndexOf(':');
      return (
        !permissionCode.action[code.slice(at + 1)] ||
        !permissionCode.resource[code.slice(0, at).replaceAll(':', '_')]
      );
    });
    expect(routes.length).toBeGreaterThan(100);
    expect(missing).toEqual([]);
  });
});
