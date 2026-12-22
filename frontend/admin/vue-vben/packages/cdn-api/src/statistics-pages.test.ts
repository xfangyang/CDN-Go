import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

const apps = join(dirname(fileURLToPath(import.meta.url)), '../../../apps');
const admin = join(apps, 'admin/src/views/app/cdn/statistics');
const user = join(apps, 'user/src/views/statistics');

// M8: the two portals show the same statistics pages; only the data source behind `#/api`
// differs, so a change to one has to be made to both.
describe('statistics pages (M8)', () => {
  it('are the same in both portals', () => {
    const names = readdirSync(admin).sort();
    expect(readdirSync(user).sort()).toEqual(names);
    for (const name of names) {
      expect(readFileSync(join(user, name), 'utf8'), name).toBe(
        readFileSync(join(admin, name), 'utf8'),
      );
    }
  });

  // A tag whose component is not registered renders nothing and reports no error.
  it('only use components each portal registers', () => {
    const owner: Record<string, string> = {
      'descriptions-item': 'Descriptions',
      'range-picker': 'DatePicker',
      'tab-pane': 'Tabs',
    };
    const pascal = (tag: string) =>
      tag
        .split('-')
        .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
        .join('');
    for (const app of ['admin', 'user']) {
      const registered = readFileSync(
        join(apps, app, 'src/registerGlobComp.ts'),
        'utf8',
      );
      for (const name of readdirSync(admin)) {
        const tags = readFileSync(join(admin, name), 'utf8').matchAll(
          /<a-([a-z-]+)/g,
        );
        for (const [, tag = ''] of tags) {
          const component = owner[tag] ?? pascal(tag);
          expect(registered, `${app} ${name} <a-${tag}>`).toContain(
            `.use(${component})`,
          );
        }
      }
    }
  });
});
