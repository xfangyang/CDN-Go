// Transport errors may carry request bodies and authorization headers. / 控制台不保留请求配置或因果对象。
export function safeCdnRequestError(error: unknown): Error {
  return new Error(
    error instanceof Error ? error.message : 'CDN_REQUEST_FAILED',
  );
}
