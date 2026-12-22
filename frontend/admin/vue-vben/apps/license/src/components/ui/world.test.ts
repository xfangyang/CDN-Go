import { describe, expect, it } from 'vitest';

import { CITIES, isLand, landDots, LINKS, project } from './world';

describe('decorative world map', () => {
  it('knows land from sea', () => {
    expect(isLand([105, 35])).toBe(true);
    expect(isLand([-100, 45])).toBe(true);
    expect(isLand([-140, 0])).toBe(false);
  });

  it('draws dots only on land', () => {
    const dots = landDots(5);
    expect(dots.length).toBeGreaterThan(300);
    expect(dots.every((dot) => isLand(dot))).toBe(true);
  });

  it('keeps every city on the canvas and every arc on two cities', () => {
    for (const city of CITIES) {
      const [x, y] = project(city, 800, 400);
      expect(x).toBeGreaterThanOrEqual(0);
      expect(x).toBeLessThanOrEqual(800);
      expect(y).toBeGreaterThanOrEqual(0);
      expect(y).toBeLessThanOrEqual(400);
    }
    for (const [from, to] of LINKS) {
      expect(CITIES[from]).toBeDefined();
      expect(CITIES[to]).toBeDefined();
    }
  });
});
