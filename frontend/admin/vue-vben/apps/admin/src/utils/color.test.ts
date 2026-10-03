import { describe, expect, it } from 'vitest';

import { getCharColor, getRandomColor } from './color';

// M0-02: preserve the colors produced before the lint cleanup, including
// supplementary characters, joined emoji, and isolated UTF-16 surrogates.
describe('m0-02 stable string colors', () => {
  it.each([
    ['', 'blue'],
    ['admin', 'gold'],
    ['CDN-Go', 'volcano'],
    ['管理员', 'gold'],
    ['😀', 'orange'],
    ['a😀b', 'lime'],
    ['👩‍💻', 'pink'],
    ['\uD83D', 'purple'],
    ['\uDE00', 'blue'],
    ['a\u0000b', 'green'],
  ] as const)('keeps %j mapped to %s', (input, expected) => {
    expect(getRandomColor(input)).toBe(expected);
    expect(getCharColor(input)).toBe(expected);
  });
});
