// M7-02 真机修正：站点编辑页「WAF 防护」页签空白，原因是文案里的 "||" 被 vue-i18n 当成复数分隔符，
// 渲染时抛 SyntaxError。本测试把管理端、用户端、授权中心的每条文案都按 vue-i18n 的规则编译一遍。
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import process from 'node:process';

import { compile } from '@intlify/core-base';
import { describe, expect, it } from 'vitest';

// vitest 从前端仓库根目录启动（package.json 的 test:unit）。
const appsDir = resolve(process.cwd(), 'apps');

function jsonFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) out.push(...jsonFiles(path));
    else if (name.endsWith('.json')) out.push(path);
  }
  return out;
}

function strings(value: unknown, prefix: string, out: [string, string][]) {
  if (typeof value === 'string') out.push([prefix, value]);
  else if (value && typeof value === 'object') {
    for (const [key, child] of Object.entries(value))
      strings(child, `${prefix}.${key}`, out);
  }
}

describe('locale messages compile with vue-i18n', () => {
  for (const app of ['admin', 'user', 'license']) {
    const dir = join(appsDir, app, 'src/locales/langs');
    let files: string[] = [];
    try {
      files = jsonFiles(dir);
    } catch {
      continue;
    }
    it(`${app}: every message compiles`, () => {
      const failures: string[] = [];
      for (const file of files) {
        const entries: [string, string][] = [];
        strings(
          JSON.parse(readFileSync(file, 'utf8')),
          file.slice(appsDir.length),
          entries,
        );
        for (const [key, message] of entries) {
          try {
            compile(message, {
              onError: (error) => {
                throw error;
              },
            });
          } catch (error) {
            failures.push(`${key}: ${(error as Error).message}`);
          }
        }
      }
      expect(failures).toEqual([]);
    });
  }
});
