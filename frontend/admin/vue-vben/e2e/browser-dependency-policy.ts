export type BrowserSuite = 'dns' | 'scoped-monitor';

interface RuntimePointers {
  dnsRuntime?: string;
  runId?: string;
  scopedMonitorRuntime?: string;
}

export function browserDependencyPointer(
  current: RuntimePointers,
  suite: BrowserSuite,
  legacy: { baseURL?: string; reuseServer?: string },
): { baseURL: string; kind: 'legacy' } | { kind: 'current'; path: string } {
  const path =
    suite === 'dns' ? current.dnsRuntime : current.scopedMonitorRuntime;
  if (path) {
    if (!/^[a-f0-9]{24}$/.test(current.runId ?? '')) {
      throw new Error('Unsafe current browser dependency pointer');
    }
    return { kind: 'current', path };
  }
  // A current generic-only run must fail here even if a legacy URL was inherited.
  if (current.runId || legacy.reuseServer !== '1' || !legacy.baseURL) {
    throw new Error(`Missing current-run ${suite} browser dependencies`);
  }
  const url = new URL(legacy.baseURL);
  if (
    url.protocol !== 'https:' ||
    !['[::1]', '127.0.0.1', 'localhost'].includes(url.hostname) ||
    url.username ||
    url.password
  ) {
    throw new Error('Legacy browser review requires an explicit loopback URL');
  }
  return { baseURL: legacy.baseURL, kind: 'legacy' };
}
