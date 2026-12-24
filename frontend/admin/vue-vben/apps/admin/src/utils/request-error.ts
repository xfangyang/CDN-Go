// Transport errors may carry request bodies and authorization headers. / 控制台不保留请求配置或因果对象。
export function safeCdnRequestError(error: unknown): Error {
  const safe = new Error(
    error instanceof Error ? error.message : 'CDN_REQUEST_FAILED',
  );
  const failure = (error ?? {}) as {
    reason?: unknown;
    response?: { data?: { reason?: unknown } };
  };
  const reason = failure.reason ?? failure.response?.data?.reason;
  // 只带出固定格式的原因代码，页面据此显示具体提示。
  return typeof reason === 'string' && /^[A-Z][A-Z0-9_]*$/.test(reason)
    ? Object.assign(safe, { reason })
    : safe;
}
