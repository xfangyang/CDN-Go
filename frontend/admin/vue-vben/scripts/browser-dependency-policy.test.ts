import { describe, expect, it } from 'vitest';

import { browserDependencyPointer } from '../e2e/browser-dependency-policy';

describe('daily browser dependency selection', () => {
  const runId = 'aaaaaaaaaaaaaaaaaaaaaaaa';

  it('requires both current-run dependencies instead of falling back to historical data', () => {
    for (const suite of ['scoped-monitor', 'dns'] as const) {
      expect(() => browserDependencyPointer({ runId }, suite, {})).toThrow(
        'Missing current-run',
      );
      expect(() =>
        browserDependencyPointer({ runId }, suite, {
          baseURL: 'https://localhost:7804/',
          reuseServer: '1',
        }),
      ).toThrow('Missing current-run');
    }
  });

  it('chooses only the requested current suite and requires a current owner', () => {
    const current = {
      dnsRuntime: '/owned/dns/browser-runtime.json',
      runId,
      scopedMonitorRuntime: '/owned/scoped/browser-runtime.json',
    };
    expect(browserDependencyPointer(current, 'dns', {})).toEqual({
      kind: 'current',
      path: current.dnsRuntime,
    });
    expect(browserDependencyPointer(current, 'scoped-monitor', {})).toEqual({
      kind: 'current',
      path: current.scopedMonitorRuntime,
    });
    expect(() =>
      browserDependencyPointer({ dnsRuntime: current.dnsRuntime }, 'dns', {}),
    ).toThrow('Unsafe');
  });

  it('retains only explicit legacy loopback review entry points', () => {
    expect(
      browserDependencyPointer({}, 'dns', {
        baseURL: 'https://localhost:7804/',
        reuseServer: '1',
      }),
    ).toEqual({ baseURL: 'https://localhost:7804/', kind: 'legacy' });
    expect(() =>
      browserDependencyPointer({}, 'dns', {
        baseURL: 'https://localhost:7804/',
      }),
    ).toThrow('Missing current-run');
    expect(() =>
      browserDependencyPointer({}, 'dns', {
        baseURL: 'https://example.invalid/',
        reuseServer: '1',
      }),
    ).toThrow('loopback');
  });
});
