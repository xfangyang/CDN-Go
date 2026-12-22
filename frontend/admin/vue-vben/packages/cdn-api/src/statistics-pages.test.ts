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
});
